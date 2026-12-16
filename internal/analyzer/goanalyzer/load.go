// Package goanalyzer implements analyzer.Analyzer for Go on top of go/packages,
// SSA and VTA. The head commit is exported to a temporary directory, loaded once
// and dropped; code under review is type-checked but never run.
package goanalyzer

import (
	"context"
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/modules"
)

const (
	maxProblems    = 20
	staleExportAge = 24 * time.Hour
)

// Analyzer is the Go implementation of analyzer.Analyzer.
type Analyzer struct {
	// Cache is optional; set it before Load.
	Cache *Cache
	// Modules find registered entry points; set them before Load if not all are wanted.
	Modules []entries.Module

	cacheDir string
	key      string // of a result worth keeping, or ""
	status   analyzer.Status

	src      analyzer.Source
	root     string // export directory, valid during Load
	ix       *index
	callees  map[analyzer.SymbolID][]analyzer.Edge
	typeUses map[analyzer.SymbolID][]analyzer.Edge
	callers  map[analyzer.SymbolID][]analyzer.Edge
	entries  []analyzer.Entry
	regs     map[string][]registration // by file
	nav      *navIndex
	found    []found // in the whole commit, see markers.go

	likeOnce sync.Once
	like     *likeness // see likeness

	entryOnce sync.Once
	isEntry   map[analyzer.SymbolID]bool // see Effects

	namesOnce sync.Once
	names     map[string][]analyzer.SymbolID // see byName
}

var (
	_ analyzer.Analyzer   = (*Analyzer)(nil)
	_ analyzer.Keeper     = (*Analyzer)(nil)
	_ analyzer.Marking    = (*Analyzer)(nil)
	_ analyzer.Measuring  = (*Analyzer)(nil)
	_ analyzer.Reaching   = (*Analyzer)(nil)
	_ analyzer.Mentioning = (*Analyzer)(nil)
)

// New returns an analyzer that keeps its temporary exports under cacheDir.
func New(cacheDir string) *Analyzer {
	return &Analyzer{cacheDir: cacheDir, ix: newIndex(nil), nav: newNavIndex(), Modules: modules.Builtin()}
}

// Load exports, type-checks and indexes the head commit. Code that does not
// build lowers the returned mode; an error means there is nothing to work with.
func (a *Analyzer) Load(ctx context.Context, src analyzer.Source, progress func(analyzer.Progress)) (analyzer.Status, error) {
	if progress == nil {
		progress = func(analyzer.Progress) {}
	}
	stage := func(name string) { progress(analyzer.Progress{Stage: name}) }
	// Loading allocates a lot and keeps most of it until the end, so frequent
	// collections only cost time. An explicit GOGC is left alone.
	if old := debug.SetGCPercent(200); old != 100 {
		debug.SetGCPercent(old)
	} else {
		defer debug.SetGCPercent(old)
	}

	a.src = src
	if a.Cache != nil {
		stage(analyzer.StageCache)
	}
	if st, ok := a.reuse(ctx, src); ok {
		a.status = st
		return st, nil
	}
	if ctx.Err() != nil {
		return analyzer.Status{}, ctx.Err()
	}
	loads, st, err := a.typeCheck(ctx, src, progress)
	if err != nil {
		return analyzer.Status{}, err
	}

	stage(analyzer.StageGraph)
	a.ix.prefer(a.typeChecked(loads))
	a.entries, st.Unseen, st.Failed = a.detectEntries(loads)
	gb := newGraphBuilder(a)
	var names sync.WaitGroup // independent of the graph, so built next to it
	names.Go(func() {
		for _, pkgs := range loads {
			a.indexNames(pkgs)
		}
	})
	a.noteInterfaces(loads)
	a.noteEffects(loads)
	names.Go(func() { a.found = a.detect(loads) })
	for _, pkgs := range loads {
		if ctx.Err() == nil {
			gb.add(pkgs)
		}
	}
	names.Wait()
	a.ix.notes = nil
	if ctx.Err() != nil {
		return analyzer.Status{}, ctx.Err()
	}
	a.callees, a.callers, a.typeUses = gb.finish()
	st.Problems = append(st.Problems, gb.problems...)
	a.summarize(&st, loads)
	a.entries = append(a.entries, a.declaredEntries(a.entries, st.Mode != analyzer.ModeAST)...)
	sortEntries(a.entries)
	if !repeatable(loads) {
		a.key = ""
	}
	a.status = st
	return st, nil
}

// typeCheck exports the head commit, indexes its declarations and type-checks it.
func (a *Analyzer) typeCheck(ctx context.Context, src analyzer.Source, progress func(analyzer.Progress)) (loads [][]*packages.Package, st analyzer.Status, err error) {
	stage := func(name string) { progress(analyzer.Progress{Stage: name}) }
	dir, err := a.exportDir()
	if err != nil {
		return nil, analyzer.Status{}, err
	}
	defer os.RemoveAll(dir)
	a.root = dir

	stage(analyzer.StageExport)
	if err := src.Export(ctx, dir); err != nil {
		return nil, analyzer.Status{}, fmt.Errorf("export head commit: %w", err)
	}
	if err := a.indexTree(ctx); err != nil {
		return nil, analyzer.Status{}, err
	}

	st = analyzer.Status{Mode: analyzer.ModeAST, Problems: []analyzer.Problem{}}
	checker := newChecker()
	checker.progress = func(done, total int) {
		progress(analyzer.Progress{Stage: analyzer.StageCheck, Done: done, Total: total})
	}
	for _, g := range a.loadGroups() {
		stage(analyzer.StageLoad)
		pkgs, err := a.loadPackages(ctx, checker, g)
		if ctx.Err() != nil {
			return nil, analyzer.Status{}, ctx.Err()
		}
		if err != nil && !errors.Is(err, errNoPackages) || err == nil && !a.hasSyntax(pkgs) {
			a.key = "" // may work next time
			msg := "go could not list its packages"
			if err != nil {
				msg = err.Error()
			} else if m := firstError(pkgs); m != "" {
				msg = m
			}
			st.Problems = append(st.Problems, analyzer.Problem{Package: g.name, Message: a.cleanMessage(msg)})
			stage(analyzer.StageLoad)
			pkgs, err = a.loadLoose(ctx, checker, g)
			if ctx.Err() != nil {
				return nil, analyzer.Status{}, ctx.Err()
			}
			if err != nil {
				continue // the first problem is the cause
			}
		} else if err != nil {
			st.Problems = append(st.Problems, analyzer.Problem{Package: g.name, Message: a.cleanMessage(err.Error())})
			continue
		}
		loads = append(loads, pkgs)
	}

	// Nothing reads the files from here on, and building the graph cannot be interrupted.
	os.RemoveAll(dir)
	return loads, st, nil
}

// ChangedSymbols maps the diff to declarations.
func (a *Analyzer) ChangedSymbols(ctx context.Context, files []diffparse.FileDiff) ([]analyzer.ChangedSymbol, error) {
	return changedSymbols(a.ix, files, func(dir string) (map[string][]byte, error) { return a.src.BaseFiles(ctx, dir) })
}

// Symbol returns a declaration by ID.
func (a *Analyzer) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	s, ok := a.nav.extra[id]
	if d := a.ix.syms[id]; d != nil {
		s, ok = d.sym, true
	}
	s.AliasOf = a.nav.aliases[id]
	return s, ok
}

// Callees returns outgoing edges in source order.
func (a *Analyzer) Callees(id analyzer.SymbolID) []analyzer.Edge { return a.callees[id] }

// TypeUses returns the types a type declaration mentions, in source order.
func (a *Analyzer) TypeUses(id analyzer.SymbolID) []analyzer.Edge { return a.typeUses[id] }

// Callers returns incoming edges ordered by call site.
func (a *Analyzer) Callers(id analyzer.SymbolID) []analyzer.Edge { return a.callers[id] }

// exportDir creates a fresh directory and removes ones left behind by killed processes.
func (a *Analyzer) exportDir() (string, error) {
	parent := filepath.Join(a.cacheDir, "export")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("export dir: %w", err)
	}
	if ents, err := os.ReadDir(parent); err == nil {
		for _, e := range ents {
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > staleExportAge {
				os.RemoveAll(filepath.Join(parent, e.Name()))
			}
		}
	}
	dir, err := os.MkdirTemp(parent, "")
	if err != nil {
		return "", fmt.Errorf("export dir: %w", err)
	}
	// go list reports resolved paths; a symlinked cache directory would not match them.
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return dir, nil
}

// indexTree finds modules and indexes every Go file regardless of build tags.
func (a *Analyzer) indexTree(ctx context.Context) error {
	var mods []module
	var goFiles []string
	err := filepath.WalkDir(a.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel := a.rel(p)
		if d.IsDir() {
			if rel != "." && ignoredDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		switch {
		case d.Name() == "go.work":
			if b, err := os.ReadFile(p); err == nil && usesOutsideFiles(rel, b) {
				a.key = ""
			}
		case d.Name() == "go.mod":
			if b, err := os.ReadFile(p); err == nil {
				if usesOutsideFiles(rel, b) {
					a.key = ""
				}
				if mp := modfile.ModulePath(b); mp != "" {
					mods = append(mods, module{dir: path.Dir(rel), path: mp})
				}
			}
		case strings.HasSuffix(rel, ".go"):
			goFiles = append(goFiles, rel)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("index sources: %w", err)
	}
	a.ix = newIndex(mods)
	for _, f := range goFiles {
		src, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(f)))
		if err != nil {
			return fmt.Errorf("index sources: %w", err)
		}
		a.ix.addFile(f, src)
	}
	return nil
}

// loadGroup is a set of modules type-checked together.
type loadGroup struct {
	name, dir string // dir is repo-relative
	patterns  []string
	mods      []string // their directories
	gowork    string
}

// loadGroups puts the modules of a root go.work into one group and every other module into its own.
func (a *Analyzer) loadGroups() []loadGroup {
	inWork := map[string]bool{}
	var groups []loadGroup
	workFile := filepath.Join(a.root, "go.work")
	if b, err := os.ReadFile(workFile); err == nil {
		if w, err := modfile.ParseWork("go.work", b, nil); err == nil {
			g := loadGroup{name: "go.work", dir: ".", gowork: workFile}
			for _, u := range w.Use {
				dir := path.Clean(filepath.ToSlash(u.Path))
				for _, m := range a.ix.mods {
					if m.dir == dir {
						inWork[dir] = true
						g.mods = append(g.mods, dir)
						g.patterns = append(g.patterns, "./"+path.Join(dir, "..."))
					}
				}
			}
			if len(g.patterns) > 0 {
				groups = append(groups, g)
			}
		}
	}
	for _, m := range a.ix.mods {
		if !inWork[m.dir] {
			groups = append(groups, loadGroup{name: m.path, dir: m.dir, patterns: []string{"./..."}, mods: []string{m.dir}, gowork: "off"})
		}
	}
	return groups
}

// loadPackages returns the type-checked packages of the repository reachable from a
// group. That includes modules it imports through a replace directive.
func (a *Analyzer) loadPackages(ctx context.Context, c *checker, g loadGroup) ([]*packages.Package, error) {
	roots, err := packages.Load(&packages.Config{
		Context: ctx,
		Dir:     filepath.Join(a.root, filepath.FromSlash(g.dir)),
		Mode:    metadataMode,
		Tests:   true,
		Env:     append(os.Environ(), "GOWORK="+g.gowork),
	}, g.patterns...)
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, errNoPackages
	}
	dropForeignFiles(roots)
	if err := c.check(ctx, roots, a.ownPackage); err != nil {
		return nil, err
	}
	pkgs := slices.Clone(roots)
	packages.Visit(roots, nil, func(p *packages.Package) {
		if a.ownPackage(p) && !slices.Contains(roots, p) {
			pkgs = append(pkgs, p)
		}
	})
	return pkgs, nil
}

// dropForeignFiles undoes a guess of go/packages: for a package that cannot be found
// it takes the position of the error, which is in an importer, for a file of the
// package. The importer would be checked a second time under the wrong name.
func dropForeignFiles(roots []*packages.Package) {
	packages.Visit(roots, nil, func(p *packages.Package) {
		if notFound(p) {
			p.GoFiles, p.CompiledGoFiles = nil, nil
		}
	})
}

// notFound reports whether go list knows no directory for a package, only an error.
func notFound(p *packages.Package) bool { return p.Dir == "" && len(p.Errors) > 0 }

// hasSyntax reports whether any code of the repository was read.
func (a *Analyzer) hasSyntax(pkgs []*packages.Package) bool {
	return slices.ContainsFunc(pkgs, func(p *packages.Package) bool { return a.ownPackage(p) && len(p.Syntax) > 0 })
}

func firstError(pkgs []*packages.Package) string {
	for _, p := range pkgs {
		if len(p.Errors) > 0 {
			return p.Errors[0].Msg
		}
	}
	return ""
}

// ownPackage reports whether a package is code of the repository, vendored copies excluded.
func (a *Analyzer) ownPackage(p *packages.Package) bool {
	if len(p.GoFiles) == 0 {
		return false
	}
	file := a.rel(p.GoFiles[0])
	return file != "" && !ignoredPath(file)
}

// summarize derives the mode and the list of problems.
func (a *Analyzer) summarize(st *analyzer.Status, loads [][]*packages.Package) {
	loaded, broken := false, len(st.Problems) > 0
	seen := map[string]bool{}
	for _, pkgs := range loads {
		packages.Visit(pkgs, nil, func(p *packages.Package) { // dependencies first: they are the cause
			own := a.ownPackage(p)
			if len(p.Syntax) > 0 {
				loaded = true
			}
			if own && p.IllTyped || slices.Contains(pkgs, p) && len(p.Errors) > 0 {
				broken = true
			}
			if len(p.Errors) == 0 || seen[p.PkgPath] {
				return
			}
			if notFound(p) && !slices.Contains(pkgs, p) {
				// Once here instead of in every package that imports it.
				seen[p.PkgPath] = true
				msg := explainMissing(strings.TrimSpace(p.Errors[0].Msg))
				if pos := p.Errors[0].Pos; pos != "" && pos != "-" {
					msg = pos + ": " + msg
				}
				st.Problems = append(st.Problems, analyzer.Problem{Package: p.PkgPath, Message: a.cleanMessage(msg)})
				return
			}
			if !slices.Contains(pkgs, p) && len(p.CompiledGoFiles) == 0 {
				return // no files for this platform: reported where it is imported
			}
			seen[p.PkgPath] = true
			errs := slices.DeleteFunc(slices.Clone(p.Errors), func(e packages.Error) bool { return importsMissing(p, e) })
			if len(errs) == 0 {
				return
			}
			e := errs[0]
			for _, x := range errs {
				if x.Kind == packages.TypeError || x.Kind == packages.ParseError {
					e = x // more precise than go list's summary
					break
				}
			}
			msg := e.Msg
			if e.Pos != "" && e.Pos != "-" {
				msg = e.Pos + ": " + msg
			}
			st.Problems = append(st.Problems, analyzer.Problem{Package: p.PkgPath, Message: a.cleanMessage(msg)})
		})
	}
	var cgo []string
	for _, f := range a.ix.files {
		if f.cgo && !slices.Contains(cgo, f.pkgPath) {
			cgo = append(cgo, f.pkgPath)
		}
	}
	slices.Sort(cgo)
	for _, pkg := range cgo {
		broken = true
		st.Problems = append(st.Problems, analyzer.Problem{Package: pkg, Message: "uses cgo: calls made in files that import \"C\" are not analyzed"})
	}
	switch {
	case !loaded:
		st.Mode = analyzer.ModeAST
	case broken:
		st.Mode = analyzer.ModePartial
	default:
		st.Mode = analyzer.ModeFull
	}
	if len(st.Problems) > maxProblems {
		st.Problems = st.Problems[:maxProblems]
	}
}

// importsMissing reports whether an error of p only says that an import was not found.
func importsMissing(p *packages.Package, e packages.Error) bool {
	for path, dep := range p.Imports {
		if notFound(dep) && strings.HasPrefix(e.Msg, "could not import "+path+" (") {
			return true
		}
	}
	return false
}

// explainMissing adds what to do when Go could not download a module. Other reasons,
// such as a missing line in go.mod, already say it.
func explainMissing(reason string) string {
	for _, sign := range []string{
		"unrecognized import path", "exit status", "dial tcp", "reading http", "unknown revision", "no secure protocol found",
		"could not read Username", "Permission denied",
	} {
		if strings.Contains(reason, sign) {
			return reason + "\nGo could not download this module. Run `go mod download` in the repository, then start rabbithole again. " +
				"A private module needs its host in GOPRIVATE (`go env -w GOPRIVATE=…`) and git access to it without a password prompt."
		}
	}
	return reason
}

// cleanMessage hides the temporary export directory.
func (a *Analyzer) cleanMessage(s string) string {
	s = strings.ReplaceAll(s, a.root+string(filepath.Separator), "")
	return strings.TrimSpace(strings.ReplaceAll(s, a.root, "."))
}

// rel converts an absolute path inside the export to a repo-relative one, or "".
func (a *Analyzer) rel(p string) string {
	if p == a.root {
		return "."
	}
	if r, ok := strings.CutPrefix(p, a.root+string(filepath.Separator)); ok {
		return filepath.ToSlash(r)
	}
	return ""
}

// position resolves pos ignoring //line directives; the path is "" outside the repository.
func (a *Analyzer) position(fset *token.FileSet, pos token.Pos) (string, token.Position) {
	if !pos.IsValid() {
		return "", token.Position{}
	}
	p := fset.PositionFor(pos, false)
	return a.rel(p.Filename), p
}

// declAt returns the innermost declaration around pos, or nil outside the repository.
func (a *Analyzer) declAt(fset *token.FileSet, pos token.Pos) *decl {
	file, p := a.position(fset, pos)
	if file == "" {
		return nil
	}
	return a.ix.enclosing(file, p.Offset)
}

// declOf returns the declaration an object belongs to. Modules of the repository
// that import each other are loaded separately and see each other as compiled
// packages without usable positions; there the name decides.
func (a *Analyzer) declOf(fset *token.FileSet, obj types.Object) *decl {
	if d := a.declAt(fset, obj.Pos()); d != nil {
		return d
	}
	return a.declNamed(obj)
}

func (a *Analyzer) declNamed(obj types.Object) *decl {
	if obj.Pkg() == nil {
		return nil
	}
	name := obj.Name()
	if f, ok := obj.(*types.Func); ok && f.Signature().Recv() != nil {
		t := f.Signature().Recv().Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		n, ok := t.(*types.Named)
		if !ok {
			return nil
		}
		if types.IsInterface(n) {
			name = n.Obj().Name()
		} else {
			name = "(" + n.Obj().Name() + ")." + name
		}
	} else if obj.Parent() != obj.Pkg().Scope() {
		return nil
	}
	return a.ix.syms[analyzer.SymbolID(obj.Pkg().Path()+"."+name)]
}

// typeChecked lists the repository files that were compiled for this platform.
func (a *Analyzer) typeChecked(loads [][]*packages.Package) map[string]bool {
	out := map[string]bool{}
	for _, pkgs := range loads {
		for _, p := range pkgs {
			for _, f := range p.Syntax {
				if file, _ := a.position(p.Fset, f.Package); file != "" {
					out[file] = true
				}
			}
		}
	}
	return out
}
