package goanalyzer

import (
	"context"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"golang.org/x/tools/go/packages"
)

// The go command refuses a whole module for one thing it does not like: a newer Go
// version in go.mod, a vendor directory that does not fit, a broken line. The code
// itself is still there, so its packages are put together by hand then. Libraries are
// missing, the standard one and the packages of the repository are not.

// loadLoose returns the type-checked packages of a group without asking go about it.
func (a *Analyzer) loadLoose(ctx context.Context, c *checker, g loadGroup) ([]*packages.Package, error) {
	sources := a.sourcesOf(g)
	std := map[string]*packages.Package{}
	var names []string
	for _, s := range sources {
		for _, imp := range s.imports {
			if first, _, _ := strings.Cut(imp, "/"); !strings.Contains(first, ".") && imp != "C" && !slices.Contains(names, imp) && !a.ownPath(imp) {
				names = append(names, imp)
			}
		}
	}
	if len(names) > 0 {
		slices.Sort(names)
		// Outside of any module: there is nothing that go could dislike.
		pkgs, err := packages.Load(&packages.Config{Context: ctx, Dir: os.TempDir(), Mode: metadataMode,
			Env: append(os.Environ(), "GOWORK=off", "GOFLAGS=", "GO111MODULE=on")}, names...)
		if err != nil {
			return nil, err
		}
		for _, p := range pkgs {
			if len(p.CompiledGoFiles) > 0 || p.PkgPath == "unsafe" {
				std[p.PkgPath] = p
			}
		}
	}

	pkgs := loosePackages(sources, std)
	if len(pkgs) == 0 {
		return nil, errNoPackages
	}
	if err := c.check(ctx, pkgs, a.ownPackage); err != nil {
		return nil, err
	}
	return pkgs, nil
}

// ownPath reports whether an import path belongs to a module of the repository.
func (a *Analyzer) ownPath(p string) bool {
	return slices.ContainsFunc(a.Decls.Mods, func(m codeindex.Module) bool { return p == m.Path || strings.HasPrefix(p, m.Path+"/") })
}

// looseSource is a file that is built on this platform.
type looseSource struct {
	file, dir, name string // the name is that of the package
	pkgPath         string // without "_test"
	test            bool
	imports         []string
}

func (a *Analyzer) sourcesOf(g loadGroup) []looseSource {
	var out []looseSource
	for _, p := range slices.Sorted(maps.Keys(a.Decls.Files)) {
		i := slices.IndexFunc(a.Decls.Mods, func(m codeindex.Module) bool { return m.Dir == "." || strings.HasPrefix(p, m.Dir+"/") }) // the deepest first
		if i < 0 || !slices.Contains(g.mods, a.Decls.Mods[i].Dir) {
			continue
		}
		full := filepath.Join(a.root, filepath.FromSlash(p))
		if ok, err := build.Default.MatchFile(filepath.Dir(full), filepath.Base(full)); err != nil || !ok {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), full, nil, parser.ImportsOnly)
		if err != nil {
			continue
		}
		s := looseSource{file: full, dir: path.Dir(p), name: f.Name.Name, pkgPath: a.Decls.PkgPath(path.Dir(p)), test: strings.HasSuffix(p, "_test.go")}
		for _, imp := range f.Imports {
			if v, err := strconv.Unquote(imp.Path.Value); err == nil {
				s.imports = append(s.imports, v)
			}
		}
		out = append(out, s)
	}
	return out
}

// loosePackages groups files the way go does: the package, the package with its own
// tests, and the tests in a package of their own.
func loosePackages(sources []looseSource, std map[string]*packages.Package) []*packages.Package {
	type parts struct {
		code, inside, outside []looseSource
	}
	dirs := map[string]*parts{}
	for _, s := range sources {
		d := dirs[s.pkgPath]
		if d == nil {
			d = &parts{}
			dirs[s.pkgPath] = d
		}
		switch {
		case !s.test:
			d.code = append(d.code, s)
		case strings.HasSuffix(s.name, "_test"):
			d.outside = append(d.outside, s)
		default:
			d.inside = append(d.inside, s)
		}
	}
	sizes := types.SizesFor("gc", runtime.GOARCH)
	plain := map[string]*packages.Package{}
	wants := map[*packages.Package][]string{}
	var out []*packages.Package
	add := func(id, pkgPath string, files ...looseSource) *packages.Package {
		p := &packages.Package{ID: id, PkgPath: pkgPath, Name: files[0].name, Imports: map[string]*packages.Package{}, TypesSizes: sizes}
		for _, f := range files {
			p.GoFiles = append(p.GoFiles, f.file)
			wants[p] = append(wants[p], f.imports...)
		}
		p.CompiledGoFiles = p.GoFiles
		out = append(out, p)
		return p
	}
	for _, pkgPath := range slices.Sorted(maps.Keys(dirs)) {
		d := dirs[pkgPath]
		if len(d.code) > 0 {
			plain[pkgPath] = add(pkgPath, pkgPath, d.code...)
		}
		if len(d.inside) > 0 {
			add(pkgPath+" [tests]", pkgPath, append(slices.Clone(d.code), d.inside...)...)
		}
		if len(d.outside) > 0 {
			add(pkgPath+"_test [tests]", pkgPath+"_test", d.outside...)
		}
	}
	for _, p := range out {
		for _, imp := range wants[p] {
			if dep := plain[imp]; dep != nil {
				p.Imports[imp] = dep
			} else if dep := std[imp]; dep != nil {
				p.Imports[imp] = dep
			}
		}
	}
	cutCycles(out)
	return out
}

// cutCycles drops imports that lead back: the checker waits for imports, and go is
// not there to refuse such code.
func cutCycles(pkgs []*packages.Package) {
	const open, done = 1, 2
	state := map[*packages.Package]int{}
	var visit func(p *packages.Package)
	visit = func(p *packages.Package) {
		state[p] = open
		for _, name := range slices.Sorted(maps.Keys(p.Imports)) {
			switch dep := p.Imports[name]; state[dep] {
			case open:
				delete(p.Imports, name)
			case done:
			default:
				visit(dep)
			}
		}
		state[p] = done
	}
	for _, p := range pkgs {
		if state[p] == 0 {
			visit(p)
		}
	}
}
