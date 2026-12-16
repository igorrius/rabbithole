package detect

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

var errorsDetector = Detector{
	ID: "errors", Name: "Errors", run: findLostErrors,
	About: "Errors that are thrown away, replaced by nil or skipped, and a panic that is swallowed. A comment on the line or above it counts as an explanation.",
}

func findLostErrors(p *Pass) {
	if p.Test {
		return
	}
	ast.Inspect(p.File, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			p.blankErrors(n)
		case *ast.ExprStmt:
			call, ok := ast.Unparen(n.X).(*ast.CallExpr)
			if !ok {
				break
			}
			if p.builtin(call, "recover") && !p.explained(n) {
				p.report(n, "A panic is swallowed here: nobody learns about it")
			} else if p.lastIsError(call) && !p.harmless(call) && !p.explained(n) {
				p.report(n, "The error of "+name(call.Fun)+" is ignored")
			}
		case *ast.IfStmt:
			p.swallowedPanic(n)
		}
		return true
	})
	p.functions(func(f function) {
		own(f.body, func(n ast.Node) bool {
			if i, ok := n.(*ast.IfStmt); ok {
				p.swallowedError(f, i)
			}
			return true
		})
	})
}

// blankErrors finds errors assigned to _.
func (p *Pass) blankErrors(a *ast.AssignStmt) {
	for i, l := range a.Lhs {
		if id, ok := l.(*ast.Ident); !ok || id.Name != "_" {
			continue
		}
		if len(a.Rhs) == len(a.Lhs) {
			call, isCall := ast.Unparen(a.Rhs[i]).(*ast.CallExpr)
			switch {
			case isCall && p.builtin(call, "recover") && !p.explained(a):
				p.report(a, "A panic is swallowed here: nobody learns about it")
			case !isError(p.Info.TypeOf(a.Rhs[i])) || p.explained(a):
			case !isCall:
				p.report(a, "The error is thrown away")
			case !p.harmless(call):
				p.report(a, "The error of "+name(call.Fun)+" is ignored")
			}
			continue
		}
		call, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
		if !ok {
			continue
		}
		if t, ok := p.Info.TypeOf(call).(*types.Tuple); ok && i < t.Len() && isError(t.At(i).Type()) && !p.harmless(call) && !p.explained(a) {
			p.report(a, "The error of "+name(call.Fun)+" is ignored")
		}
	}
}

func (p *Pass) lastIsError(call *ast.CallExpr) bool {
	switch t := p.Info.TypeOf(call).(type) {
	case nil:
		return false
	case *types.Tuple:
		return t.Len() > 0 && isError(t.At(t.Len()-1).Type())
	default:
		return isError(t)
	}
}

// cleanup are calls at the end of something, where there is nothing left to do about an error.
var cleanup = []string{"Close", "Rollback", "Remove", "RemoveAll", "Shutdown", "Kill", "Cancel", "Wait", "Release", "Unsubscribe"}

// neverFail are types that write to memory, or tell about a failure at the end.
var neverFail = [][2]string{{"strings", "Builder"}, {"bytes", "Buffer"}, {"bufio", "Writer"}, {"encoding/csv", "Writer"}, {"mime/multipart", "Writer"}}

// harmless reports whether the error of a call never comes or is commonly ignored.
func (p *Pass) harmless(call *ast.CallExpr) bool {
	fn := p.callee(call)
	if fn == nil {
		return false
	}
	if slices.Contains(cleanup, fn.Name()) {
		return true
	}
	if recv := fn.Signature().Recv(); recv != nil {
		for _, t := range neverFail {
			if isType(recv.Type(), t[0], t[1]) {
				return true
			}
		}
		if fn.Name() == "RowsAffected" {
			return true // the drivers in use always know it
		}
	}
	if isFunc(fn, "fmt", "Print", "Printf", "Println", "Fprint", "Fprintf", "Fprintln") || isFunc(fn, "encoding/json", "Marshal") || isFunc(fn, "crypto/rand", "Read") {
		return true
	}
	// The client of an HTTP answer may be gone: the handler cannot do anything about it.
	answer := false
	ast.Inspect(call, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (isType(p.Info.TypeOf(id), "net/http", "ResponseWriter") || isType(p.Info.TypeOf(id), "net/http", "ResponseController")) {
			answer = true
		}
		return !answer
	})
	if answer {
		return true
	}
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		t := p.Info.TypeOf(sel.X)
		return t != nil && types.NewMethodSet(t).Lookup(nil, "BlockSize") != nil // a hash never fails
	}
	return false
}

// failed returns the error e of a condition "e != nil", or nil.
func (p *Pass) failed(cond ast.Expr) types.Object {
	b, ok := ast.Unparen(cond).(*ast.BinaryExpr)
	if !ok || b.Op != token.NEQ || !isNil(b.Y) {
		return nil
	}
	id, ok := ast.Unparen(b.X).(*ast.Ident)
	if !ok {
		return nil
	}
	return p.Info.Uses[id]
}

func isNil(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && id.Name == "nil"
}

// swallowedError finds "if err != nil" whose block forgets the error.
func (p *Pass) swallowedError(f function, i *ast.IfStmt) {
	err := p.failed(i.Cond)
	if err == nil || !isError(err.Type()) || p.uses(i.Body, err) || p.explained(&ast.BlockStmt{Lbrace: i.Pos(), Rbrace: i.Body.Rbrace}) {
		return
	}
	if len(i.Body.List) == 0 {
		p.report(i, "The error is checked and then ignored")
		return
	}
	switch last := i.Body.List[len(i.Body.List)-1].(type) {
	case *ast.BranchStmt:
		if last.Tok == token.CONTINUE && len(i.Body.List) == 1 {
			p.report(i, "A failed step is skipped without a trace")
		}
	case *ast.ReturnStmt:
		results := f.typ.Results
		if results == nil || len(last.Results) == 0 || !isNil(last.Results[len(last.Results)-1]) {
			return
		}
		for _, r := range last.Results {
			if !zero(r) {
				return // the result itself may tell what has happened
			}
		}
		if isError(p.Info.TypeOf(results.List[len(results.List)-1].Type)) {
			p.report(last, "The error is lost: the caller gets nil, as if all went well")
		}
	}
}

func zero(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return e.Name == "nil" || e.Name == "false"
	case *ast.BasicLit:
		return e.Value == "0" || e.Value == `""`
	case *ast.CompositeLit:
		return len(e.Elts) == 0
	}
	return false
}

// swallowedPanic finds "if r := recover(); r != nil" that does not look at r.
func (p *Pass) swallowedPanic(i *ast.IfStmt) {
	a, ok := i.Init.(*ast.AssignStmt)
	if !ok || len(a.Rhs) != 1 || len(a.Lhs) != 1 {
		return
	}
	call, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
	if !ok || !p.builtin(call, "recover") {
		return
	}
	id, ok := a.Lhs[0].(*ast.Ident)
	if !ok || p.Info.Defs[id] == nil || p.explained(i) || p.uses(i.Body, p.Info.Defs[id]) {
		return
	}
	p.report(i, "A panic is swallowed here: nobody learns what it was")
}
