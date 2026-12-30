// Package cargo describes a Rust project to rust-analyzer without Cargo. Cargo and
// rustc run what a project tells them to: build scripts, wrappers of the compiler
// named in .cargo/config.toml, toolchains named in rust-toolchain.toml. So nothing is
// run here: manifests and the lock file are read, and sources that Cargo has already
// downloaded are used where the lock file asks for them.
package cargo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Project is a rust-project.json, as rust-analyzer reads it.
type Project struct {
	Sysroot string   `json:"sysroot_src,omitempty"`
	Crates  []*Crate `json:"crates"`
}

// Crate is one target of a package.
type Crate struct {
	Name      string            `json:"display_name"`
	Root      string            `json:"root_module"`
	Edition   string            `json:"edition"`
	Deps      []Dep             `json:"deps"`
	Cfg       []string          `json:"cfg"`
	Env       map[string]string `json:"env"`
	Member    bool              `json:"is_workspace_member"`
	ProcMacro bool              `json:"is_proc_macro"`
	Source    *Source           `json:"source,omitempty"`
}

// Dep is another crate under the name the code uses.
type Dep struct {
	Crate int    `json:"crate"`
	Name  string `json:"name"`
}

// Source are the directories of a crate.
type Source struct {
	Include []string `json:"include_dirs"`
	Exclude []string `json:"exclude_dirs"`
}

// Places are where Rust keeps things on this computer; "" for what is not there.
type Places struct {
	Registry string // the directory with the directories of registries
	Sysroot  string // the sources of the standard library
}

// Find looks for them without running anything.
func Find() Places {
	home, _ := os.UserHomeDir()
	of := func(env, dir string) string {
		if v := os.Getenv(env); filepath.IsAbs(v) {
			return v
		}
		if home == "" {
			return ""
		}
		return filepath.Join(home, dir)
	}
	var p Places
	if d := of("CARGO_HOME", ".cargo"); d != "" && isDir(filepath.Join(d, "registry", "src")) {
		p.Registry = filepath.Join(d, "registry", "src")
	}
	var candidates []string
	if d := of("RUSTUP_HOME", ".rustup"); d != "" {
		list, _ := filepath.Glob(filepath.Join(d, "toolchains", "*"))
		slices.SortFunc(list, func(a, b string) int { return strings.Compare(b, a) }) // newer first
		slices.SortStableFunc(list, func(a, b string) int { return stable(b) - stable(a) })
		candidates = list
	}
	for _, c := range append(candidates, "/usr", "/usr/local") {
		if d := filepath.Join(c, "lib", "rustlib", "src", "rust", "library"); isDir(d) {
			p.Sysroot = d
			break
		}
	}
	return p
}

func stable(dir string) int {
	if strings.HasPrefix(filepath.Base(dir), "stable") {
		return 1
	}
	return 0
}

// manifest is what is read of a Cargo.toml.
type manifest struct {
	Package *struct {
		Name    string
		Version any
		Edition any
		Build   any
	}
	Lib       *target
	Bin       []target
	Test      []target
	Example   []target
	Bench     []target
	Features  map[string][]string
	Workspace *struct {
		Package      struct{ Edition, Version string }
		Dependencies map[string]any
	}
	dependencies
	Target map[string]dependencies
}

type dependencies struct {
	Dependencies map[string]any
	Dev          map[string]any `toml:"dev-dependencies"`
	Build        map[string]any `toml:"build-dependencies"`
}

type target struct {
	Name      string
	Path      string
	ProcMacro bool `toml:"proc-macro"`
}

// dependency is one line of [dependencies].
type dependency struct {
	name     string // in the code and in features
	pkg      string
	path     string
	renamed  bool
	optional bool
	plain    bool // without default features
	features []string
}

type lockFile struct {
	Package []*locked
}

type locked struct {
	Name, Version, Source string
	Dependencies          []string
}

// pkg is a package with its place.
type pkg struct {
	dir    string
	m      *manifest
	ws     *manifest // the workspace it is in, or itself
	lock   *lockFile
	locked *locked
	member bool

	normal, dev, build []dependency
	features           map[string]bool
	asked              map[string]bool // activated optional dependencies
	lib                int             // its crate, or -1
}

type reader struct {
	root    string
	places  Places
	project *Project
	pkgs    map[string]*pkg // by directory
	order   []*pkg
	queue   []want
}

type want struct {
	p       *pkg
	feature string
}

// Read describes all packages below root. Problems are for people: what will be
// missing in the answers.
func Read(root string, places Places) (*Project, []string, error) {
	r := &reader{root: root, places: places, project: &Project{Sysroot: places.Sysroot, Crates: []*Crate{}}, pkgs: map[string]*pkg{}}
	manifests, locks := map[string]*manifest{}, map[string]*lockFile{}
	var broken []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "target") {
				return filepath.SkipDir
			}
			return nil
		}
		switch d.Name() {
		case "Cargo.toml":
			m, err := parse(p)
			if err != nil {
				rel, _ := filepath.Rel(root, p)
				broken = append(broken, fmt.Sprintf("%s cannot be read, so its code is not linked: %v", filepath.ToSlash(rel), err))
				return nil
			}
			manifests[filepath.Dir(p)] = m
		case "Cargo.lock":
			var l lockFile
			if _, err := toml.DecodeFile(p, &l); err == nil {
				locks[filepath.Dir(p)] = &l
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read the Rust project: %w", err)
	}

	for _, dir := range slices.Sorted(maps.Keys(manifests)) {
		m := manifests[dir]
		if m.Package == nil || m.Package.Name == "" {
			continue
		}
		p := &pkg{dir: dir, m: m, ws: m, member: true}
		if m.Workspace == nil {
			if up := above(root, dir, func(d string) bool { return manifests[d] != nil && manifests[d].Workspace != nil }); up != "" {
				p.ws = manifests[up]
			}
		}
		if up := above(root, dir, func(d string) bool { return locks[d] != nil }); up != "" {
			p.lock = locks[up]
			for _, l := range p.lock.Package {
				if l.Name == m.Package.Name && l.Source == "" {
					p.locked = l
				}
			}
		}
		r.add(p)
	}
	members := slices.Clone(r.order)
	missing := map[string]bool{}
	for _, p := range members {
		r.want(p, "default")
	}
	// Packages that are asked for join r.order while it is walked.
	for i := 0; i < len(r.order); i++ {
		p := r.order[i]
		for _, d := range p.all() {
			if !d.optional {
				r.activate(p, d, missing)
			}
		}
		r.settle(missing)
	}

	for _, p := range r.order {
		r.libCrate(p)
	}
	for _, p := range r.order {
		r.targets(p, missing)
	}
	problems := broken
	if len(manifests) > 0 && places.Sysroot == "" {
		problems = append(problems, "the sources of the standard library of Rust are not installed, so calls through its types, such as Arc or Option, are not followed; “rustup component add rust-src” installs them")
	}
	if n := len(missing); n > 0 {
		names := slices.Sorted(maps.Keys(missing))
		more := ""
		if n > 5 {
			names, more = names[:5], ", …"
		}
		problems = append(problems, fmt.Sprintf("%d libraries have not been downloaded by Cargo, so calls through their types are not followed: %s%s", n, strings.Join(names, ", "), more))
	}
	return r.project, problems, nil
}

func parse(p string) (*manifest, error) {
	var m manifest
	if _, err := toml.DecodeFile(p, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Library names the library of the package a manifest is of, as code uses it, and its
// file, seen from the manifest; "" if there is no package.
func Library(manifest string) (name, file string) {
	m, err := parse(manifest)
	if err != nil || m.Package == nil {
		return "", ""
	}
	name, file = m.Package.Name, "src/lib.rs"
	if m.Lib != nil && m.Lib.Name != "" {
		name = m.Lib.Name
	}
	if m.Lib != nil && m.Lib.Path != "" {
		file = m.Lib.Path
	}
	return ident(name), file
}

// Published reports whether a manifest is one of a package for crates.io, which takes none
// without a license and a description.
func Published(manifest []byte) bool {
	var m struct {
		Package map[string]any `toml:"package"`
	}
	if err := toml.Unmarshal(manifest, &m); err != nil {
		return true // nothing is certain then
	}
	if p, said := m.Package["publish"]; said {
		if list, ok := p.([]any); p == false || ok && len(list) == 0 {
			return false
		}
	}
	return m.Package["license"] != nil && m.Package["description"] != nil
}

// above returns dir or the nearest directory above it, up to root, that is ok.
func above(root, dir string, ok func(string) bool) string {
	for {
		if ok(dir) {
			return dir
		}
		if dir == root || len(dir) <= len(root) {
			return ""
		}
		dir = filepath.Dir(dir)
	}
}

func (r *reader) add(p *pkg) {
	p.features, p.asked, p.lib = map[string]bool{}, map[string]bool{}, -1
	read := func(from map[string]any) (out []dependency) {
		for _, name := range slices.Sorted(maps.Keys(from)) {
			out = append(out, p.dependency(name, from[name]))
		}
		return out
	}
	p.normal, p.build = read(p.m.Dependencies), read(p.m.Build)
	if p.member {
		p.dev = read(p.m.Dev)
	}
	for _, t := range slices.Sorted(maps.Keys(p.m.Target)) {
		p.normal = append(p.normal, read(p.m.Target[t].Dependencies)...)
		if p.member {
			p.dev = append(p.dev, read(p.m.Target[t].Dev)...)
		}
	}
	r.pkgs[p.dir] = p
	r.order = append(r.order, p)
}

// all are the dependencies that matter: build scripts of libraries do not.
func (p *pkg) all() []dependency {
	out := slices.Concat(p.normal, p.dev)
	if p.member {
		out = append(out, p.build...)
	}
	return out
}

// dependency reads a version, or a table; one of the workspace is completed from there.
func (p *pkg) dependency(name string, v any) dependency {
	d := dependency{name: name, pkg: name}
	t, _ := v.(map[string]any)
	base := p.dir
	if yes, _ := t["workspace"].(bool); yes && p.ws.Workspace != nil {
		if of, ok := p.ws.Workspace.Dependencies[name].(map[string]any); ok {
			d.fill(of, "") // its path is relative to the workspace; packages are found by name
		}
	}
	d.fill(t, base)
	return d
}

func (d *dependency) fill(t map[string]any, dir string) {
	if s, ok := t["package"].(string); ok {
		d.pkg, d.renamed = s, true
	}
	if s, ok := t["path"].(string); ok && dir != "" {
		d.path = filepath.Join(dir, filepath.FromSlash(s))
	}
	if b, ok := t["optional"].(bool); ok {
		d.optional = b
	}
	for _, k := range []string{"default-features", "default_features"} {
		if b, ok := t[k].(bool); ok {
			d.plain = !b
		}
	}
	list, _ := t["features"].([]any)
	for _, f := range list {
		if s, ok := f.(string); ok {
			d.features = append(d.features, s)
		}
	}
}

// find returns the package a dependency means, as the lock file says; nil if it is
// not on this computer.
func (r *reader) find(p *pkg, d dependency) *pkg {
	if d.path != "" {
		if q := r.pkgs[d.path]; q != nil {
			return q
		}
	}
	version := ""
	if p.locked != nil {
		for _, l := range p.locked.Dependencies {
			if f := strings.Fields(l); len(f) > 0 && f[0] == d.pkg {
				if len(f) > 1 {
					version = f[1]
				}
			}
		}
	}
	if p.lock == nil {
		return r.memberNamed(d.pkg)
	}
	for _, l := range p.lock.Package {
		if l.Name != d.pkg || version != "" && l.Version != version {
			continue
		}
		if l.Source == "" {
			return r.memberNamed(d.pkg)
		}
		return r.external(p.lock, l)
	}
	return nil
}

func (r *reader) memberNamed(name string) *pkg {
	for _, q := range r.order {
		if q.member && q.m.Package.Name == name {
			return q
		}
	}
	return nil
}

func (r *reader) external(lock *lockFile, l *locked) *pkg {
	name := l.Name + "-" + l.Version
	// The lock file is part of the reviewed code: it must not lead anywhere else.
	if r.places.Registry == "" || !strings.HasPrefix(l.Source, "registry+") && !strings.HasPrefix(l.Source, "sparse+") || strings.ContainsAny(name, `/\:`) || !filepath.IsLocal(name) {
		return nil
	}
	registries, _ := os.ReadDir(r.places.Registry)
	for _, e := range registries {
		dir := filepath.Join(r.places.Registry, e.Name(), name)
		if q := r.pkgs[dir]; q != nil {
			return q
		}
		m, err := parse(filepath.Join(dir, "Cargo.toml"))
		if err != nil || m.Package == nil {
			continue
		}
		q := &pkg{dir: dir, m: m, ws: m, lock: lock, locked: l}
		r.add(q)
		return q
	}
	return nil
}

// activate asks for the features a dependency names.
func (r *reader) activate(p *pkg, d dependency, missing map[string]bool) {
	q := r.find(p, d)
	if q == nil {
		if r.listed(p, d) {
			missing[d.pkg] = true
		}
		return
	}
	if !d.plain {
		r.want(q, "default")
	}
	for _, f := range d.features {
		r.want(q, f)
	}
}

// listed: the lock file names it, so it is used on some computer.
func (r *reader) listed(p *pkg, d dependency) bool {
	return p.member && (p.lock == nil || slices.ContainsFunc(p.lock.Package, func(l *locked) bool { return l.Name == d.pkg }))
}

func (r *reader) want(p *pkg, feature string) {
	r.queue = append(r.queue, want{p, feature})
}

// settle follows features until nothing new is asked for.
func (r *reader) settle(missing map[string]bool) {
	optional := func(p *pkg, name string) {
		if p.asked[name] {
			return
		}
		p.asked[name] = true
		for _, d := range p.all() {
			if d.name == name && d.optional {
				r.activate(p, d, missing)
			}
		}
	}
	for len(r.queue) > 0 {
		w := r.queue[0]
		r.queue = r.queue[1:]
		p, f := w.p, w.feature
		if name, ok := strings.CutPrefix(f, "dep:"); ok {
			optional(p, name)
			continue
		}
		if name, of, ok := strings.Cut(f, "/"); ok {
			weak := strings.HasSuffix(name, "?")
			name = strings.TrimSuffix(name, "?")
			if !weak {
				optional(p, name)
			}
			for _, d := range p.all() {
				if d.name == name && (!d.optional || p.asked[name]) {
					if q := r.find(p, d); q != nil {
						r.want(q, of)
					}
				}
			}
			continue
		}
		if p.features[f] {
			continue
		}
		more, known := p.m.Features[f]
		if !known {
			if slices.ContainsFunc(p.all(), func(d dependency) bool { return d.name == f && d.optional }) {
				p.features[f] = true
				optional(p, f)
			}
			continue
		}
		p.features[f] = true
		for _, m := range more {
			r.want(p, m)
		}
	}
}

func ident(s string) string { return strings.ReplaceAll(s, "-", "_") }

// libCrate adds the library of a package, if it has one.
func (r *reader) libCrate(p *pkg) {
	t := target{Name: ident(p.m.Package.Name), Path: "src/lib.rs"}
	if l := p.m.Lib; l != nil {
		if l.Name != "" {
			t.Name = l.Name
		}
		if l.Path != "" {
			t.Path = l.Path
		}
		t.ProcMacro = l.ProcMacro
	}
	if c := r.crate(p, t); c != nil {
		p.lib = len(r.project.Crates) - 1
	}
}

// crate adds a target whose file is there.
func (r *reader) crate(p *pkg, t target) *Crate {
	file, ok := within(p.dir, t.Path)
	if !ok {
		return nil
	}
	c := &Crate{Name: ident(t.Name), Root: file, Edition: p.edition(), Deps: []Dep{}, Cfg: p.cfg(), Member: p.member, ProcMacro: t.ProcMacro,
		Env: map[string]string{"CARGO_PKG_NAME": p.m.Package.Name, "CARGO_PKG_VERSION": p.version(), "CARGO_MANIFEST_DIR": p.dir, "CARGO_CRATE_NAME": ident(t.Name)},
		// Not .cargo or target; a file named outside of src has its directory added.
		Source: &Source{Include: []string{p.dir}, Exclude: []string{filepath.Join(p.dir, "target"), filepath.Join(p.dir, ".git"), filepath.Join(p.dir, ".cargo")}}}
	r.project.Crates = append(r.project.Crates, c)
	return c
}

// within returns a file of a package; manifests must not lead out of it.
func within(dir, name string) (string, bool) {
	name = filepath.FromSlash(name)
	if !filepath.IsLocal(name) {
		return "", false
	}
	p := filepath.Join(dir, name)
	fi, err := os.Lstat(p)
	return p, err == nil && fi.Mode().IsRegular()
}

func (p *pkg) edition() string {
	if e, ok := p.m.Package.Edition.(string); ok {
		return e
	}
	if _, inherited := p.m.Package.Edition.(map[string]any); inherited && p.ws.Workspace != nil && p.ws.Workspace.Package.Edition != "" {
		return p.ws.Workspace.Package.Edition
	}
	return "2015" // what Cargo takes when nothing is said
}

func (p *pkg) version() string {
	if v, ok := p.m.Package.Version.(string); ok {
		return v
	}
	if p.ws.Workspace != nil {
		return p.ws.Workspace.Package.Version
	}
	return ""
}

func (p *pkg) cfg() []string {
	out := slices.Clone(platform)
	if p.member {
		out = append(out, "test")
	}
	for _, f := range slices.Sorted(maps.Keys(p.features)) {
		out = append(out, fmt.Sprintf("feature=%q", f))
	}
	return out
}

// platform is what rustc would print for this computer, as far as code asks for it.
var platform = func() []string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64", "386": "x86"}[runtime.GOARCH]
	system := map[string]string{"darwin": "macos"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	out := []string{"debug_assertions", `panic="unwind"`, `target_arch="` + arch + `"`, `target_endian="little"`, `target_os="` + system + `"`,
		`target_pointer_width="64"`, `target_has_atomic="8"`, `target_has_atomic="16"`, `target_has_atomic="32"`, `target_has_atomic="64"`, `target_has_atomic="ptr"`, "target_thread_local"}
	switch runtime.GOOS {
	case "windows":
		return append(out, "windows", `target_family="windows"`, `target_env="msvc"`, `target_vendor="pc"`)
	case "darwin":
		return append(out, "unix", `target_family="unix"`, `target_env=""`, `target_vendor="apple"`)
	}
	return append(out, "unix", `target_family="unix"`, `target_env="gnu"`, `target_vendor="unknown"`)
}()

// targets links the library of a package and adds its other targets.
func (r *reader) targets(p *pkg, missing map[string]bool) {
	link := func(from int, deps []dependency) {
		c := r.project.Crates[from]
		for _, d := range deps {
			if d.optional && !p.asked[d.name] {
				continue
			}
			q := r.find(p, d)
			if q == nil || q.lib < 0 || q.lib == from {
				continue
			}
			name := r.project.Crates[q.lib].Name
			if d.renamed {
				name = ident(d.name)
			}
			// rust-analyzer drops one of the links of a circle; let it be that of a test.
			if slices.ContainsFunc(c.Deps, func(x Dep) bool { return x.Name == name }) || r.reaches(q.lib, from, map[int]bool{}) {
				continue
			}
			c.Deps = append(c.Deps, Dep{Crate: q.lib, Name: name})
		}
	}
	if p.lib >= 0 {
		link(p.lib, p.normal)
		link(p.lib, p.dev)
	}
	if !p.member {
		return
	}
	for _, t := range p.others() {
		if r.crate(p, t) == nil {
			continue
		}
		i := len(r.project.Crates) - 1
		if t.Path == "build.rs" {
			link(i, p.build)
			continue
		}
		if p.lib >= 0 {
			r.project.Crates[i].Deps = append(r.project.Crates[i].Deps, Dep{Crate: p.lib, Name: r.project.Crates[p.lib].Name})
		}
		link(i, p.normal)
		link(i, p.dev)
	}
}

func (r *reader) reaches(from, to int, seen map[int]bool) bool {
	if from == to {
		return true
	}
	if seen[from] {
		return false
	}
	seen[from] = true
	return slices.ContainsFunc(r.project.Crates[from].Deps, func(d Dep) bool { return r.reaches(d.Crate, to, seen) })
}

// others lists the programs, tests, examples and benchmarks: those the manifest names
// and those Cargo finds by their place.
func (p *pkg) others() []target {
	var out []target
	seen := map[string]bool{}
	add := func(t target) {
		t.Path = filepath.ToSlash(filepath.Clean(filepath.FromSlash(t.Path)))
		if !seen[t.Path] {
			seen[t.Path] = true
			out = append(out, t)
		}
	}
	for _, kind := range []struct {
		list []target
		dir  string
	}{{p.m.Bin, "src/bin"}, {p.m.Test, "tests"}, {p.m.Example, "examples"}, {p.m.Bench, "benches"}} {
		for _, t := range kind.list {
			if t.Path != "" {
				add(t)
			}
		}
		ents, _ := os.ReadDir(filepath.Join(p.dir, filepath.FromSlash(kind.dir)))
		for _, e := range ents {
			if e.IsDir() {
				add(target{Name: e.Name(), Path: kind.dir + "/" + e.Name() + "/main.rs"})
			} else if name, ok := strings.CutSuffix(e.Name(), ".rs"); ok {
				add(target{Name: name, Path: kind.dir + "/" + e.Name()})
			}
		}
	}
	add(target{Name: p.m.Package.Name, Path: "src/main.rs"})
	add(target{Name: "build_script_build", Path: "build.rs"})
	return out
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// Downloaded names the libraries Cargo has downloaded, as one short text.
func (p Places) Downloaded() string {
	h := sha256.New()
	registries, _ := os.ReadDir(p.Registry)
	for _, r := range registries {
		list, _ := os.ReadDir(filepath.Join(p.Registry, r.Name()))
		for _, e := range list {
			fmt.Fprintln(h, r.Name(), e.Name())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
