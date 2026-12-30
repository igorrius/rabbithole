package detect

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var concurrencyDetector = Detector{codeindex.ConcurrencyKind, findRaces}

func findRaces(p *Pass) {
	if p.Test {
		return
	}
	p.functions(func(f function) {
		seen := map[ast.Node]bool{} // loops may be nested
		own(f.body, func(n ast.Node) bool {
			var loop *ast.BlockStmt
			switch n := n.(type) {
			case *ast.ForStmt:
				loop = n.Body
			case *ast.RangeStmt:
				loop = n.Body
			}
			if loop != nil {
				p.inLoop(n, loop, seen)
			}
			if g, ok := n.(*ast.GoStmt); ok {
				p.goroutine(g)
			}
			return true
		})
		p.foreignContext(f)
	})
}

func (p *Pass) inLoop(loop ast.Node, body *ast.BlockStmt, seen map[ast.Node]bool) {
	own(body, func(n ast.Node) bool {
		if seen[n] {
			return true
		}
		switch n := n.(type) {
		case *ast.DeferStmt:
			seen[n] = true
			p.report(n, "defer in a loop runs only when the function ends, so this piles up")
		case *ast.CallExpr:
			seen[n] = true
			if lit := startedLiteral(n); lit != nil {
				p.sharedWrites(loop, lit)
			}
		case *ast.GoStmt:
			if lit, ok := n.Call.Fun.(*ast.FuncLit); ok {
				seen[n] = true
				p.sharedWrites(loop, lit)
			}
		}
		return true
	})
}

// startedLiteral is the function given to the Go method of a group, or nil.
func startedLiteral(call *ast.CallExpr) *ast.FuncLit {
	if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Go" || len(call.Args) != 1 {
		return nil
	}
	lit, _ := call.Args[0].(*ast.FuncLit)
	return lit
}

// sharedWrites finds variables that goroutines started in a loop all write to.
func (p *Pass) sharedWrites(loop ast.Node, lit *ast.FuncLit) {
	if p.locks(lit) {
		return
	}
	reported := map[types.Object]bool{}
	write := func(e ast.Expr) {
		id, isMap := p.target(e)
		if id == nil {
			return
		}
		obj, ok := p.Info.Uses[id].(*types.Var)
		if !ok || reported[obj] || loop.Pos() <= obj.Pos() && obj.Pos() < loop.End() {
			return // every round has its own
		}
		reported[obj] = true
		if isMap {
			p.report(e, "Goroutines started in a loop write to the map "+id.Name+" without a lock, which can crash the program")
		} else {
			p.report(e, "Goroutines started in a loop all write to "+id.Name+" without a lock")
		}
	}
	own(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					write(l)
				}
			}
		case *ast.IncDecStmt:
			write(n.X)
		}
		return true
	})
}

// target is the variable an assignment changes. Elements of a slice are different places.
func (p *Pass) target(e ast.Expr) (id *ast.Ident, isMap bool) {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return e, false
	case *ast.SelectorExpr:
		id, _ := ast.Unparen(e.X).(*ast.Ident)
		return id, false
	case *ast.IndexExpr:
		t := p.Info.TypeOf(e.X)
		if t == nil {
			return nil, false
		}
		if _, ok := t.Underlying().(*types.Map); ok {
			id, _ := p.target(e.X)
			return id, true
		}
	}
	return nil, false
}

func (p *Pass) locks(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Lock" || sel.Sel.Name == "Do") {
				found = true
			}
		}
		return !found
	})
	return found
}

func (p *Pass) goroutine(g *ast.GoStmt) {
	var body *ast.BlockStmt
	lit, isLit := g.Call.Fun.(*ast.FuncLit)
	if isLit {
		body = lit.Body
	} else if fn := p.callee(g.Call); fn != nil {
		body = p.bodyOf(fn)
	}
	if body == nil {
		return
	}
	if p.endless(body) {
		p.report(g, "Nothing ever ends this goroutine: its loop has no way out")
	}
	if !isLit {
		return
	}
	own(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Add" && isType(p.Info.TypeOf(sel.X), "sync", "WaitGroup") {
				if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok && p.Info.Uses[id] != nil && (p.Info.Uses[id].Pos() < lit.Pos() || p.Info.Uses[id].Pos() > lit.End()) {
					p.report(call, "Add runs inside the goroutine, so Wait may return before it has started")
				}
			}
		}
		return true
	})
}

// bodyOf finds a function declared in the same package.
func (p *Pass) bodyOf(fn *types.Func) *ast.BlockStmt {
	if p.Package.bodies == nil {
		p.Package.bodies = map[types.Object]*ast.BlockStmt{}
		for _, f := range p.Package.Files {
			for _, d := range f.Decls {
				if d, ok := d.(*ast.FuncDecl); ok {
					p.Package.bodies[p.Info.Defs[d.Name]] = d.Body
				}
			}
		}
	}
	return p.Package.bodies[fn.Origin()]
}

// endless reports whether a function is caught in a loop that nothing can end: it
// neither returns nor waits for anything that could be closed.
func (p *Pass) endless(body *ast.BlockStmt) bool {
	found := false
	own(body, func(n ast.Node) bool {
		loop, ok := n.(*ast.ForStmt)
		if !ok || loop.Cond != nil || found {
			return !found
		}
		wayOut := false
		own(loop.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ReturnStmt, *ast.SelectStmt:
				wayOut = true
			case *ast.BranchStmt:
				wayOut = wayOut || n.Tok == token.BREAK || n.Tok == token.GOTO
			case *ast.UnaryExpr:
				wayOut = wayOut || n.Op == token.ARROW
			case *ast.CallExpr:
				fn := p.callee(n)
				wayOut = wayOut || p.builtin(n, "panic") || isFunc(fn, "os", "Exit") || isFunc(fn, "runtime", "Goexit") || fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "log"
			}
			return !wayOut
		})
		found = !wayOut
		return !found
	})
	return found
}

// foreignContext finds calls that get a new context although the function has one.
func (p *Pass) foreignContext(f function) {
	has := ""
	for _, field := range f.typ.Params.List {
		for _, n := range field.Names {
			switch t := p.Info.TypeOf(field.Type); {
			case n.Name == "_":
			case isType(t, "context", "Context"):
				has = n.Name
			case has == "" && isType(t, "net/http", "Request"):
				has = n.Name + ".Context()"
			}
		}
	}
	if has == "" {
		return
	}
	own(f.body, func(n ast.Node) bool {
		if _, ok := n.(*ast.DeferStmt); ok {
			return false // cleaning up has to work after the context has ended
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if fn := p.callee(call); fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "context" {
			return true
		}
		for _, a := range call.Args {
			if c, ok := a.(*ast.CallExpr); ok && isFunc(p.callee(c), "context", "Background", "TODO") && !p.explained(call) {
				p.report(c, name(call.Fun)+" gets a new context instead of "+has+", so it goes on after the caller has given up")
			}
		}
		return true
	})
}
