// Package detect finds places in Go code that a reviewer easily overlooks. Every
// detector looks for one kind of them and says nothing when it is not certain.
package detect

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Detector looks for one kind of places in a file.
type Detector struct {
	analyzer.MarkerKind
	run func(*Pass)
}

// All lists the detectors in the order people see them.
func All() []Detector {
	return []Detector{errorsDetector, resourcesDetector, concurrencyDetector, unusedDetector, testsDetector, hardcodeDetector}
}

// Found is a place worth a look.
type Found struct {
	Kind string // ID of the detector
	Pos  token.Pos
	Text string
}

// Pass is one type-checked file. Code that does not compile lacks some types.
type Pass struct {
	Fset *token.FileSet
	Pkg  *types.Package
	Info *types.Info
	File *ast.File
	// Package is the same for all of its files.
	Package *Package
	Test    bool
	// Explained reports whether a comment ends on one of these lines of the file.
	Explained func(from, to int) bool

	kind string
	out  []Found
}

// Package is what the files of one have in common.
type Package struct {
	Files []*ast.File

	timeouts func() bool                     // see setsTimeouts
	bodies   map[types.Object]*ast.BlockStmt // see bodyOf
}

// Run returns what the detectors find in a file. One that fails loses only what it
// would have found there.
func Run(p *Pass) []Found {
	for _, d := range All() {
		p.kind = d.ID
		n := len(p.out)
		func() {
			defer func() {
				if r := recover(); r != nil {
					p.out = p.out[:n]
				}
			}()
			d.run(p)
		}()
	}
	return p.out
}

func (p *Pass) report(n ast.Node, text string) {
	p.out = append(p.out, Found{Kind: p.kind, Pos: n.Pos(), Text: text})
}

func (p *Pass) line(pos token.Pos) int { return p.Fset.PositionFor(pos, false).Line }

// explained reports whether the author has commented on n: above it or on its lines.
func (p *Pass) explained(n ast.Node) bool { return p.Explained(p.line(n.Pos())-1, p.line(n.End())) }

// function is a declared function or a function literal.
type function struct {
	typ  *ast.FuncType
	body *ast.BlockStmt
}

// functions calls f for every function of the file, literals included.
func (p *Pass) functions(f func(function)) {
	ast.Inspect(p.File, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Body != nil {
				f(function{n.Type, n.Body})
			}
		case *ast.FuncLit:
			f(function{n.Type, n.Body})
		}
		return true
	})
}

// own walks over code that runs as part of the function itself, without literals in it.
func own(body ast.Node, f func(ast.Node) bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		return n != nil && f(n)
	})
}

// callee is the called function or method, or nil.
func (p *Pass) callee(call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.IndexExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			id = x
		}
	}
	if id == nil {
		return nil
	}
	fn, _ := p.Info.Uses[id].(*types.Func)
	return fn
}

// builtin reports whether a call is one of the built-in function.
func (p *Pass) builtin(call *ast.CallExpr, name string) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok || id.Name != name {
		return false
	}
	_, ok = p.Info.Uses[id].(*types.Builtin)
	return ok
}

// isFunc reports whether fn is a package-level function such as ("net/http", "Get").
func isFunc(fn *types.Func, pkg string, names ...string) bool {
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != pkg || fn.Signature().Recv() != nil {
		return false
	}
	for _, n := range names {
		if fn.Name() == n {
			return true
		}
	}
	return false
}

// isType reports whether t is a named type or a pointer to it.
func isType(t types.Type, pkg, name string) bool {
	if t == nil {
		return false
	}
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		t = ptr.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == name && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == pkg
}

var errorType = types.Universe.Lookup("error").Type()

func isError(t types.Type) bool { return t != nil && types.Identical(t, errorType) }

// standard reports whether a package belongs to the standard library.
func standard(pkg *types.Package) bool {
	if pkg == nil {
		return true // built in
	}
	first, _, _ := strings.Cut(pkg.Path(), "/")
	return !strings.Contains(first, ".") && stdRoots[first]
}

// stdRoots are the first elements of the paths where values are passed on to the
// standard library; a module may have a path without a dot as well.
var stdRoots = map[string]bool{"archive": true, "bufio": true, "bytes": true, "compress": true, "crypto": true, "encoding": true, "fmt": true,
	"hash": true, "html": true, "image": true, "io": true, "log": true, "mime": true, "os": true, "strings": true, "text": true, "errors": true}

func (p *Pass) uses(root ast.Node, obj types.Object) bool {
	used := false
	ast.Inspect(root, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && p.Info.Uses[id] == obj {
			used = true
		}
		return !used
	})
	return used
}

// name is how the code writes a called function: "json.Unmarshal".
func name(e ast.Expr) string {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x := name(e.X); x != "" {
			return x + "." + e.Sel.Name
		}
		return e.Sel.Name
	case *ast.IndexExpr:
		return name(e.X)
	}
	return ""
}
