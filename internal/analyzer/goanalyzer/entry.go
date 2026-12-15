package goanalyzer

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// routePattern describes a call that registers an HTTP handler. Supporting
// another router means adding rows to routePatterns.
type routePattern struct {
	method     string // fixed HTTP method, "" if it comes from methodArg or the path
	methodArg  int    // -1 if none
	pathArg    int
	handlerArg int
}

// funcKey names a function: receiver is "" for package functions.
type funcKey struct{ pkg, recv, name string }

// cobraPkg and cobraRuns describe command literals: cobra.Command{Use: …, RunE: …}.
const cobraPkg = "github.com/spf13/cobra"

var cobraRuns = map[string]bool{"Run": true, "RunE": true}

var routePatterns, prefixPatterns = func() (map[funcKey]routePattern, map[funcKey]bool) {
	routes := map[funcKey]routePattern{}
	for _, recv := range []string{"", "ServeMux"} {
		for _, name := range []string{"Handle", "HandleFunc"} {
			routes[funcKey{"net/http", recv, name}] = routePattern{methodArg: -1, pathArg: 0, handlerArg: 1}
		}
	}
	prefixes := map[funcKey]bool{}
	for _, pkg := range []string{"github.com/go-chi/chi", "github.com/go-chi/chi/v5"} {
		for _, recv := range []string{"Router", "Mux"} {
			for _, verb := range []string{"Get", "Post", "Put", "Patch", "Delete", "Head", "Options"} {
				routes[funcKey{pkg, recv, verb}] = routePattern{method: strings.ToUpper(verb), methodArg: -1, pathArg: 0, handlerArg: 1}
			}
			for _, name := range []string{"Handle", "HandleFunc"} {
				routes[funcKey{pkg, recv, name}] = routePattern{methodArg: -1, pathArg: 0, handlerArg: 1}
			}
			for _, name := range []string{"Method", "MethodFunc"} {
				routes[funcKey{pkg, recv, name}] = routePattern{methodArg: 0, pathArg: 1, handlerArg: 2}
			}
			prefixes[funcKey{pkg, recv, "Route"}] = true // Route(pattern, func(r Router))
		}
	}
	return routes, prefixes
}()

// registration is the byte span of a handler expression: what it mentions is
// registered there, not called.
type registration struct {
	from, to int
	target   analyzer.SymbolID
}

// entryDetector finds registered entry points. It must run before the graph is
// built, because function literals it registers become symbols of their own.
type entryDetector struct {
	a    *Analyzer
	out  []analyzer.Entry
	seen map[analyzer.Entry]bool
}

func (a *Analyzer) detectEntries(loads [][]*packages.Package) []analyzer.Entry {
	a.regs = map[string][]registration{}
	d := &entryDetector{a: a, seen: map[analyzer.Entry]bool{}}
	for _, pkgs := range loads {
		for _, p := range pkgs {
			for _, f := range p.Syntax {
				file, _ := a.position(p.Fset, f.Package)
				if file == "" || strings.HasSuffix(file, "_test.go") || a.ix.files[file] == nil || p.TypesInfo == nil {
					continue
				}
				(&fileDetector{entryDetector: d, info: p.TypesInfo, fset: p.Fset, file: file}).walk(f, "")
			}
		}
	}
	return d.out
}

type fileDetector struct {
	*entryDetector
	info *types.Info
	fset *token.FileSet
	file string
}

// walk visits n; prefix is the path of the enclosing router groups.
func (d *fileDetector) walk(n ast.Node, prefix string) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			key, ok := d.callee(n)
			if !ok {
				return true
			}
			if prefixPatterns[key] && len(n.Args) == 2 {
				if lit, ok := ast.Unparen(n.Args[1]).(*ast.FuncLit); ok {
					d.walk(n.Fun, prefix)
					d.walk(lit.Body, prefix+d.value(n.Args[0]))
					return false
				}
			}
			if pt, ok := routePatterns[key]; ok && len(n.Args) > pt.handlerArg {
				label := prefix + d.value(n.Args[pt.pathArg])
				method := pt.method
				if pt.methodArg >= 0 {
					method = d.value(n.Args[pt.methodArg])
				}
				if method != "" {
					label = method + " " + label
				}
				d.register(analyzer.EntryHTTP, label, label, n, n.Args[pt.handlerArg])
			}
		case *ast.CompositeLit:
			d.cobraCommand(n)
			if d.isRouteTable(d.info.TypeOf(n)) {
				for _, e := range n.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						d.tableRoute(kv.Key, kv.Value)
					}
				}
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if ix, ok := ast.Unparen(l).(*ast.IndexExpr); ok && len(n.Rhs) == len(n.Lhs) && d.isRouteTable(d.info.TypeOf(ix.X)) {
					d.tableRoute(ix.Index, n.Rhs[i])
				}
			}
		}
		return true
	})
}

// isRouteTable recognizes map[string]handler, which is later registered in a loop.
func (d *fileDetector) isRouteTable(t types.Type) bool {
	if t == nil {
		return false
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return false
	}
	key, ok := m.Key().Underlying().(*types.Basic)
	return ok && key.Info()&types.IsString != 0 && isHandlerType(m.Elem())
}

// isHandlerType accepts http.Handler and functions whose first parameters are
// (http.ResponseWriter, *http.Request), possibly followed by others.
func isHandlerType(t types.Type) bool {
	if types.TypeString(t, nil) == "net/http.Handler" {
		return true
	}
	sig, ok := t.Underlying().(*types.Signature)
	return ok && sig.Params().Len() >= 2 &&
		types.TypeString(sig.Params().At(0).Type(), nil) == "net/http.ResponseWriter" &&
		types.TypeString(sig.Params().At(1).Type(), nil) == "*net/http.Request"
}

func (d *fileDetector) tableRoute(key, handler ast.Expr) {
	if label := d.value(key); strings.Contains(label, "/") {
		d.register(analyzer.EntryHTTP, label, label, key, handler)
	}
}

func (d *fileDetector) callee(call *ast.CallExpr) (funcKey, bool) {
	id := calledIdent(call.Fun)
	if id == nil {
		return funcKey{}, false
	}
	f, ok := d.info.Uses[id].(*types.Func)
	if !ok || f.Pkg() == nil {
		return funcKey{}, false
	}
	key := funcKey{pkg: f.Pkg().Path(), name: f.Name()}
	if recv := f.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			key.recv = n.Obj().Name()
		}
	}
	return key, true
}

func (d *fileDetector) cobraCommand(lit *ast.CompositeLit) {
	n, ok := d.info.TypeOf(lit).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != cobraPkg || n.Obj().Name() != "Command" {
		return
	}
	name := "?"
	var run ast.Expr
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if key.Name == "Use" {
			if f := strings.Fields(d.value(kv.Value)); len(f) > 0 {
				name = f[0]
			}
		} else if cobraRuns[key.Name] {
			run = kv.Value
		}
	}
	if run != nil {
		d.register(analyzer.EntryCmd, name, name, lit, run)
	}
}

// value is the constant string value of e, or its source text.
func (d *fileDetector) value(e ast.Expr) string {
	if tv, ok := d.info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value)
	}
	return strings.ReplaceAll(types.ExprString(e), " + ", "+")
}

// register adds an entry for every handler found in expr.
func (d *fileDetector) register(kind analyzer.EntryKind, label, litName string, site ast.Node, expr ast.Expr) {
	p := d.fset.PositionFor(site.Pos(), false)
	for _, target := range d.handlers(litName, expr) {
		d.a.regs[d.file] = append(d.a.regs[d.file], registration{
			from: d.fset.PositionFor(expr.Pos(), false).Offset, to: d.fset.PositionFor(expr.End(), false).Offset, target: target.sym.ID,
		})
		e := analyzer.Entry{Symbol: target.sym.ID, Kind: kind, Label: label, Site: analyzer.Location{Path: d.file, Line: p.Line, Col: p.Column}}
		if !d.seen[e] { // test variants repeat the same file
			d.seen[e] = true
			d.out = append(d.out, e)
		}
	}
}

// handlers finds what runs when the handler expression is invoked: function
// values mentioned in it, else ServeHTTP of a value in it, else the innermost
// called constructor. Only declarations of the repository count.
func (d *fileDetector) handlers(name string, expr ast.Expr) []*decl {
	var values, serve, constructors []*decl
	variable := false // the handler is a variable: what it holds is unknown here
	called := map[*ast.Ident]bool{}
	add := func(list *[]*decl, x *decl) {
		if x == nil {
			return
		}
		for _, y := range *list {
			if x == y {
				return
			}
		}
		*list = append(*list, x)
	}
	// inspect reports whether n contains a call of a repository function.
	// Values in receiver position (x in x.Make()) are not handlers themselves.
	var inspect func(n ast.Node, receiver bool) bool
	inspect = func(root ast.Node, receiver bool) bool {
		found := false
		ast.Inspect(root, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok && !receiver {
				add(&serve, d.serveHTTP(e))
			}
			switch n := n.(type) {
			case *ast.FuncLit:
				add(&values, d.literal(name, n))
				return false
			case *ast.CallExpr:
				id := calledIdent(n.Fun)
				if id == nil {
					return true
				}
				called[id] = true
				f, ok := d.info.Uses[id].(*types.Func)
				if !ok {
					return true
				}
				inner := inspect(n.Fun, true)
				for _, arg := range n.Args {
					inner = inspect(arg, false) || inner
				}
				if target := d.a.declOf(d.fset, f.Origin()); target != nil {
					if !inner {
						add(&constructors, target)
					}
					found = true
				}
				found = found || inner
				return false
			case *ast.Ident:
				if v, ok := d.info.Uses[n].(*types.Var); ok && !called[n] && !receiver && isHandlerType(v.Type()) {
					variable = true
				}
				if f, ok := d.info.Uses[n].(*types.Func); ok && !called[n] {
					if target := d.a.declOf(d.fset, f.Origin()); target != nil && target.sym.Kind != analyzer.KindType {
						add(&values, target)
					}
				}
			}
			return true
		})
		return found
	}
	inspect(expr, false)
	switch {
	case len(values) > 0:
		return values
	case len(serve) > 0:
		return serve
	case variable:
		return nil
	default:
		return constructors
	}
}

// serveHTTP returns the repository's ServeHTTP method of e's type.
func (d *fileDetector) serveHTTP(e ast.Expr) *decl {
	tv, ok := d.info.Types[e]
	if !ok || !tv.IsValue() || types.IsInterface(tv.Type) {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(tv.Type, true, nil, "ServeHTTP")
	if f, ok := obj.(*types.Func); ok {
		return d.a.declOf(d.fset, f.Origin())
	}
	return nil
}

// literal registers a function literal as a handler symbol.
func (d *fileDetector) literal(name string, lit *ast.FuncLit) *decl {
	start, end := d.fset.PositionFor(lit.Pos(), false), d.fset.PositionFor(lit.End(), false)
	f := d.a.ix.files[d.file]
	for _, x := range f.decls {
		if x.sym.Kind == analyzer.KindHandler && x.start == start.Offset {
			return x
		}
	}
	parent := d.a.ix.enclosing(d.file, start.Offset)
	if parent == nil {
		return nil
	}
	id := parent.sym.ID + analyzer.SymbolID("$"+name)
	for n := 2; d.a.ix.syms[id] != nil; n++ {
		id = parent.sym.ID + analyzer.SymbolID(fmt.Sprintf("$%s#%d", name, n))
	}
	x := &decl{start: start.Offset, end: end.Offset, sym: analyzer.Symbol{
		ID: id, Name: name, Pkg: f.pkgPath, Signature: types.ExprString(lit.Type), Kind: analyzer.KindHandler,
		Loc: analyzer.Location{Path: d.file, Line: start.Line, Col: start.Column, StartLine: start.Line, EndLine: end.Line},
	}}
	f.decls = append(f.decls, x)
	d.a.ix.syms[id] = x
	return x
}

// declaredEntries finds entry points that need no registration: main functions,
// tests and, when there is a graph to tell, exported functions nobody calls.
func (a *Analyzer) declaredEntries(registered []analyzer.Entry, haveGraph bool) []analyzer.Entry {
	taken := map[analyzer.SymbolID]bool{}
	for _, e := range registered {
		taken[e.Symbol] = true
	}
	var out []analyzer.Entry
	for id, d := range a.ix.syms {
		if taken[id] {
			continue
		}
		s := d.sym
		add := func(kind analyzer.EntryKind, label string) {
			out = append(out, analyzer.Entry{Symbol: id, Kind: kind, Label: label, Site: analyzer.Location{Path: s.Loc.Path, Line: s.Loc.Line, Col: s.Loc.Col}})
		}
		switch {
		case s.Kind != analyzer.KindFunc && s.Kind != analyzer.KindMethod:
		case s.Test:
			if s.Kind == analyzer.KindFunc && isTestName(s.Name) {
				add(analyzer.EntryTest, s.Name)
			}
		case a.ix.files[s.Loc.Path].pkgName == "main":
			if s.Kind == analyzer.KindFunc && s.Name == "main" {
				dir := path.Dir(s.Loc.Path)
				if dir == "." {
					dir = path.Base(s.Pkg)
				}
				add(analyzer.EntryMain, "main "+dir)
			}
		case haveGraph && isExported(s) && !strings.Contains("/"+s.Pkg+"/", "/internal/") && !a.calledOutsideTests(id):
			add(analyzer.EntryExported, path.Base(s.Pkg)+"."+s.Name)
		}
	}
	return out
}

func (a *Analyzer) calledOutsideTests(id analyzer.SymbolID) bool {
	for _, e := range a.callers[id] {
		if from, ok := a.Symbol(e.From); ok && !from.Test && e.From != id {
			return true
		}
	}
	return false
}

func isExported(s analyzer.Symbol) bool {
	for _, part := range strings.Split(s.Name, ".") {
		if !token.IsExported(part) {
			return false
		}
	}
	return true
}

// isTestName follows go test: the prefix must not be followed by a lower-case letter.
func isTestName(name string) bool {
	for _, p := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
		if rest, ok := strings.CutPrefix(name, p); ok {
			r, _ := utf8.DecodeRuneInString(rest)
			return rest == "" || !unicode.IsLower(r)
		}
	}
	return false
}

// EntryPoints returns entry points ordered by place.
func (a *Analyzer) EntryPoints() []analyzer.Entry { return a.entries }

func sortEntries(es []analyzer.Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i].Site, es[j].Site
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
}
