package goanalyzer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer/trail"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// Traces: values are always followed in Go.
func (a *Analyzer) Traces() bool { return true }

// trace follows what the registered entry points get into SQL. When it fails, only
// that is missing.
func (g *graphBuilder) trace(pkgs []*packages.Package, prog *ssa.Program, all map[*ssa.Function]bool, cg *callgraph.Graph) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the way of what users send could not be followed: %v", r)
		}
	}()
	handles := map[*codeindex.Decl]analyzer.Entry{}
	for _, e := range g.a.Entries {
		if d := g.a.Decls.Syms[e.Symbol]; d != nil {
			handles[d] = e
		}
	}
	if len(handles) == 0 {
		return nil
	}
	test := func(f *ssa.Function) bool {
		return strings.HasSuffix(prog.Fset.PositionFor(f.Pos(), false).Filename, "_test.go")
	}
	callees := func(i ssa.CallInstruction) []*ssa.Function {
		n := cg.Nodes[i.Parent()]
		if n == nil {
			return nil
		}
		var out []*ssa.Function
		for _, e := range n.Out {
			if e.Site == i && !test(e.Callee.Func) {
				out = append(out, e.Callee.Func)
			}
		}
		slices.SortFunc(out, func(a, b *ssa.Function) int {
			return cmp.Or(cmp.Compare(a.Pos(), b.Pos()), cmp.Compare(a.String(), b.String()))
		})
		return out
	}
	type handler struct {
		fn    *ssa.Function
		entry analyzer.Entry
	}
	var handlers []handler
	for f := range all {
		if f.Syntax() == nil || len(f.Blocks) == 0 || test(f) {
			continue
		}
		if e, ok := handles[g.a.declAt(prog.Fset, f.Pos())]; ok {
			handlers = append(handlers, handler{f, e})
		}
	}
	slices.SortFunc(handlers, func(a, b handler) int {
		return cmp.Or(cmp.Compare(a.fn.Pos(), b.fn.Pos()), cmp.Compare(a.fn.String(), b.fn.String()))
	})
	code := newCodeReader(pkgs)
	follow := trail.New(prog, callees)
	// A package is there twice, with its tests and without.
	type key struct {
		entry analyzer.SymbolID
		value string
		text  bool
		end   analyzer.Spot
	}
	seen := map[key]bool{}
	for _, f := range g.flows {
		seen[key{f.Entry, f.Value, f.Text, f.Steps[len(f.Steps)-1]}] = true
	}
	for _, h := range handlers {
		for _, s := range trail.SourcesOf(h.fn, h.entry.Tag == "grpc") {
			for _, x := range follow(s) {
				f := analyzer.Flow{Entry: h.entry.Symbol, Value: x.Name, Kind: x.Kind, Text: x.Text, SQL: x.What, Ruled: x.Tagged, InPath: x.InPath, Steps: g.spots(prog.Fset, x.Steps), Checks: []analyzer.Check{}}
				if len(f.Steps) == 0 {
					continue
				}
				k := key{f.Entry, f.Value, f.Text, f.Steps[len(f.Steps)-1]}
				if seen[k] {
					continue
				}
				seen[k] = true
				for _, c := range x.Checks {
					at := g.spots(prog.Fset, []token.Pos{c.Pos})
					text := code.at(c.Pos)
					if len(at) == 0 || text == "" {
						continue
					}
					if y := (analyzer.Check{Spot: at[0], Text: text, Weak: c.Weak}); !slices.Contains(f.Checks, y) {
						f.Checks = append(f.Checks, y)
					}
				}
				g.flows = append(g.flows, f)
			}
		}
	}
	return nil
}

// spots are places in the repository; code the compiler has made up has none.
func (g *graphBuilder) spots(fset *token.FileSet, at []token.Pos) []analyzer.Spot {
	var out []analyzer.Spot
	for _, p := range at {
		if p <= 1 {
			continue
		}
		path, pos := g.a.position(fset, p)
		if path == "" {
			continue
		}
		d := g.a.Decls.Enclosing(path, pos.Offset)
		if d == nil {
			continue
		}
		if s := (analyzer.Spot{Symbol: d.Sym.ID, Path: path, Line: pos.Line}); len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

// codeReader shows conditions and calls as they are written. The compiler keeps only
// the place of an operator or a bracket.
type codeReader struct {
	files []*ast.File
	known map[*ast.File]map[token.Pos]ast.Expr
}

func newCodeReader(pkgs []*packages.Package) *codeReader {
	r := &codeReader{known: map[*ast.File]map[token.Pos]ast.Expr{}}
	for _, p := range pkgs {
		r.files = append(r.files, p.Syntax...)
	}
	slices.SortFunc(r.files, func(a, b *ast.File) int { return cmp.Compare(a.FileStart, b.FileStart) })
	return r
}

func (r *codeReader) at(pos token.Pos) string {
	i, ok := slices.BinarySearchFunc(r.files, pos, func(f *ast.File, p token.Pos) int {
		switch {
		case f.FileEnd < p:
			return -1
		case f.FileStart > p:
			return 1
		}
		return 0
	})
	if !ok {
		return ""
	}
	f := r.files[i]
	exprs := r.known[f]
	if exprs == nil {
		exprs = map[token.Pos]ast.Expr{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				exprs[n.OpPos] = n
			case *ast.CallExpr:
				exprs[n.Lparen] = n
			case *ast.IndexExpr:
				exprs[n.Lbrack] = n
			case *ast.CaseClause:
				for _, e := range n.List {
					if exprs[e.Pos()] == nil {
						exprs[e.Pos()] = &ast.CallExpr{Fun: ast.NewIdent("case "), Args: []ast.Expr{e}}
					}
				}
			}
			return true
		})
		r.known[f] = exprs
	}
	e := exprs[pos]
	if e == nil {
		return ""
	}
	text := types.ExprString(e)
	if c, ok := e.(*ast.CallExpr); ok {
		if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "case " {
			text = "case " + types.ExprString(c.Args[0])
		}
	}
	const longest = 80
	if rs := []rune(text); len(rs) > longest {
		text = string(rs[:longest]) + "…"
	}
	return text
}
