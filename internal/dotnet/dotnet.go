// Package dotnet describes C# projects to the language server of Microsoft without
// evaluating their project files: MSBuild runs what those tell it to. They are read
// here as plain XML, deleted from the exported commit, and replaced by files of our own
// that import nothing and only name sources and libraries. Nothing is run or
// downloaded: .NET and the packages NuGet has already fetched are only read.
package dotnet

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Major is the least version of the SDK the language server works with.
const Major = 10

// ErrMissing: there is no SDK that is new enough.
var ErrMissing = fmt.Errorf("it needs the .NET SDK %d or newer, which was not found", Major)

// Places are where .NET keeps things on this computer; "" for what is not there.
type Places struct {
	Root     string // the directory with the program dotnet
	SDK      string // the version of the newest SDK
	Packages string // of NuGet, already downloaded
}

// Find looks for them without running anything.
func Find() Places {
	home, _ := os.UserHomeDir()
	p := newest(roots(home))
	if d := os.Getenv("NUGET_PACKAGES"); filepath.IsAbs(d) {
		p.Packages = d
	} else if home != "" {
		p.Packages = filepath.Join(home, ".nuget", "packages")
	}
	if !exists(p.Packages) {
		p.Packages = ""
	}
	return p
}

func program() string {
	if runtime.GOOS == "windows" {
		return "dotnet.exe"
	}
	return "dotnet"
}

// roots lists where .NET may be.
func roots(home string) []string {
	var out []string
	if d := os.Getenv("DOTNET_ROOT"); filepath.IsAbs(d) {
		out = append(out, d)
	}
	if p, err := exec.LookPath(program()); err == nil && filepath.IsAbs(p) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			out = append(out, filepath.Dir(real))
		}
	}
	out = append(out, "/usr/share/dotnet", "/usr/lib/dotnet", "/usr/lib64/dotnet", "/usr/local/share/dotnet", "/opt/homebrew/opt/dotnet/libexec", "/usr/local/opt/dotnet/libexec")
	if home != "" {
		out = append(out, filepath.Join(home, ".dotnet"))
	}
	if d := os.Getenv("ProgramFiles"); d != "" {
		out = append(out, filepath.Join(d, "dotnet"))
	}
	return out
}

// newest returns the place with the newest SDK that is new enough.
func newest(dirs []string) Places {
	var best Places
	for _, d := range dirs {
		if !exists(filepath.Join(d, program())) {
			continue
		}
		list, _ := filepath.Glob(filepath.Join(d, "sdk", "*", "MSBuild.dll"))
		for _, f := range list {
			v := filepath.Base(filepath.Dir(f))
			if number(v)[0] >= Major && (best.SDK == "" || compare(v, best.SDK) > 0) {
				best.Root, best.SDK = d, v
			}
		}
	}
	return best
}

// Env is what programs of .NET need to start and to stay quiet: nothing is sent to
// Microsoft, and nothing is set up for the user. The server starts dotnet from PATH.
func (p Places) Env() ([]string, error) {
	if p.Root == "" {
		return nil, ErrMissing
	}
	return []string{"PATH=" + p.Root, "DOTNET_ROOT=" + p.Root, "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1", "DOTNET_GENERATE_ASPNET_CERTIFICATE=false",
		"DOTNET_ADD_GLOBAL_TOOLS_TO_PATH=false", "DOTNET_EnableDiagnostics=0", "DOTNET_gcServer=0", "MSBUILDDISABLENODEREUSE=1"}, nil
}

// project is what is taken from a project file.
type project struct {
	dir, name string // the directory from the root, "." for it; the name of the file
	web       bool
	implicit  bool     // has the usual usings without saying so
	refs      []string // other projects, from the root
	links     []string // sources outside of its directory, from the root
	packages  map[string]string
	files     []string
	id        int
}

// Describe leaves nothing but sources below root, an exported commit, and adds project
// files of our own. Everything else goes, not only what is known to be obeyed: .NET
// starts programs by their names from the current directory before PATH, so that a file
// named dotnet would be run. Notes tell what will be missing.
func Describe(root, home string, p Places) ([]string, error) {
	var sources []string
	var shared = map[string][]element{} // directory to what Directory.Build.props and the like say
	var projects []*project
	raw := map[*project][]element{}
	var remove []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		plain := d.Type().IsRegular() && !strings.ContainsFunc(rel, func(r rune) bool { return r < ' ' })
		if plain && strings.HasSuffix(name, ".cs") {
			if !slices.ContainsFunc(strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/"), func(s string) bool { return s == "bin" || s == "obj" }) {
				sources = append(sources, rel)
			}
			return nil
		}
		remove = append(remove, path)
		if !plain {
			return nil
		}
		dir := filepath.Dir(rel)
		switch {
		case strings.HasSuffix(name, ".csproj"):
			pr := &project{dir: dir, name: d.Name(), packages: map[string]string{}}
			projects = append(projects, pr)
			raw[pr] = elements(path)
		case name == "directory.build.props" || name == "directory.build.targets" || name == "directory.packages.props":
			shared[dir] = append(shared[dir], elements(path)...)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the projects: %w", err)
	}
	for _, path := range remove {
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("remove project files: %w", err)
		}
	}
	for _, s := range sources {
		if err := quiet(filepath.Join(root, s)); err != nil {
			return nil, fmt.Errorf("prepare %s: %w", s, err)
		}
	}

	known := map[string]*project{}
	for i, pr := range projects {
		pr.id = i + 1
		known[strings.ToLower(filepath.Join(pr.dir, pr.name))] = pr
	}
	for _, pr := range projects {
		var all []element
		for d := pr.dir; ; d = filepath.Dir(d) {
			all = append(slices.Clone(shared[d]), all...)
			if d == "." {
				break
			}
		}
		pr.read(append(all, raw[pr]...))
	}
	rest := &project{dir: ".", name: "rabbithole-other-files.csproj", implicit: true, web: true, packages: map[string]string{}}
	for _, s := range sources {
		owners := owners(projects, s)
		for _, o := range owners {
			o.files = append(o.files, s)
		}
		if len(owners) == 0 {
			rest.files = append(rest.files, s)
		}
	}
	for _, pr := range projects {
		for _, l := range pr.links {
			for _, s := range sources {
				if ok, _ := filepath.Match(l, s); (ok || below(l, s)) && !slices.Contains(pr.files, s) {
					pr.files = append(pr.files, s)
				}
			}
		}
	}
	if len(rest.files) > 0 { // of no project: they may use all of them
		for _, pr := range projects {
			rest.refs = append(rest.refs, filepath.Join(pr.dir, pr.name))
			for id, v := range pr.packages {
				rest.packages[id] = v
			}
		}
		projects = append(projects, rest)
	}

	assets := filepath.Join(home, "assets.json") // with it the server restores no packages
	if err := os.WriteFile(assets, []byte("{}"), 0o600); err != nil {
		return nil, fmt.Errorf("describe the projects: %w", err)
	}
	usings := map[bool]string{false: filepath.Join(home, "Usings.cs"), true: filepath.Join(home, "WebUsings.cs")}
	for web, path := range usings {
		if err := os.WriteFile(path, []byte(globalUsings(web)), 0o600); err != nil {
			return nil, fmt.Errorf("describe the projects: %w", err)
		}
	}
	system := p.system()
	missing := map[string]bool{}
	for _, pr := range projects {
		w := writer{root: root, assets: assets, system: system}
		if pr.implicit {
			w.usings = usings[pr.web]
		}
		seen := map[*project]bool{pr: true}
		packages := map[string]string{}
		var visit func(q *project)
		visit = func(q *project) { // what a referenced project uses can be used, too
			for id, v := range q.packages {
				if packages[id] == "" {
					packages[id] = v
				}
			}
			for _, r := range q.refs {
				if o := known[strings.ToLower(r)]; o != nil && !seen[o] {
					seen[o] = true
					w.projects = append(w.projects, output(root, o))
					visit(o)
				}
			}
		}
		visit(pr)
		var absent []string
		w.libraries, absent = p.libraries(packages)
		for _, a := range absent {
			missing[a] = true
		}
		if err := os.WriteFile(filepath.Join(root, pr.dir, pr.name), w.text(pr), 0o600); err != nil {
			return nil, fmt.Errorf("describe the projects: %w", err)
		}
	}
	var notes []string
	if len(system) == 0 {
		notes = append(notes, "the reference assemblies of .NET were not found next to its SDK, so calls through its types are not followed")
	}
	if n := len(missing); n > 0 {
		notes = append(notes, fmt.Sprintf("NuGet has not downloaded %d of the packages, so calls through their types are not followed", n))
	}
	return notes, nil
}

// owners returns the projects of the nearest directory above a source.
func owners(projects []*project, source string) (out []*project) {
	for d := filepath.Dir(source); ; d = filepath.Dir(d) {
		for _, p := range projects {
			if p.dir == d {
				out = append(out, p)
			}
		}
		if len(out) > 0 || d == "." {
			return out
		}
	}
}

// below reports whether a pattern such as ../shared/**/*.cs takes a source.
func below(pattern, source string) bool {
	dir, last, ok := strings.Cut(pattern, "**"+string(filepath.Separator))
	if !ok || !strings.HasPrefix(source, dir) {
		return false
	}
	match, _ := filepath.Match(last, filepath.Base(source))
	return match
}

// quiet turns the directives of programs that are a single file, "#:" and "#!", into
// comments: the server would run dotnet to do what they say. They mean nothing
// anywhere else, and no place in the file moves.
func quiet(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out := b
	for _, mark := range []string{"#:", "#!", "#\x00:\x00", "#\x00!\x00", "\x00#\x00:", "\x00#\x00!"} { // also in UTF-16
		out = bytes.ReplaceAll(out, []byte(mark), []byte(strings.NewReplacer("#", "/", ":", "/", "!", "/").Replace(mark)))
	}
	if bytes.Equal(out, b) {
		return nil
	}
	return os.WriteFile(path, out, 0o600)
}

// element is one of a project file: a property or an item, conditions left out.
type element struct {
	name, text string
	attr       map[string]string
}

// elements reads the elements of a project file; none of one that is not well formed.
func elements(path string) []element {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	d.Strict = false
	var out []element
	var open []int
	for {
		t, err := d.Token()
		if err != nil {
			return out
		}
		switch t := t.(type) {
		case xml.StartElement:
			e := element{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				e.attr[a.Name.Local] = a.Value
			}
			out = append(out, e)
			open = append(open, len(out)-1)
		case xml.CharData:
			if len(open) > 0 {
				out[open[len(open)-1]].text += string(t)
			}
		case xml.EndElement:
			if n := len(open); n > 0 {
				// <PackageReference><Version>1</Version></PackageReference>
				if e := out[open[n-1]]; n > 1 && e.name == "Version" {
					out[open[n-2]].attr["Version"] = strings.TrimSpace(e.text)
				}
				open = open[:n-1]
			}
		}
	}
}

func (p *project) read(all []element) {
	versions := map[string]string{}
	for _, e := range all {
		if e.name == "PackageVersion" {
			versions[strings.ToLower(e.attr["Include"])] = e.attr["Version"]
		}
	}
	for _, e := range all {
		include := e.attr["Include"]
		switch e.name {
		case "Project":
			p.web = p.web || strings.HasPrefix(e.attr["Sdk"], "Microsoft.NET.Sdk.Web")
		case "ImplicitUsings":
			v := strings.ToLower(strings.TrimSpace(e.text))
			p.implicit = v == "enable" || v == "true"
		case "PackageReference", "GlobalPackageReference":
			id := strings.ToLower(include)
			if id == "" {
				continue
			}
			v := e.attr["Version"]
			if v == "" {
				v = versions[id]
			}
			p.packages[id] = v
		case "ProjectReference":
			if r, ok := p.path(include); ok {
				p.refs = append(p.refs, r)
			}
		case "Compile":
			if r, ok := p.path(include); ok && strings.HasPrefix(include, "..") {
				p.links = append(p.links, r)
			}
		}
	}
}

// path makes one from a project file relative to the root.
func (p *project) path(s string) (string, bool) {
	s = strings.ReplaceAll(s, `\`, "/")
	if s == "" || strings.Contains(s, "$(") {
		return "", false
	}
	out := filepath.Join(p.dir, filepath.FromSlash(s))
	return out, filepath.IsLocal(out)
}

// output is the library a project would become; other projects name it. It is never there.
func output(root string, p *project) string {
	return filepath.Join(root, p.dir, "bin", fmt.Sprintf("rabbithole%d.dll", p.id))
}

type writer struct {
	root, assets, usings        string
	system, libraries, projects []string
}

// text is a project file that imports nothing. The server only runs the two targets,
// and reads the arguments of the compiler from them.
func (w writer) text(p *project) []byte {
	var b strings.Builder
	args := []string{"-noconfig", "-target:library", "-unsafe", "-langversion:preview", "-define:" + symbols()}
	for _, r := range slices.Concat(w.system, w.libraries, w.projects) {
		args = append(args, "-reference:"+r)
	}
	var files []string
	for _, f := range p.files {
		files = append(files, filepath.Join(w.root, f))
	}
	if w.usings != "" {
		files = append(files, w.usings)
	}
	name := strings.TrimSuffix(filepath.Base(output(w.root, p)), ".dll")
	args = append(args, "-out:"+filepath.Join(w.root, p.dir, "obj", name+".dll"))
	b.WriteString("<Project>\n  <PropertyGroup>\n")
	for _, kv := range [][2]string{{"TargetFramework", fmt.Sprintf("net%d.0", Major)}, {"AssemblyName", name}, {"TargetPath", output(w.root, p)}, {"ProjectAssetsFile", w.assets}} {
		fmt.Fprintf(&b, "    <%s>%s</%s>\n", kv[0], escape(kv[1]), kv[0])
	}
	b.WriteString("  </PropertyGroup>\n  <ItemGroup>\n")
	for _, f := range files {
		fmt.Fprintf(&b, "    <Compile Include=\"%s\"/>\n", escape(f))
	}
	b.WriteString("  </ItemGroup>\n  <Target Name=\"Compile\"/>\n  <Target Name=\"CoreCompile\">\n    <ItemGroup>\n")
	for _, a := range append(args, files...) {
		fmt.Fprintf(&b, "      <CscCommandLineArgs Include=\"%s\"/>\n", escape(a))
	}
	b.WriteString("    </ItemGroup>\n  </Target>\n</Project>\n")
	return []byte(b.String())
}

// escape makes text plain for MSBuild, which would call functions named in it, and XML.
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`%$@();?*'"<>&`, r) || r < ' ' {
			fmt.Fprintf(&b, "%%%02X", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func symbols() string {
	out := []string{"DEBUG", "TRACE", "NET", "NETCOREAPP", fmt.Sprintf("NET%d_0", Major)}
	for n := 5; n <= Major; n++ {
		out = append(out, fmt.Sprintf("NET%d_0_OR_GREATER", n))
	}
	return strings.Join(out, ";")
}

func globalUsings(web bool) string {
	list := []string{"System", "System.Collections.Generic", "System.IO", "System.Linq", "System.Net.Http", "System.Threading", "System.Threading.Tasks"}
	if web {
		list = append(list, "System.Net.Http.Json", "Microsoft.AspNetCore.Builder", "Microsoft.AspNetCore.Hosting", "Microsoft.AspNetCore.Http", "Microsoft.AspNetCore.Routing",
			"Microsoft.Extensions.Configuration", "Microsoft.Extensions.DependencyInjection", "Microsoft.Extensions.Hosting", "Microsoft.Extensions.Logging")
	}
	var b strings.Builder
	for _, n := range list {
		fmt.Fprintf(&b, "global using %s;\n", n)
	}
	return b.String()
}

// system lists the reference assemblies of .NET and ASP.NET.
func (p Places) system() []string {
	var out []string
	for _, pack := range []string{"Microsoft.NETCore.App.Ref", "Microsoft.AspNetCore.App.Ref"} {
		dirs, _ := filepath.Glob(filepath.Join(p.Root, "packs", pack, "*", "ref", "net*"))
		slices.SortFunc(dirs, func(a, b string) int {
			return compare(filepath.Base(filepath.Dir(filepath.Dir(a))), filepath.Base(filepath.Dir(filepath.Dir(b))))
		})
		if len(dirs) > 0 {
			list, _ := filepath.Glob(filepath.Join(dirs[len(dirs)-1], "*.dll"))
			out = append(out, list...)
		}
	}
	return out
}

// libraries lists the files of packages and of those they need, as far as NuGet has
// downloaded them; missing are the named ones that are not there.
func (p Places) libraries(packages map[string]string) (files, missing []string) {
	type want struct {
		id, version string
		direct      bool
	}
	var queue []want
	for id, v := range packages {
		queue = append(queue, want{id, v, true})
	}
	slices.SortFunc(queue, func(a, b want) int { return strings.Compare(a.id, b.id) })
	seen := map[string]bool{}
	for len(queue) > 0 {
		w := queue[0]
		queue = queue[1:]
		if seen[w.id] {
			continue
		}
		seen[w.id] = true
		dir := p.pkg(w.id, w.version)
		if dir == "" {
			if w.direct {
				missing = append(missing, w.id)
			}
			continue
		}
		for _, kind := range []string{"ref", "lib"} {
			if d := framework(filepath.Join(dir, kind)); d != "" {
				list, _ := filepath.Glob(filepath.Join(d, "*.dll"))
				files = append(files, list...)
				break
			}
		}
		for _, e := range elements(filepath.Join(dir, w.id+".nuspec")) {
			if id := strings.ToLower(e.attr["id"]); e.name == "dependency" && id != "" {
				queue = append(queue, want{id: id, version: strings.Trim(e.attr["version"], "[]() ")})
			}
		}
	}
	return files, missing
}

// pkg is the directory of a package: of the version, or of the newest there is.
func (p Places) pkg(id, version string) string {
	if p.Packages == "" || id == "" || strings.ContainsAny(id+version, `/\*?[`) || strings.Contains(id+version, "..") {
		return ""
	}
	dir := filepath.Join(p.Packages, id)
	if version != "" && exists(filepath.Join(dir, strings.ToLower(version))) {
		return filepath.Join(dir, strings.ToLower(version))
	}
	list, _ := os.ReadDir(dir)
	best := ""
	for _, e := range list {
		if e.IsDir() && (best == "" || compare(e.Name(), best) > 0) {
			best = e.Name()
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(dir, best)
}

var (
	modern   = regexp.MustCompile(`^net(\d+)\.0$`)
	older    = regexp.MustCompile(`^(netcoreapp|netstandard)(\d+)\.(\d+)$`)
	numbered = regexp.MustCompile(`\d+`)
)

// framework is the directory of a package for the newest .NET there is.
func framework(dir string) string {
	list, _ := os.ReadDir(dir)
	best, found := 0, ""
	for _, e := range list {
		n := 0
		if m := modern.FindStringSubmatch(e.Name()); m != nil {
			n, _ = strconv.Atoi(m[1])
			n *= 1000
		} else if m := older.FindStringSubmatch(e.Name()); m != nil {
			major, _ := strconv.Atoi(m[2])
			minor, _ := strconv.Atoi(m[3])
			if n = major*10 + minor; m[1] == "netcoreapp" {
				n += 100
			}
		}
		if n > best {
			best, found = n, filepath.Join(dir, e.Name())
		}
	}
	return found
}

// number reads the first three numbers of a version.
func number(v string) (out [3]int) {
	for i, s := range numbered.FindAllString(v, 3) {
		out[i], _ = strconv.Atoi(s)
	}
	return out
}

// compare orders versions; one before a release is older than it.
func compare(a, b string) int {
	x, y := number(a), number(b)
	if c := slices.Compare(x[:], y[:]); c != 0 {
		return c
	}
	if pa, pb := strings.Contains(a, "-"), strings.Contains(b, "-"); pa != pb {
		if pa {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// Downloaded changes when NuGet has fetched something: the answers are others then.
func (p Places) Downloaded() string {
	st, err := os.Stat(p.Packages)
	if err != nil {
		return ""
	}
	return strconv.FormatInt(st.ModTime().Unix(), 36)
}

func exists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}
