package goanalyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/entries"
)

// registration is the byte span of a handler expression: what it mentions is
// registered there, not called.
type registration struct {
	from, to int
	target   analyzer.SymbolID
}

// registrar turns what modules have found into entry points.
type registrar struct {
	*Analyzer
	c    *collector
	out  []analyzer.Entry
	seen map[analyzer.Entry]bool
	// unseen are registrations whose handler could not be found.
	unseen []analyzer.Entry
}

// detectEntries finds registered entry points. It must run before the graph is
// built, because function literals it registers become symbols of their own.
func (a *Analyzer) detectEntries(loads [][]*packages.Package) (found, unseen []analyzer.Entry, failed map[analyzer.EntryKind]string) {
	a.regs = map[string][]registration{}
	c := a.collect(loads, a.Modules)
	type foundBy struct {
		entries.Found
		module int
	}
	var all []foundBy
	for i, m := range a.Modules {
		if len(c.facts[i]) == 0 {
			continue
		}
		list, err := m.Detect(entries.Facts{Version: entries.Version, Facts: c.facts[i]})
		if err != nil {
			if failed == nil {
				failed = map[analyzer.EntryKind]string{}
			}
			failed[analyzer.EntryKind(m.Info().ID)] = err.Error()
			continue
		}
		for _, f := range list {
			all = append(all, foundBy{f, i})
		}
	}
	// In the order of the code, whichever module it was: numbers of literals depend on it.
	sort.SliceStable(all, func(i, j int) bool { return c.order[all[i].Fact] < c.order[all[j].Fact] })
	r := &registrar{Analyzer: a, c: c, seen: map[analyzer.Entry]bool{}}
	for _, f := range all {
		r.register(f.Found, a.Modules[f.module].Info(), c.wants[f.module].Handler)
	}
	// A module of the user for a wrapper knows its topics and names better than the
	// one for the library behind it: a handler both have found is there once.
	own := map[analyzer.EntryKind]bool{}
	for _, m := range a.Modules {
		if _, ok := m.(interface{ Hash() string }); ok {
			own[analyzer.EntryKind(m.Info().ID)] = true
		}
	}
	type handled struct {
		tag string
		id  analyzer.SymbolID
	}
	byOwn := map[handled]bool{}
	for _, e := range r.out {
		if own[e.Kind] {
			byOwn[handled{e.Tag, e.Symbol}] = true
		}
	}
	r.out = slices.DeleteFunc(r.out, func(e analyzer.Entry) bool { return !own[e.Kind] && byOwn[handled{e.Tag, e.Symbol}] })
	// It also finds handlers that the other cannot see: then nothing is left to tell.
	for _, m := range a.Modules {
		info := m.Info()
		if own[analyzer.EntryKind(info.ID)] && slices.ContainsFunc(r.out, func(e analyzer.Entry) bool { return e.Kind == analyzer.EntryKind(info.ID) }) {
			r.unseen = slices.DeleteFunc(r.unseen, func(e analyzer.Entry) bool { return e.Tag == info.Tag })
		}
	}
	return r.out, r.unseen, failed
}

// register adds an entry for everything that a found entry point runs. Modules
// may be wrong about IDs, so they are not trusted.
func (r *registrar) register(f entries.Found, info entries.Info, h *entries.Handler) {
	at, ok := r.c.code[f.Fact]
	if !ok {
		return
	}
	p := at.fset.PositionFor(at.node.Pos(), false)
	e := analyzer.Entry{Kind: analyzer.EntryKind(info.ID), Tag: info.Tag, Label: f.Label, Site: analyzer.Location{Path: at.file, Line: p.Line, Col: p.Column}}
	if f.Run.Around {
		if at.in != nil {
			r.add(e, at.in)
		}
		return
	}
	value, ok := r.c.code[f.Run.Value]
	expr, isExpr := value.node.(ast.Expr)
	if !ok || !isExpr {
		return
	}
	d := &handlerFinder{Analyzer: r.Analyzer, source: value.source, handler: h}
	var targets []*codeindex.Decl
	if f.Run.Method != "" {
		var known bool
		targets, known = d.methods(expr, f.Run.Method)
		// Once per place, not for every method of a service.
		if !known && !slices.ContainsFunc(r.unseen, func(u analyzer.Entry) bool { return u.Kind == e.Kind && u.Site == e.Site }) {
			r.unseen = append(r.unseen, e)
		}
	} else {
		targets = d.handlers(f.Label, expr)
	}
	for _, target := range targets {
		r.regs[value.file] = append(r.regs[value.file], registration{
			from: value.fset.PositionFor(expr.Pos(), false).Offset, to: value.fset.PositionFor(expr.End(), false).Offset, target: target.Sym.ID,
		})
		r.add(e, target)
	}
}

func (r *registrar) add(e analyzer.Entry, target *codeindex.Decl) {
	e.Symbol = target.Sym.ID
	if !r.seen[e] {
		r.seen[e] = true
		r.out = append(r.out, e)
	}
}

// handlerFinder finds out which declarations a handler expression stands for.
type handlerFinder struct {
	*Analyzer
	*source
	handler *entries.Handler // what a handler looks like, or nil
}

// handlers finds what runs when the handler expression is invoked: function
// values mentioned in it, else the handler method of a value in it, else the innermost
// called constructor. Only declarations of the repository count.
func (d *handlerFinder) handlers(name string, expr ast.Expr) []*codeindex.Decl {
	var values, serve, constructors []*codeindex.Decl
	variable := false // the handler is a variable: what it holds is unknown here
	called := map[*ast.Ident]bool{}
	add := func(list *[]*codeindex.Decl, x *codeindex.Decl) {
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
				add(&serve, d.method(e))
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
				if target := d.declOf(d.fset, f.Origin()); target != nil {
					if !inner {
						add(&constructors, target)
					}
					found = true
				}
				found = found || inner
				return false
			case *ast.Ident:
				if v, ok := d.info.Uses[n].(*types.Var); ok && !called[n] && !receiver && d.handler != nil && isHandler(v.Type(), *d.handler) {
					variable = true
				}
				if f, ok := d.info.Uses[n].(*types.Func); ok && !called[n] {
					if target := d.declOf(d.fset, f.Origin()); target != nil && target.Sym.Kind != analyzer.KindType {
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

// method returns the repository's handler method of e's type.
func (d *handlerFinder) method(e ast.Expr) *codeindex.Decl {
	if d.handler == nil {
		return nil
	}
	tv, ok := d.info.Types[e]
	if !ok || !tv.IsValue() || types.IsInterface(tv.Type) {
		return nil
	}
	return d.methodOf(tv.Type, d.handler.Method)
}

// methodOf returns the repository's declaration of a method of t, or nil.
func (d *handlerFinder) methodOf(t types.Type, name string) *codeindex.Decl {
	obj, _, _ := types.LookupFieldOrMethod(t, true, nil, name)
	if f, ok := obj.(*types.Func); ok {
		return d.declOf(d.fset, f.Origin())
	}
	return nil
}

// methods finds a method of the value of e. If only an interface is known, as
// with dependency injection, it is the method of what implements it in the
// repository, if that is one type. known is false if it is not certain what runs;
// one of another module is known, but of no interest.
func (d *handlerFinder) methods(e ast.Expr, name string) (found []*codeindex.Decl, known bool) {
	t := d.info.TypeOf(e)
	if t == nil {
		return nil, true // does not compile
	}
	iface, ok := t.Underlying().(*types.Interface)
	if !ok {
		if m := d.methodOf(t, name); m != nil {
			return []*codeindex.Decl{m}, true
		}
		return nil, true
	}
	var out, stubs []*codeindex.Decl
	for _, p := range d.load {
		if p.Types == nil {
			continue
		}
		for _, n := range p.Types.Scope().Names() {
			tn, ok := p.Types.Scope().Lookup(n).(*types.TypeName)
			if !ok || tn.IsAlias() || types.IsInterface(tn.Type()) {
				continue
			}
			if named, ok := tn.Type().(*types.Named); !ok || named.TypeParams().Len() > 0 || !types.Implements(types.NewPointer(named), iface) {
				continue
			}
			m := d.methodOf(tn.Type(), name)
			switch {
			case m == nil || m.Sym.Test || slices.Contains(out, m) || slices.Contains(stubs, m):
			case strings.HasPrefix(n, "Unimplemented") || strings.Contains(strings.ToLower(n), "mock"):
				stubs = append(stubs, m)
			default:
				out = append(out, m)
			}
		}
	}
	if len(out) == 0 {
		out = stubs
	}
	if len(out) > 1 {
		return nil, false // a guess, as in a wrapper of a library
	}
	return out, len(out) == 1
}

// literal registers a function literal as a handler symbol.
func (d *handlerFinder) literal(name string, lit *ast.FuncLit) *codeindex.Decl {
	start, end := d.fset.PositionFor(lit.Pos(), false), d.fset.PositionFor(lit.End(), false)
	f := d.Decls.Files[d.file]
	for _, x := range f.Decls {
		if x.Sym.Kind == analyzer.KindHandler && x.Start == start.Offset {
			return x
		}
	}
	parent := d.Decls.Enclosing(d.file, start.Offset)
	if parent == nil {
		return nil
	}
	id := parent.Sym.ID + analyzer.SymbolID(codeindex.HandlerMark+name)
	for n := 2; d.Decls.Syms[id] != nil; n++ {
		id = parent.Sym.ID + analyzer.SymbolID(fmt.Sprintf("%s%s#%d", codeindex.HandlerMark, name, n))
	}
	x := &codeindex.Decl{Start: start.Offset, End: end.Offset, Sym: analyzer.Symbol{
		ID: id, Name: name, Pkg: f.Pkg, Signature: types.ExprString(lit.Type), Kind: analyzer.KindHandler,
		Loc: analyzer.Location{Path: d.file, Line: start.Line, Col: start.Column, StartLine: start.Line, EndLine: end.Line},
	}}
	f.Decls = append(f.Decls, x)
	d.Decls.Syms[id] = x
	return x
}

// coreTags name the entry points that no module finds.
var coreTags = map[analyzer.EntryKind]string{analyzer.EntryMain: "main", analyzer.EntryExported: "api", analyzer.EntryTest: "test"}

// declaredEntries finds entry points that need no registration: main functions,
// tests and, when there is a graph to tell, exported functions nobody calls.
func (a *Analyzer) declaredEntries(registered []analyzer.Entry, haveGraph bool) []analyzer.Entry {
	taken := map[analyzer.SymbolID]bool{}
	for _, e := range registered {
		taken[e.Symbol] = true
	}
	var out []analyzer.Entry
	for id, d := range a.Decls.Syms {
		if taken[id] {
			continue
		}
		s := d.Sym
		add := func(kind analyzer.EntryKind, label string) {
			out = append(out, analyzer.Entry{Symbol: id, Kind: kind, Tag: coreTags[kind], Label: label, Site: analyzer.Location{Path: s.Loc.Path, Line: s.Loc.Line, Col: s.Loc.Col}})
		}
		switch {
		case s.Kind != analyzer.KindFunc && s.Kind != analyzer.KindMethod:
		case s.Test:
			if s.Kind == analyzer.KindFunc && isTestName(s.Name) {
				add(analyzer.EntryTest, s.Name)
			}
		case a.notes[s.Loc.Path].pkgName == "main":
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
	for _, e := range a.In[id] {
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
