package goanalyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// graphBuilder collects edges. Calls through interfaces and function values come
// from VTA; static calls, function values and uses come from syntax and types, so
// they also exist in packages that do not compile.
type graphBuilder struct {
	a     *Analyzer
	edges map[analyzer.Edge]struct{}
	// typeUses are kept apart: control does not flow through declarations.
	typeUses map[analyzer.Edge]struct{}
	// resolved marks call sites (path:offset) where VTA found a non-test callee in the repository.
	resolved map[siteKey]bool
	problems []analyzer.Problem
	impls    map[*types.Func][]*codeindex.Decl // implementations of interface methods, per load
	conds    map[string][]condition            // by file
	flows    []analyzer.Flow
}

type siteKey struct {
	path string
	off  int
}

func newGraphBuilder(a *Analyzer) *graphBuilder {
	return &graphBuilder{a: a, edges: map[analyzer.Edge]struct{}{}, typeUses: map[analyzer.Edge]struct{}{}, resolved: map[siteKey]bool{}, conds: map[string][]condition{}}
}

func (g *graphBuilder) add(pkgs []*packages.Package) {
	g.impls = map[*types.Func][]*codeindex.Decl{}
	for _, p := range pkgs {
		for _, f := range p.Syntax {
			if path, _ := g.a.position(p.Fset, f.Package); path != "" && g.conds[path] == nil {
				g.conds[path] = conditions(p.Fset, f)
			}
		}
	}
	if err := g.addVTA(pkgs); err != nil {
		g.problems = append(g.problems, analyzer.Problem{Package: "call graph", Message: err.Error()})
	}
	named := g.namedTypes(pkgs)
	for _, p := range pkgs {
		for _, f := range p.Syntax {
			g.addSyntax(p, f, named)
		}
	}
}

// link records an edge if it starts at code: types and constants do not call anything.
func (g *graphBuilder) link(from, to *codeindex.Decl, kind analyzer.EdgeKind, path string, pos token.Position) {
	if from == nil || to == nil {
		return
	}
	switch from.Sym.Kind {
	case analyzer.KindType:
		if to.Sym.Kind == analyzer.KindType && from != to {
			g.typeUses[analyzer.Edge{From: from.Sym.ID, To: to.Sym.ID, Kind: kind,
				Site: analyzer.Location{Path: path, Line: pos.Line, Col: pos.Column}}] = struct{}{}
		}
		return
	case analyzer.KindConst:
		return
	}
	if from == to && kind != analyzer.EdgeCall && kind != analyzer.EdgeDynamic {
		return
	}
	for _, r := range g.a.regs[path] {
		if r.target == to.Sym.ID && r.from <= pos.Offset && pos.Offset < r.to {
			kind = analyzer.EdgeRef // e.g. the constructor in mux.Handle("/x", h.Create())
		}
	}
	g.edges[analyzer.Edge{From: from.Sym.ID, To: to.Sym.ID, Kind: kind,
		Site: analyzer.Location{Path: path, Line: pos.Line, Col: pos.Column}, When: when(g.conds[path], from, pos.Offset)}] = struct{}{}
}

// addVTA resolves dynamic calls. The SSA builder may panic on unusual code; that
// must cost only precision, so it runs serially where the panic can be caught.
func (g *graphBuilder) addVTA(pkgs []*packages.Package) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("interface calls are approximate: %v", r)
		}
	}()
	prog, _ := ssautil.Packages(pkgs, ssa.InstantiateGenerics|ssa.BuildSerially) // skips ill-typed packages
	prog.Build()
	all := ssautil.AllFunctions(prog)
	cg := vta.CallGraph(all, nil) // nil: start from CHA, computed on demand
	defer func() {
		if err == nil {
			err = g.trace(pkgs, prog, all, cg)
		}
	}()
	for _, n := range cg.Nodes {
		for _, e := range n.Out {
			if e.Site == nil || e.Site.Common().StaticCallee() != nil {
				continue // static calls are found in syntax
			}
			path, pos := g.a.position(prog.Fset, e.Site.Common().Pos())
			if path == "" {
				continue
			}
			from := g.a.Decls.Enclosing(path, pos.Offset)
			for _, to := range g.targets(prog.Fset, e.Callee, map[*callgraph.Node]bool{}) {
				g.link(from, to, analyzer.EdgeDynamic, path, pos)
				if !to.Sym.Test {
					g.resolved[siteKey{path, pos.Offset}] = true
				}
			}
		}
	}
	return nil
}

// targets maps a callee to declarations, looking through wrappers the compiler
// generates for bound and promoted methods.
func (g *graphBuilder) targets(fset *token.FileSet, n *callgraph.Node, seen map[*callgraph.Node]bool) []*codeindex.Decl {
	if n == nil || n.Func == nil || seen[n] {
		return nil
	}
	seen[n] = true
	f := n.Func
	if f.Syntax() != nil {
		d := g.a.declAt(fset, f.Pos())
		if d == nil || (f.Parent() != nil && d.Sym.Kind != analyzer.KindHandler) {
			// The body of a function literal already counts as its enclosing declaration.
			return nil
		}
		return []*codeindex.Decl{d}
	}
	var out []*codeindex.Decl
	for _, e := range n.Out {
		out = append(out, g.targets(fset, e.Callee, seen)...)
	}
	if len(out) == 0 && f.Object() != nil {
		if d := g.a.declNamed(f.Object()); d != nil { // compiled from another module of the repository
			out = append(out, d)
		}
	}
	return out
}

// namedTypes lists the package-level non-interface types of the repository.
func (g *graphBuilder) namedTypes(pkgs []*packages.Package) []*types.Named {
	var out []*types.Named
	for _, p := range pkgs {
		if p.Types == nil {
			continue
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			if n, ok := tn.Type().(*types.Named); ok && n.TypeParams().Len() == 0 && !types.IsInterface(n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func (g *graphBuilder) addSyntax(p *packages.Package, file *ast.File, named []*types.Named) {
	info, fset := p.TypesInfo, p.Fset
	if info == nil {
		return
	}
	path, _ := g.a.position(fset, file.Package)
	if path == "" || g.a.Decls.Files[path] == nil {
		return
	}
	calls := map[*ast.Ident]*ast.CallExpr{} // identifier that names the called function
	skip := map[ast.Node]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || skip[n] {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Recv != nil {
				skip[n.Recv] = true // a method does not "use" its own receiver type
			}
		case *ast.CallExpr:
			if id := calledIdent(n.Fun); id != nil {
				calls[id] = n
			}
		case *ast.Ident:
			g.addUse(fset, path, info.Uses[n], n, calls[n], named)
		}
		return true
	})
}

func (g *graphBuilder) addUse(fset *token.FileSet, path string, obj types.Object, id *ast.Ident, call *ast.CallExpr, named []*types.Named) {
	if obj == nil || obj.Pkg() == nil {
		return
	}
	pos := fset.PositionFor(id.Pos(), false)
	from := g.a.Decls.Enclosing(path, pos.Offset)
	if from == nil {
		return
	}
	switch obj := obj.(type) {
	case *types.Func:
		obj = obj.Origin()
		to := g.a.declOf(fset, obj)
		if to == nil {
			return
		}
		if recv := obj.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
			g.link(from, to, analyzer.EdgeUse, path, pos) // to is the interface type
			if call != nil {
				g.addImplementations(fset, path, from, obj, recv.Type(), call, named)
			}
			return
		}
		if call == nil {
			g.link(from, to, analyzer.EdgeRef, path, pos)
			return
		}
		g.link(from, to, analyzer.EdgeCall, path, fset.PositionFor(call.Lparen, false))
	case *types.Var, *types.Const, *types.TypeName:
		if obj.Parent() == obj.Pkg().Scope() {
			g.link(from, g.a.declOf(fset, obj), analyzer.EdgeUse, path, pos)
		}
	}
}

// addImplementations offers every implementation in the repository when VTA could
// not tell which one is injected, e.g. because the wiring package does not compile.
func (g *graphBuilder) addImplementations(fset *token.FileSet, path string, from *codeindex.Decl, m *types.Func, iface types.Type, call *ast.CallExpr, named []*types.Named) {
	pos := fset.PositionFor(call.Lparen, false)
	if g.resolved[siteKey{path, pos.Offset}] {
		return
	}
	impls, ok := g.impls[m]
	if !ok {
		impls = g.implementations(fset, m, iface, named)
		g.impls[m] = impls
	}
	for _, d := range impls {
		if !d.Sym.Test || from.Sym.Test {
			g.link(from, d, analyzer.EdgeDynamic, path, pos)
		}
	}
}

func (g *graphBuilder) implementations(fset *token.FileSet, m *types.Func, iface types.Type, named []*types.Named) []*codeindex.Decl {
	it, ok := iface.Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var out []*codeindex.Decl
	for _, n := range named {
		ptr := types.NewPointer(n)
		if !types.Implements(ptr, it) {
			continue
		}
		impl, _, _ := types.LookupFieldOrMethod(ptr, false, m.Pkg(), m.Name())
		if f, ok := impl.(*types.Func); ok {
			if d := g.a.declAt(fset, f.Origin().Pos()); d != nil {
				out = append(out, d)
			}
		}
	}
	return out
}

// calledIdent is the identifier naming the callee of a call, if there is one.
func calledIdent(fun ast.Expr) *ast.Ident {
	for {
		switch x := fun.(type) {
		case *ast.ParenExpr:
			fun = x.X
		case *ast.IndexExpr:
			fun = x.X
		case *ast.IndexListExpr:
			fun = x.X
		case *ast.SelectorExpr:
			return x.Sel
		case *ast.Ident:
			return x
		default:
			return nil
		}
	}
}

func (g *graphBuilder) finish() (edges, typeUses []analyzer.Edge) {
	return slices.Collect(maps.Keys(g.edges)), slices.Collect(maps.Keys(g.typeUses))
}
