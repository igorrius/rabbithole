package detect

import (
	"go/ast"
	"go/token"
	"go/types"
	"sync"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

var resourcesDetector = Detector{codeindex.ResourcesKind, findLeaks}

func findLeaks(p *Pass) {
	if p.Test {
		return
	}
	for _, d := range p.File.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Body == nil {
			continue
		}
		ast.Inspect(f.Body, func(n ast.Node) bool {
			if a, ok := n.(*ast.AssignStmt); ok && len(a.Rhs) == 1 {
				if call, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr); ok {
					p.opened(f, a, call)
				}
			}
			return true
		})
	}
	p.missingTimeouts()
}

// opened looks at what a call has returned into variables.
func (p *Pass) opened(f *ast.FuncDecl, a *ast.AssignStmt, call *ast.CallExpr) {
	fn := p.callee(call)
	for i, l := range a.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok {
			continue
		}
		if id.Name == "_" {
			t := p.resultType(call, i)
			if i == 0 && isType(t, "net/http", "Response") {
				p.report(a, "The body of the answer is never closed, so its connection stays busy")
			}
			if i == 1 && isFunc(fn, "context", "WithCancel", "WithTimeout", "WithDeadline", "WithCancelCause", "WithTimeoutCause", "WithDeadlineCause") {
				p.report(a, "The cancel function is thrown away: the context holds its resources until the parent ends")
			}
			continue
		}
		obj := p.Info.Defs[id]
		if obj == nil {
			obj = p.Info.Uses[id]
		}
		if obj == nil || obj.Pos() < f.Body.Pos() || obj.Pos() > f.Body.End() {
			continue // it lives on after the function
		}
		switch t := obj.Type(); {
		case i == 0 && isType(t, "net/http", "Response"):
			if u := p.usage(f.Body, obj, "Body"); !u.closed && !u.escapes {
				p.report(a, id.Name+".Body is never closed, so its connection stays busy")
			}
		case isType(t, "os", "File") && fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "os":
			if u := p.usage(f.Body, obj, ""); !u.closed && !u.escapes {
				p.report(a, id.Name+" is never closed")
			}
		case isRows(t):
			u := p.usage(f.Body, obj, "")
			if u.escapes {
				break
			}
			if !u.closed {
				p.report(a, id.Name+" is never closed, so its connection stays busy")
			}
			if u.called["Next"] && !u.called["Err"] {
				p.report(a, id.Name+".Err() is never checked: a result that broke off looks complete")
			}
		}
	}
}

func (p *Pass) resultType(call *ast.CallExpr, i int) types.Type {
	switch t := p.Info.TypeOf(call).(type) {
	case *types.Tuple:
		if i < t.Len() {
			return t.At(i).Type()
		}
	case types.Type:
		if i == 0 {
			return t
		}
	}
	return nil
}

// isRows recognizes rows of database/sql and of libraries alike.
func isRows(t types.Type) bool {
	e := types.Unalias(t)
	if ptr, ok := e.(*types.Pointer); ok {
		e = types.Unalias(ptr.Elem())
	}
	n, ok := e.(*types.Named)
	if !ok || n.Obj().Name() != "Rows" {
		return false
	}
	ms := types.NewMethodSet(t)
	for _, m := range []string{"Next", "Close", "Err", "Scan"} {
		if ms.Lookup(nil, m) == nil {
			return false
		}
	}
	return true
}

type usage struct {
	closed, escapes bool
	called          map[string]bool // methods
}

// usage tells what a function does with a variable, or with one field of it. A
// value that is returned, stored or given to other code may be closed there.
func (p *Pass) usage(body *ast.BlockStmt, obj types.Object, field string) usage {
	u := usage{called: map[string]bool{}}
	var path []ast.Node // the ancestors of the node
	parent := func(n int) ast.Node {
		if n > len(path) {
			return nil
		}
		return path[len(path)-n]
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		defer func() { path = append(path, n) }()
		id, ok := n.(*ast.Ident)
		if !ok || p.Info.Uses[id] != obj {
			return true
		}
		var value ast.Node = id
		up := 1
		if field != "" {
			if sel, ok := parent(1).(*ast.SelectorExpr); ok && sel.X == id {
				if sel.Sel.Name != field {
					return true // another field says nothing
				}
				value, up = sel, 2
			}
		}
		switch x := parent(up).(type) {
		case *ast.SelectorExpr:
			u.called[x.Sel.Name] = true
			u.closed = u.closed || x.Sel.Name == "Close"
		case *ast.CallExpr:
			if fn := p.callee(x); x.Fun != value && !p.conversion(x) && (fn == nil || !standard(fn.Pkg())) {
				u.escapes = true
			}
		case *ast.BinaryExpr, *ast.ExprStmt:
		case *ast.AssignStmt:
			for _, r := range x.Rhs {
				u.escapes = u.escapes || r == value
			}
		default:
			u.escapes = true
		}
		return true
	})
	return u
}

func (p *Pass) conversion(call *ast.CallExpr) bool {
	tv, ok := p.Info.Types[call.Fun]
	return ok && tv.IsType()
}

// missingTimeouts finds HTTP clients and servers that may wait forever.
func (p *Pass) missingTimeouts() {
	if p.Package.timeouts == nil {
		p.Package.timeouts = sync.OnceValue(p.setsTimeouts)
	}
	if p.Package.timeouts() {
		return
	}
	ast.Inspect(p.File, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			t := p.Info.TypeOf(n)
			switch {
			case isType(t, "net/http", "Client") && !hasKey(n, "Timeout"):
				p.report(n, "This HTTP client has no Timeout: a silent server blocks it forever")
			case isType(t, "net/http", "Server") && !hasKey(n, "ReadTimeout") && !hasKey(n, "ReadHeaderTimeout"):
				p.report(n, "This HTTP server has no ReadHeaderTimeout: slow clients can hold all its connections")
			}
		case *ast.CallExpr:
			switch fn := p.callee(n); {
			case isFunc(fn, "net/http", "Get", "Post", "PostForm", "Head"):
				p.report(n, "http."+fn.Name()+" has no timeout: a silent server blocks it forever")
			case isFunc(fn, "net/http", "ListenAndServe", "ListenAndServeTLS"):
				p.report(n, "http."+fn.Name()+" has no timeouts: slow clients can hold all its connections")
			}
		}
		return true
	})
}

// setsTimeouts reports whether the package limits its requests in another way: with
// a context, or by setting the field later.
func (p *Pass) setsTimeouts() bool {
	found := false
	for _, f := range p.Package.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if fn := p.callee(n); isFunc(fn, "net/http", "NewRequestWithContext") {
					found = true
				} else if fn != nil && fn.Name() == "WithContext" {
					if recv := fn.Signature().Recv(); recv != nil && isType(recv.Type(), "net/http", "Request") {
						found = true
					}
				}
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					sel, ok := l.(*ast.SelectorExpr)
					if !ok || n.Tok != token.ASSIGN {
						continue
					}
					switch sel.Sel.Name {
					case "Timeout", "ReadTimeout", "ReadHeaderTimeout":
						t := p.Info.TypeOf(sel.X)
						found = found || isType(t, "net/http", "Client") || isType(t, "net/http", "Server")
					}
				}
			}
			return !found
		})
	}
	return found
}

func hasKey(l *ast.CompositeLit, key string) bool {
	for _, e := range l.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == key {
				return true
			}
		} else {
			return true // all fields in order
		}
	}
	return false
}
