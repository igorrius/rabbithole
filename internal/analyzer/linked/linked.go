// Package linked is an analyzer for languages with a language server. The syntax
// says where code calls something, the server says what it calls; the graph, routes
// and the rest are made from that by codeindex. It knows no language: what to start
// is in lang.Server.
package linked

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/structure"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/lsp"
	"github.com/igorrius/rabbithole/internal/parallel"
	"github.com/igorrius/rabbithole/internal/syntax"
	"github.com/igorrius/rabbithole/internal/tools"
)

// Analyzer of one language. Until Load, and without its program, it knows what
// structure knows.
type Analyzer struct {
	*structure.Analyzer
	lang lang.Language
	cfg  Config

	root   string          // the exported commit
	src    analyzer.Source // nil without a program, and once closed
	code   analyzer.Source // what Load was given
	key    string          // to save the result under, if it is new
	tool   tools.Found
	mu     sync.Mutex
	client *lsp.Client // for navigation; started again when needed
	used   time.Time
	notes  []string // on libraries: what will be missing in the answers
	extra  sync.Map // analyzer.SymbolID to analyzer.Symbol: names that are no declarations
	lines  sync.Map // path to []string
}

// Config says where things are on this computer.
type Config struct {
	Home     string // of rabbithole, with installed tools
	CacheDir string // of the repository, for the exported commit
	Repo     string // the working copy: no program is taken from there
	// Program is set by the user in the settings; "" to look for it.
	Program string
	// Modules find entry points; those for other languages are left out.
	Modules []entries.Module
	// Store keeps the index for later runs; it may be nil. Refresh: do not read it.
	Store   Store
	Refresh bool
	Warn    func(error)
}

// Store keeps packed results of Load. The key says everything a result depends on.
type Store interface {
	Analysis(ctx context.Context, key string) (data []byte, ok bool, err error)
	SaveAnalysis(ctx context.Context, key string, data []byte) error
}

// New returns an analyzer for a language that has a server.
func New(l lang.Language, cfg Config) *Analyzer {
	return &Analyzer{Analyzer: structure.New(l), lang: l, cfg: cfg}
}

// staleExport is the age at which an exported commit left behind by a killed process is removed.
const staleExport = 24 * time.Hour

// Load reads the structure, then asks the server about every call.
func (a *Analyzer) Load(ctx context.Context, src analyzer.Source, progress func(analyzer.Progress)) (analyzer.Status, error) {
	if progress == nil {
		progress = func(analyzer.Progress) {}
	}
	a.code = src
	st, err := a.Analyzer.Load(ctx, src, progress)
	if err != nil {
		return st, err
	}
	srv := a.lang.Server
	found, err := tools.Find(ctx, srv.Tool, a.cfg.Home, a.cfg.Program, a.cfg.Repo)
	if err != nil {
		st.Problems = append(st.Problems, analyzer.Problem{Package: a.lang.Name, Message: missing(srv.Tool, err), Kind: analyzer.ProblemProgram})
		a.Status = st
		return st, nil
	}
	a.tool, a.src = found, src
	if saved, ok := a.reuse(ctx, src); ok {
		go a.idle()
		return saved, nil
	}

	progress(analyzer.Progress{Stage: analyzer.StageExport})
	if err := a.export(ctx); err != nil {
		return st, err
	}
	client, err := a.start(ctx)
	if err != nil {
		st.Problems = append(st.Problems, analyzer.Problem{Package: a.lang.Name, Message: err.Error()})
		a.Status = st
		return st, nil
	}
	a.client, a.used = client, time.Now()
	for _, n := range a.notes {
		st.Problems = append(st.Problems, analyzer.Problem{Package: a.lang.Name, Message: n, Kind: analyzer.ProblemLibraries})
	}

	edges, lost, total, err := a.link(ctx, client, progress)
	if err != nil {
		if ctx.Err() != nil {
			return st, context.Cause(ctx)
		}
		st.Problems = append(st.Problems, analyzer.Problem{Package: a.lang.Name, Message: fmt.Sprintf("%s stopped: %v", found.Path, err)})
		a.Status = st
		return st, nil
	}
	st.Unseen, st.Failed = a.Status.Unseen, a.Status.Failed // of the modules
	st.Mode = analyzer.ModeFull
	if lost.count > 0 {
		st.Mode = analyzer.ModePartial
		st.Problems = append(st.Problems, analyzer.Problem{Package: a.lang.Name, Kind: analyzer.ProblemCalls, Message: lost.text(total)})
	}
	a.Seal(edges, nil)
	a.Status = st
	if a.Traced, err = a.trace(ctx); err != nil {
		if ctx.Err() != nil {
			return st, err
		}
		a.warn(err)
	}
	go a.idle()
	return st, nil
}

// export writes the head commit for the server, with the libraries of the working copy.
func (a *Analyzer) export(ctx context.Context) error {
	dir, err := exportDir(a.cfg.CacheDir)
	if err != nil {
		return err
	}
	if err := a.src.Export(ctx, dir); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("export head commit: %w", err)
	}
	a.root = dir
	if err := remove(dir, a.lang.Server.Remove); err != nil {
		return fmt.Errorf("settings of the project: %w", err)
	}
	a.notes = libraries(a.lang.Server.Libraries, a.cfg.Repo, dir)
	return nil
}

// remove deletes files of these names, wherever they are.
func remove(dir string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir || !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, d.Name()) }) {
			return err
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
}

func missing(t tools.Tool, err error) string {
	name := t.Name
	if t.Major > 0 {
		name = fmt.Sprintf("%s %d", t.Name, t.Major)
	}
	if errors.Is(err, tools.ErrMissing) && err.Error() == tools.ErrMissing.Error() {
		return fmt.Sprintf("%s is not installed, so only the structure of the code is known. It can be installed in the settings.", name)
	}
	return fmt.Sprintf("%s could not be used, so only the structure of the code is known: %v", name, err)
}

// start runs the server with nothing of the environment of rabbithole: no secrets,
// and no npm or other programs to fetch things with.
func (a *Analyzer) start(ctx context.Context) (*lsp.Client, error) {
	home := a.home()
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	for name, text := range a.lang.Server.Home {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			return nil, err
		}
	}
	// An empty PATH would stand for the current directory, which is the reviewed code.
	none := filepath.Join(home, "no-programs")
	if err := os.MkdirAll(none, 0o700); err != nil {
		return nil, err
	}
	env := []string{"HOME=" + home, "XDG_CACHE_HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_DATA_HOME=" + home, "PATH=" + none}
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+home, "SYSTEMROOT="+os.Getenv("SYSTEMROOT"))
	}
	srv := a.lang.Server
	own, err := srv.Tool.Environment()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", srv.Tool.Name, err)
	}
	env = append(env, own...) // the last value of a name counts
	options := srv.Options
	if srv.Setup != nil {
		o, notes, err := srv.Setup(a.root, home)
		if err != nil {
			return nil, err
		}
		options = o
		for _, n := range notes { // it starts again for navigation
			if !slices.Contains(a.notes, n) {
				a.notes = append(a.notes, n)
			}
		}
	}
	dir := a.root
	if srv.Outside {
		dir = none
	}
	c, err := lsp.Start(ctx, lsp.Config{Dir: dir, Command: a.tool.Path, Args: srv.Args, Env: env, Root: a.root, Options: options, Capabilities: srv.Capabilities, Settings: srv.Settings, Ready: srv.Ready})
	if err != nil {
		return nil, fmt.Errorf("%s did not start: %w", a.tool.Path, err)
	}
	return c, nil
}

// site is a call to resolve.
type site struct {
	from analyzer.SymbolID
	path string
	syntax.Site
}

// sites reads the calls in all files, and which files have some outside of any
// declaration.
func (a *Analyzer) sites(ctx context.Context, progress func(analyzer.Progress)) (sites []site, tops map[string]bool, err error) {
	paths := slices.Sorted(maps.Keys(a.Decls.Files))
	found := make([][]site, len(paths))
	done := 0
	var said sync.Mutex
	parallel.Each(ctx, len(paths), func(i int) {
		found[i] = a.sitesOf(paths[i])
		said.Lock()
		defer said.Unlock()
		done++
		progress(analyzer.Progress{Stage: analyzer.StageCheck, Done: done, Total: len(paths)})
	})
	if ctx.Err() != nil {
		return nil, nil, context.Cause(ctx)
	}
	tops = map[string]bool{}
	for i, list := range found {
		sites = append(sites, list...)
		top := a.top(paths[i])
		if slices.ContainsFunc(list, func(s site) bool { return s.from == top }) {
			tops[paths[i]] = true
		}
	}
	return sites, tops, nil
}

func (a *Analyzer) sitesOf(path string) []site {
	g, ok := syntax.For(path)
	if !ok {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(path)))
	if err != nil {
		return nil
	}
	list, err := g.Sites(path, src)
	if err != nil {
		return nil
	}
	out := make([]site, len(list))
	for i, s := range list {
		out[i] = site{from: a.top(path), path: path, Site: s}
		if d := a.Decls.Enclosing(path, s.Off); d != nil {
			out[i].from = d.Sym.ID
		}
	}
	return out
}

// link finds the calls and asks the server what they call.
func (a *Analyzer) link(ctx context.Context, c *lsp.Client, progress func(analyzer.Progress)) (edges []analyzer.Edge, lost lost, total int, err error) {
	pending := a.detect()
	sites, tops, err := a.sites(ctx, progress)
	if err != nil {
		return nil, lost, 0, err
	}
	total = len(sites)
	unbound := 0
	if a.lang.Server.Renames != nil {
		if sites, unbound, err = a.sift(ctx, c, sites, progress); err != nil {
			return nil, lost, 0, err
		}
	}
	leads := a.leads()
	places := make([]lsp.At, len(sites))
	for i, s := range sites {
		places[i] = a.at(s.path, s.Line, s.Col)
	}
	answers := make([][]lsp.Location, len(sites))
	done := 0
	const chunk = 2000
	for from := 0; from < len(places); from += chunk {
		to := min(from+chunk, len(places))
		got, err := lsp.Many(ctx, places[from:to], c.Definition)
		if err != nil && (ctx.Err() != nil || !c.Alive()) {
			return nil, lost, 0, err
		}
		copy(answers[from:], got)
		done = to
		progress(analyzer.Progress{Stage: analyzer.StageCheck, Done: done, Total: len(places)})
	}

	used := map[string]bool{}
	add := func(s site, to analyzer.SymbolID, kind analyzer.EdgeKind) {
		if to == s.from {
			return // recursion says nothing about the way to a change
		}
		edges = append(edges, analyzer.Edge{From: s.from, To: to, Kind: kind, When: s.When, Site: analyzer.Location{Path: s.path, Line: s.Line, Col: s.Col}})
		if s.from == a.top(s.path) {
			used[s.path] = true // the file itself runs code of the repository
		}
	}
	// A method of an interface runs what implements it.
	abstract := map[lsp.Location][]site{}
	for i, s := range sites {
		if len(answers[i]) == 0 {
			if leads(s) {
				lost.add(s)
			}
			continue
		}
		for _, l := range answers[i] {
			if to := a.declAt(l); to != nil {
				add(s, to.Sym.ID, analyzer.EdgeCall)
				if name := a.lang.Server.Constructor; name != "" && to.Sym.Kind == analyzer.KindType {
					if made := a.Decls.Syms[to.Sym.ID+analyzer.SymbolID("."+name)]; made != nil {
						add(s, made.Sym.ID, analyzer.EdgeCall)
					}
				}
			} else if a.typeAround(l) != nil {
				abstract[l] = append(abstract[l], s)
			} // else a library, a parameter, a variable
		}
	}
	var methods []lsp.Location
	for l := range abstract {
		methods = append(methods, l)
	}
	impls, err := lsp.Many(ctx, a.places(methods), c.Implementations)
	if err != nil && (ctx.Err() != nil || !c.Alive()) {
		return nil, lost, 0, err
	}
	if err := a.noteTypes(ctx, c, methods); err != nil {
		return nil, lost, 0, err
	}
	for i, m := range methods {
		a.note(m, impls[i])
		for _, l := range impls[i] {
			if to := a.declAt(l); to != nil {
				for _, s := range abstract[m] {
					add(s, to.Sym.ID, analyzer.EdgeDynamic)
				}
			}
		}
	}
	for path := range tops {
		if used[path] {
			a.entry(path)
		}
	}
	a.tests()
	a.resolve(ctx, c, pending)
	lost.count += unbound
	return edges, lost, total, nil
}

// typeAround returns the type of the repository a location is within, such as the
// interface of a method, or nil.
func (a *Analyzer) typeAround(l lsp.Location) *codeindex.Decl {
	path, ok := a.relative(l.Path)
	if !ok {
		return nil
	}
	line, _ := a.place(path, l.Range.Start)
	for _, d := range a.Decls.AtLine(path, line) {
		if d.Sym.Kind == analyzer.KindType {
			return d
		}
	}
	return nil
}

// places turns locations of the server into places to ask about.
func (a *Analyzer) places(list []lsp.Location) []lsp.At {
	out := make([]lsp.At, len(list))
	for i, l := range list {
		out[i] = lsp.At{Path: l.Path, Position: l.Range.Start}
	}
	return out
}

// tests makes entry points of the tests of test files, such as it("saves", …), and of
// functions whose syntax says that they are run, such as main.
func (a *Analyzer) tests() {
	for _, path := range slices.Sorted(maps.Keys(a.Decls.Files)) {
		g, _ := syntax.For(path)
		for _, d := range a.Decls.Files[path].Decls {
			for _, f := range d.Facts {
				if f.Kind != codeindex.FactEntry {
					continue
				}
				e := analyzer.Entry{Symbol: d.Sym.ID, Kind: analyzer.EntryTest, Tag: "test", Label: d.Sym.Name, Site: d.Sym.Loc}
				if f.Text == syntax.EntryMain {
					e.Kind, e.Tag, e.Label = analyzer.EntryMain, "main", path
				}
				a.Entries = append(a.Entries, e)
			}
			named := g != nil && (d.Sym.Kind == analyzer.KindFunc || d.Sym.Kind == analyzer.KindMethod) && g.TestFunction(d.Sym.Name)
			if d.Sym.Test && (d.Sym.Kind == analyzer.KindHandler || named) {
				a.Entries = append(a.Entries, analyzer.Entry{Symbol: d.Sym.ID, Kind: analyzer.EntryTest, Tag: "test", Label: d.Sym.Name, Site: d.Sym.Loc})
			}
		}
	}
}

// top is the symbol of the code of a file that is outside of any declaration: it
// runs when the file is loaded.
func (a *Analyzer) top(path string) analyzer.SymbolID {
	return analyzer.SymbolID(a.lang.ID + ":" + path + "#")
}

// entry makes the top of a file an entry point.
func (a *Analyzer) entry(path string) {
	id := a.top(path)
	f := a.Decls.Files[path]
	name := filepath.Base(path)
	sym := analyzer.Symbol{ID: id, Name: name, Pkg: f.Pkg, Kind: analyzer.KindFunc, Signature: "code of " + name + " outside of its functions",
		Loc: analyzer.Location{Path: path, Line: 1, Col: 1, StartLine: 1, EndLine: 1}, Test: f.Test}
	a.Names.Extra[id] = sym
	kind, tag := analyzer.EntryMain, "file"
	if f.Test {
		kind, tag = analyzer.EntryTest, "test"
	}
	a.Entries = append(a.Entries, analyzer.Entry{Symbol: id, Kind: kind, Tag: tag, Label: path, Site: sym.Loc})
}

// declAt returns the declaration a location names, if it is one of the repository.
func (a *Analyzer) declAt(l lsp.Location) *codeindex.Decl {
	path, ok := a.relative(l.Path)
	if !ok {
		return nil
	}
	line, col := a.place(path, l.Range.Start)
	if d := a.Decls.Named(path, line, col); d != nil {
		return d
	}
	// Some servers lead to the start of the declaration, not to its name: "class
	// Orders" instead of "Orders". One declared on that very line is meant.
	for _, d := range a.Decls.AtLine(path, line) {
		if d.Sym.Loc.Line == line && d.Sym.Kind != analyzer.KindHandler && d.Sym.Loc.Col > col {
			return d
		}
	}
	return nil
}

// relative is the path of a file in the repository; false for one outside of it,
// or in its libraries.
func (a *Analyzer) relative(p string) (string, bool) {
	rel, err := filepath.Rel(a.root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if slices.Contains(strings.Split(rel, "/"), "node_modules") {
		return "", false
	}
	return rel, true
}

// lineOf returns a line of a file of the commit, from 1.
func (a *Analyzer) lineOf(path string, line int) string {
	v, ok := a.lines.Load(path)
	if !ok {
		// Paths come from the server and the page; only files of the commit are read.
		if !filepath.IsLocal(filepath.FromSlash(path)) || strings.Contains(path, "..") {
			return ""
		}
		full := filepath.Join(a.root, filepath.FromSlash(path))
		if !strings.HasPrefix(full, a.root+string(filepath.Separator)) {
			return ""
		}
		b, err := os.ReadFile(full)
		if err != nil {
			return ""
		}
		v, _ = a.lines.LoadOrStore(path, strings.Split(string(b), "\n"))
	}
	lines := v.([]string)
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

func (a *Analyzer) at(path string, line, col int) lsp.At {
	return lsp.At{Path: filepath.Join(a.root, filepath.FromSlash(path)), Position: lsp.Position{Line: line - 1, Character: lsp.Character(a.lineOf(path, line), col)}}
}

func (a *Analyzer) place(path string, p lsp.Position) (line, col int) {
	return p.Line + 1, lsp.Column(a.lineOf(path, p.Line+1), p.Character)
}

func exportDir(cache string) (string, error) {
	parent := filepath.Join(cache, "export-lsp")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("export dir: %w", err)
	}
	if ents, err := os.ReadDir(parent); err == nil {
		for _, e := range ents {
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > staleExport {
				os.RemoveAll(filepath.Join(parent, e.Name()))
			}
		}
	}
	dir, err := os.MkdirTemp(parent, "")
	if err != nil {
		return "", fmt.Errorf("export dir: %w", err)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return dir, nil
}

// home is the private home of the server, beside the exported commit and not in it:
// the commit could bring settings of its own there.
func (a *Analyzer) home() string { return a.root + "-home" }
