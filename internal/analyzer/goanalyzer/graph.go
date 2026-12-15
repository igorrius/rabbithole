package goanalyzer

import (
	"cmp"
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
	impls    map[*types.Func][]*decl // implementations of interface methods, per load
	conds    map[string][]condition  // by file
}

type siteKey struct {
	path string
	off  int
}

func newGraphBuilder(a *Analyzer) *graphBuilder {
	return &graphBuilder{a: a, edges: map[analyzer.Edge]struct{}{}, typeUses: map[analyzer.Edge]struct{}{}, resolved: map[siteKey]bool{}, conds: map[string][]condition{}}
}

func (g *graphBuilder) add(pkgs []*packages.Package) {
	g.impls = map[*types.Func][]*decl{}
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
func (g *graphBuilder) link(from, to *decl, kind analyzer.EdgeKind, path string, pos token.Position) {
	if from == nil || to == nil {
		return
	}
	switch from.sym.Kind {
	case analyzer.KindType:
		if to.sym.Kind == analyzer.KindType && from != to {
			g.typeUses[analyzer.Edge{From: from.sym.ID, To: to.sym.ID, Kind: kind,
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
		if r.target == to.sym.ID && r.from <= pos.Offset && pos.Offset < r.to {
			kind = analyzer.EdgeRef // e.g. the constructor in mux.Handle("/x", h.Create())
		}
	}
	g.edges[analyzer.Edge{From: from.sym.ID, To: to.sym.ID, Kind: kind,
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
	cg := vta.CallGraph(ssautil.AllFunctions(prog), nil) // nil: start from CHA, computed on demand
	for _, n := range cg.Nodes {
		for _, e := range n.Out {
			if e.Site == nil || e.Site.Common().StaticCallee() != nil {
				continue // static calls are found in syntax
			}
			path, pos := g.a.position(prog.Fset, e.Site.Common().Pos())
			if path == "" {
				continue
			}
			from := g.a.ix.enclosing(path, pos.Offset)
			for _, to := range g.targets(prog.Fset, e.Callee, map[*callgraph.Node]bool{}) {
				g.link(from, to, analyzer.EdgeDynamic, path, pos)
				if !to.sym.Test {
					g.resolved[siteKey{path, pos.Offset}] = true
				}
			}
		}
	}
	return nil
}

// targets maps a callee to declarations, looking through wrappers the compiler
// generates for bound and promoted methods.
func (g *graphBuilder) targets(fset *token.FileSet, n *callgraph.Node, seen map[*callgraph.Node]bool) []*decl {
	if n == nil || n.Func == nil || seen[n] {
		return nil
	}
	seen[n] = true
	f := n.Func
	if f.Syntax() != nil {
		d := g.a.declAt(fset, f.Pos())
		if d == nil || (f.Parent() != nil && d.sym.Kind != analyzer.KindHandler) {
			// The body of a function literal already counts as its enclosing declaration.
			return nil
		}
		return []*decl{d}
	}
	var out []*decl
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
	if path == "" || g.a.ix.files[path] == nil {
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
	from := g.a.ix.enclosing(path, pos.Offset)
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
func (g *graphBuilder) addImplementations(fset *token.FileSet, path string, from *decl, m *types.Func, iface types.Type, call *ast.CallExpr, named []*types.Named) {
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
		if !d.sym.Test || from.sym.Test {
			g.link(from, d, analyzer.EdgeDynamic, path, pos)
		}
	}
}

func (g *graphBuilder) implementations(fset *token.FileSet, m *types.Func, iface types.Type, named []*types.Named) []*decl {
	it, ok := iface.Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var out []*decl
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

func (g *graphBuilder) finish() (callees, callers, typeUses map[analyzer.SymbolID][]analyzer.Edge) {
	callees, callers = byEnds(slices.Collect(maps.Keys(g.edges)))
	typeUses, _ = byEnds(slices.Collect(maps.Keys(g.typeUses)))
	return callees, callers, typeUses
}

// byEnds groups edges by where they start and by where they lead, both in source order.
func byEnds(edges []analyzer.Edge) (from, to map[analyzer.SymbolID][]analyzer.Edge) {
	slices.SortFunc(edges, func(a, b analyzer.Edge) int {
		return cmp.Or(cmp.Compare(a.Site.Path, b.Site.Path), cmp.Compare(a.Site.Line, b.Site.Line), cmp.Compare(a.Site.Col, b.Site.Col),
			cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.From, b.From))
	})
	from, to = map[analyzer.SymbolID][]analyzer.Edge{}, map[analyzer.SymbolID][]analyzer.Edge{}
	for _, e := range edges {
		from[e.From] = append(from[e.From], e)
		to[e.To] = append(to[e.To], e)
	}
	return from, to
}
