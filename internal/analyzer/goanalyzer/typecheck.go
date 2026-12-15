package goanalyzer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// metadataMode asks go list for the package graph only. Anything that needs
// types would make it compile every package and test of the repository first,
// which takes most of a minute on a cold build cache.
const metadataMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
	packages.NeedDeps | packages.NeedModule | packages.NeedTypesSizes

// checker type-checks packages. It remembers dependencies, so modules of one
// repository that use the same ones share the work.
type checker struct {
	fset *token.FileSet
	deps map[string]*packages.Package // by the files a package and its imports consist of
	// progress is called after every package, one call at a time.
	progress func(done, total int)
}

func newChecker() *checker {
	return &checker{fset: token.NewFileSet(), deps: map[string]*packages.Package{}, progress: func(int, int) {}}
}

// check fills in types for roots and everything they import, from source and
// without compiling. Packages for which full returns true keep syntax and type
// information; of the others only declarations are checked, not function bodies.
func (c *checker) check(ctx context.Context, roots []*packages.Package, full func(*packages.Package) bool) error {
	var all []*packages.Package // dependencies first
	packages.Visit(roots, nil, func(p *packages.Package) { all = append(all, p) })

	// Equal keys mean equal source all the way down, hence interchangeable types.
	keys := make(map[*packages.Package]string, len(all))
	reuse := map[*packages.Package]*packages.Package{}
	for _, p := range all {
		h := sha256.New()
		fmt.Fprintln(h, p.PkgPath, p.CompiledGoFiles)
		for _, path := range slices.Sorted(maps.Keys(p.Imports)) {
			fmt.Fprintln(h, path, keys[p.Imports[path]])
		}
		keys[p] = string(h.Sum(nil))
		if !full(p) {
			if known := c.deps[keys[p]]; known != nil {
				reuse[p] = known
			}
		}
	}

	done := make(map[*packages.Package]chan struct{}, len(all))
	for _, p := range all {
		done[p] = make(chan struct{})
	}
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	var counting sync.Mutex
	checked := 0
	for _, p := range all {
		wg.Go(func() {
			defer close(done[p])
			for _, dep := range p.Imports {
				<-done[dep]
			}
			slots <- struct{}{}
			defer func() { <-slots }()
			switch known := reuse[p]; {
			case ctx.Err() != nil:
			case known != nil:
				p.Fset, p.Types, p.IllTyped, p.Errors = c.fset, known.Types, known.IllTyped, known.Errors
			default:
				checkPackage(c.fset, p, full(p))
			}
			counting.Lock()
			defer counting.Unlock()
			checked++
			c.progress(checked, len(all))
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, p := range all {
		if !full(p) {
			c.deps[keys[p]] = p
		}
	}
	return nil
}

func checkPackage(fset *token.FileSet, p *packages.Package, full bool) {
	p.Fset = fset
	if p.PkgPath == "unsafe" {
		p.Types = types.Unsafe
		return
	}
	defer func() {
		// Unusual code can trip the type checker; that must cost one package, not the process.
		if r := recover(); r != nil {
			p.IllTyped = true
			p.Errors = append(p.Errors, packages.Error{Msg: fmt.Sprintf("type checker failed: %v", r), Kind: packages.TypeError})
		}
	}()

	var files []*ast.File
	for _, name := range p.CompiledGoFiles {
		src, err := os.ReadFile(name)
		if err != nil {
			p.Errors = append(p.Errors, packages.Error{Pos: name, Msg: err.Error(), Kind: packages.UnknownError})
			continue
		}
		f, err := parser.ParseFile(fset, name, src, parser.AllErrors|parser.SkipObjectResolution)
		if f != nil {
			files = append(files, f)
		}
		var list scanner.ErrorList
		if errors.As(err, &list) {
			for _, e := range list {
				p.Errors = append(p.Errors, packages.Error{Pos: e.Pos.String(), Msg: e.Msg, Kind: packages.ParseError})
			}
		}
	}

	conf := types.Config{
		Importer:         importerFor(p),
		IgnoreFuncBodies: !full,
		Sizes:            p.TypesSizes,
		Error: func(err error) {
			var e types.Error
			if errors.As(err, &e) {
				p.Errors = append(p.Errors, packages.Error{Pos: e.Fset.Position(e.Pos).String(), Msg: e.Msg, Kind: packages.TypeError})
			}
		},
	}
	if p.Module != nil && p.Module.GoVersion != "" {
		conf.GoVersion = "go" + p.Module.GoVersion
	}
	var info *types.Info
	if full {
		info = &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
			Implicits: map[ast.Node]types.Object{}, Instances: map[*ast.Ident]types.Instance{}, Scopes: map[ast.Node]*types.Scope{},
			Selections: map[*ast.SelectorExpr]*types.Selection{}, FileVersions: map[*ast.File]string{},
		}
		p.Syntax, p.TypesInfo = files, info
	}
	p.Types = types.NewPackage(p.PkgPath, p.Name)
	_ = types.NewChecker(&conf, fset, p.Types, info).Files(files) // reported through conf.Error

	p.IllTyped = len(p.Errors) > 0
	for _, dep := range p.Imports {
		p.IllTyped = p.IllTyped || dep.IllTyped
	}
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

func importerFor(p *packages.Package) types.Importer {
	return importerFunc(func(path string) (*types.Package, error) {
		if path == "unsafe" {
			return types.Unsafe, nil
		}
		dep := p.Imports[path]
		switch {
		case dep == nil:
			return nil, errors.New("package not found")
		case dep.Types == nil || len(dep.CompiledGoFiles) == 0:
			if len(dep.Errors) > 0 {
				return nil, errors.New(strings.TrimSpace(dep.Errors[0].Msg))
			}
			return nil, errors.New("no Go files for this platform")
		}
		return dep.Types, nil
	})
}
