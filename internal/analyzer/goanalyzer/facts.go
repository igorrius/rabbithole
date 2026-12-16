package goanalyzer

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/entries"
)

// codePlace is the code behind a fact, or an expression in it.
type codePlace struct {
	*source
	node ast.Node
	in   *codeindex.Decl // the declaration around it
}

// source is a type-checked file.
type source struct {
	pkg  *types.Package
	info *types.Info
	fset *token.FileSet
	file string
	load []*packages.Package // checked together with it
}

// wants is what one module is interested in, ready for lookups.
type wants struct {
	entries.Interests
	calls    map[entries.Func]bool
	params   map[string]bool
	literals map[string]bool
}

// collector turns places in the code into facts for modules.
type collector struct {
	a     *Analyzer
	wants []wants
	facts [][]entries.Fact     // by module
	code  map[string]codePlace // by ID of a fact or value
	order map[string]int       // of the facts in the code
}

func (a *Analyzer) collect(loads [][]*packages.Package, modules []entries.Module) *collector {
	c := &collector{a: a, code: map[string]codePlace{}, order: map[string]int{}, facts: make([][]entries.Fact, len(modules))}
	for _, m := range modules {
		w := wants{Interests: m.Interests(), calls: map[entries.Func]bool{}, params: map[string]bool{}, literals: map[string]bool{}}
		for _, f := range w.Calls {
			w.calls[f] = true
		}
		for _, t := range w.CallsWith {
			w.params[t] = true
		}
		for _, t := range w.Literals {
			w.literals[t] = true
		}
		c.wants = append(c.wants, w)
	}
	done := map[string]bool{}
	for _, pkgs := range loads {
		for _, p := range pkgs {
			for _, f := range p.Syntax {
				file, _ := a.position(p.Fset, f.Package)
				if file == "" || done[file] || strings.HasSuffix(file, "_test.go") || a.Decls.Files[file] == nil || p.TypesInfo == nil {
					continue
				}
				done[file] = true // test variants repeat the same file
				c.walk(&source{pkg: p.Types, info: p.TypesInfo, fset: p.Fset, file: file, load: pkgs}, f, make([][]entries.Call, len(modules)))
			}
		}
	}
	return c
}

// walk visits n; within are the calls around it by module.
func (c *collector) walk(s *source, n ast.Node, within [][]entries.Call) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			return c.call(s, n, within)
		case *ast.CompositeLit:
			c.literal(s, n, within)
			for i, w := range c.wants {
				if w.Tables && w.Handler != nil && isTable(s.info.TypeOf(n), *w.Handler) {
					for _, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							c.table(s, i, kv.Key, kv.Value, within[i])
						}
					}
				}
			}
		case *ast.AssignStmt:
			for k, l := range n.Lhs {
				ix, ok := ast.Unparen(l).(*ast.IndexExpr)
				if !ok || len(n.Rhs) != len(n.Lhs) {
					continue
				}
				for i, w := range c.wants {
					if w.Tables && w.Handler != nil && isTable(s.info.TypeOf(ix.X), *w.Handler) {
						c.table(s, i, ix.Index, n.Rhs[k], within[i])
					}
				}
			}
		}
		return true
	})
}

// call records a call for the modules that want it. If it has function literals
// among its arguments, it walks them itself and returns false.
func (c *collector) call(s *source, n *ast.CallExpr, within [][]entries.Call) bool {
	f := callee(s.info, n)
	if f == nil {
		return true
	}
	name := funcName(f)
	var inner [][]entries.Call
	for i, w := range c.wants {
		if !w.calls[name] && !hasParam(f.Signature(), w.params) {
			continue
		}
		call := entries.Call{Func: name, Args: c.args(s, n, f.Signature())}
		fact := c.fact(s, entries.FactCall, n, within[i])
		fact.Call = &call
		if w.Constants != "" {
			fact.Constants = constants(f.Pkg(), w.Constants)
		}
		c.facts[i] = append(c.facts[i], fact)
		if inner == nil {
			inner = slices.Clone(within)
		}
		inner[i] = append(slices.Clone(within[i]), call)
	}
	if inner == nil {
		return true
	}
	c.walk(s, n.Fun, within)
	for _, arg := range n.Args {
		if lit, ok := ast.Unparen(arg).(*ast.FuncLit); ok {
			c.walk(s, lit.Body, inner)
		} else {
			c.walk(s, arg, within)
		}
	}
	return false
}

func (c *collector) literal(s *source, n *ast.CompositeLit, within [][]entries.Call) {
	t, ok := s.info.TypeOf(n).(*types.Named)
	if !ok {
		return
	}
	name := typeName(t)
	for i, w := range c.wants {
		if !w.literals[name] {
			continue
		}
		fact := c.fact(s, entries.FactLiteral, n, within[i])
		fact.Type, fact.Fields = name, map[string]entries.Value{}
		for _, e := range n.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok {
					fact.Fields[key.Name] = c.value(s, kv.Value)
				}
			}
		}
		c.facts[i] = append(c.facts[i], fact)
	}
}

func (c *collector) table(s *source, module int, key, value ast.Expr, within []entries.Call) {
	fact := c.fact(s, entries.FactTable, key, within)
	k, v := c.value(s, key), c.value(s, value)
	fact.Key, fact.Value = &k, &v
	c.facts[module] = append(c.facts[module], fact)
}

func (c *collector) fact(s *source, kind entries.FactKind, n ast.Node, within []entries.Call) entries.Fact {
	p := s.fset.PositionFor(n.Pos(), false)
	at := codePlace{source: s, node: n, in: c.a.Decls.Enclosing(s.file, p.Offset)}
	id := "f" + strconv.Itoa(len(c.code)+1)
	c.order[id] = len(c.code)
	c.code[id] = at
	f := entries.Fact{ID: id, Kind: kind, At: entries.Place{Path: s.file, Line: p.Line, Col: p.Column}, Within: within}
	if at.in != nil {
		f.In = string(at.in.Sym.ID)
	}
	return f
}

func (c *collector) args(s *source, n *ast.CallExpr, sig *types.Signature) []entries.Value {
	out := make([]entries.Value, 0, len(n.Args))
	for i, arg := range n.Args {
		v := c.value(s, arg)
		if p := paramAt(sig, i); p != nil {
			v.Param = typeName(p)
			if in, ok := p.Underlying().(*types.Interface); ok {
				for j := range in.NumMethods() {
					v.Methods = append(v.Methods, in.Method(j).Name())
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// maxItems limits the values taken from a slice literal.
const maxItems = 20

func (c *collector) value(s *source, e ast.Expr) entries.Value {
	id := "v" + strconv.Itoa(len(c.code)+1)
	c.code[id] = codePlace{source: s, node: e}
	v := entries.Value{ID: id, Text: strings.ReplaceAll(types.ExprString(e), " + ", "+")}
	if lit, ok := ast.Unparen(e).(*ast.CompositeLit); ok {
		if _, ok := s.info.TypeOf(lit).Underlying().(*types.Slice); ok && len(lit.Elts) <= maxItems {
			for _, item := range lit.Elts {
				v.Items = append(v.Items, c.value(s, item))
			}
		}
	}
	if tv, ok := s.info.Types[e]; ok {
		if tv.Value != nil && tv.Value.Kind() == constant.String {
			text := constant.StringVal(tv.Value)
			v.Const = &text
		}
		if tv.Type != nil {
			v.Type = typeName(tv.Type)
		}
	}
	return v
}

func paramAt(sig *types.Signature, i int) types.Type {
	n := sig.Params().Len()
	if sig.Variadic() && i >= n-1 {
		if s, ok := sig.Params().At(n - 1).Type().(*types.Slice); ok {
			return s.Elem()
		}
		return nil
	}
	if i >= n {
		return nil
	}
	return sig.Params().At(i).Type()
}

func hasParam(sig *types.Signature, wanted map[string]bool) bool {
	if len(wanted) == 0 {
		return false
	}
	for i := range sig.Params().Len() {
		if wanted[typeName(sig.Params().At(i).Type())] {
			return true
		}
	}
	return false
}

// constants returns the string constants of a package whose names end like this.
func constants(pkg *types.Package, suffix string) map[string]string {
	out := map[string]string{}
	for _, name := range pkg.Scope().Names() {
		if k, ok := pkg.Scope().Lookup(name).(*types.Const); ok && strings.HasSuffix(name, suffix) && k.Val().Kind() == constant.String {
			out[name] = constant.StringVal(k.Val())
		}
	}
	return out
}

func typeName(t types.Type) string { return types.TypeString(t, nil) }

// callee returns the declared function a call goes to, or nil.
func callee(info *types.Info, call *ast.CallExpr) *types.Func {
	id := calledIdent(call.Fun)
	if id == nil {
		return nil
	}
	if f, ok := info.Uses[id].(*types.Func); ok && f.Pkg() != nil {
		return f
	}
	return nil
}

func funcName(f *types.Func) entries.Func {
	name := entries.Func{Pkg: f.Pkg().Path(), Name: f.Name()}
	if recv := f.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			name.Recv = n.Obj().Name()
		}
	}
	return name
}

// isTable recognizes map[string]handler, which is later registered in a loop.
func isTable(t types.Type, h entries.Handler) bool {
	if t == nil {
		return false
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return false
	}
	key, ok := m.Key().Underlying().(*types.Basic)
	return ok && key.Info()&types.IsString != 0 && isHandler(m.Elem(), h)
}

// isHandler accepts the interface and functions whose first parameters fit.
func isHandler(t types.Type, h entries.Handler) bool {
	if typeName(t) == h.Interface {
		return true
	}
	sig, ok := t.Underlying().(*types.Signature)
	if !ok || len(h.Params) == 0 || sig.Params().Len() < len(h.Params) {
		return false
	}
	for i, p := range h.Params {
		if typeName(sig.Params().At(i).Type()) != p {
			return false
		}
	}
	return true
}
