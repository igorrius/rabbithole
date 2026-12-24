// Package gone says how Go writes the protection that package gone of rabbithole looks
// for: checks, locks, deferred calls and tests.
package gone

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/gone"
)

// Find compares the changed files with the base, given by old path.
func Find(files []diffparse.FileDiff, base map[string][]byte) []gone.Found {
	files = slices.DeleteFunc(slices.Clone(files), func(f diffparse.FileDiff) bool { return !strings.HasSuffix(f.Path(), ".go") })
	return gone.Find(files, base, read)
}

func read(p, as string, src []byte) []*gone.Function {
	fset := token.NewFileSet()
	file, _ := parser.ParseFile(fset, p, src, parser.ParseComments|parser.SkipObjectResolution)
	if file == nil {
		return nil
	}
	var out []*gone.Function
	for _, d := range file.Decls {
		d, ok := d.(*ast.FuncDecl)
		if !ok || d.Body == nil {
			continue
		}
		name := d.Name.Name
		if d.Recv != nil && len(d.Recv.List) > 0 {
			name = rootOf(d.Recv.List[0].Type) + "." + name
		}
		line := func(n token.Pos) int { return fset.PositionFor(n, false).Line }
		test := strings.HasSuffix(p, "_test.go")
		f := &gone.Function{Scope: path.Dir(as), Group: path.Dir(as), Name: name, From: line(d.Pos()), To: line(d.End()), Test: test,
			Case: test && strings.HasPrefix(name, "Test") && name != "TestMain", Generated: ast.IsGenerated(file), Names: map[string]bool{}}
		r := reader{f: f, src: src, offset: func(n token.Pos) int { return fset.PositionFor(n, false).Offset }, line: line}
		r.read(d)
		out = append(out, f)
	}
	return out
}

type reader struct {
	f            *gone.Function
	src          []byte
	offset, line func(token.Pos) int
}

func (r *reader) add(k gone.Kind, text, root string, names []string, at ast.Node) {
	r.f.Things = append(r.f.Things, gone.Thing{Kind: k, Text: text, Root: root, Names: names, Line: r.line(at.Pos())})
}

// protects are names of functions whose call is a check.
var protects = regexp.MustCompile(`^(?i:check|verify|validate|ensure|authori[sz]e|authenticate|sanitize|escape|auth|require)(d|r)?([A-Z_0-9].*)?$`)

// middleware are names of functions that are given to a router to guard it.
var middleware = regexp.MustCompile(`(?i)^(with|require)?(auth|csrf|cors|rate_?limit|permission)`)

// library functions with such names build something instead.
var builders = regexp.MustCompile(`^(regexp|errors|require|assert|template|url|html|strconv|json)\.`)

func (r *reader) read(d *ast.FuncDecl) {
	ast.Inspect(d, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if n != d.Name {
				r.f.Names[n.Name] = true
			}
		case *ast.ForStmt, *ast.RangeStmt:
			r.f.Loops++
		case *ast.IfStmt:
			r.add(gone.Branch, "", "", nil, n)
			r.check(n)
		case *ast.SwitchStmt:
			r.add(gone.Branch, "", "", nil, n)
		case *ast.DeferStmt:
			if sel, ok := n.Call.Fun.(*ast.SelectorExpr); ok && len(n.Call.Args) == 0 && !strings.HasSuffix(sel.Sel.Name, "nlock") {
				if root := rootOf(sel.X); root != "" {
					r.add(gone.Cleanup, r.text(sel), root, nil, n)
				}
			}
		case *ast.CallExpr:
			r.call(n)
		}
		return true
	})
}

func (r *reader) call(n *ast.CallExpr) {
	text := r.text(n.Fun)
	name := last(text)
	if x, ok := n.Fun.(*ast.Ident); ok && x.Name == "recover" {
		r.add(gone.Rescue, "does not recover from a panic", "", nil, n)
	}
	sel, method := n.Fun.(*ast.SelectorExpr)
	switch {
	case method && (name == "Lock" || name == "RLock") && len(n.Args) == 0:
		r.add(gone.Lock, r.text(sel.X), rootOf(sel.X), nil, n)
	case text == "context.WithTimeout" || text == "context.WithDeadline":
		r.add(gone.Limit, text, "", nil, n)
	}
	if r.f.Test {
		r.assertion(n, sel)
		return
	}
	if method {
		r.add(gone.Plain, text, rootOf(sel.X), nil, n)
	}
	if protects.MatchString(name) && !builders.MatchString(text) {
		r.add(gone.Call, text, "", nil, n)
	}
	for _, a := range n.Args {
		switch a.(type) {
		case *ast.Ident, *ast.SelectorExpr:
			if t := r.text(a); middleware.MatchString(last(t)) && (name == "Use" || name == "With" || name == "Group") {
				r.add(gone.Call, t, "", nil, n)
			}
		}
	}
}

var failing = map[string]bool{"Error": true, "Errorf": true, "Fatal": true, "Fatalf": true, "Fail": true, "FailNow": true}

func (r *reader) assertion(n *ast.CallExpr, sel *ast.SelectorExpr) {
	if sel != nil {
		x := rootOf(sel.X)
		if x == "t" && failing[sel.Sel.Name] || x == "assert" || x == "require" {
			r.f.Asserts++
			r.add(gone.Assert, "", "", nil, n)
			return
		}
	}
	for _, a := range n.Args {
		if id, ok := a.(*ast.Ident); ok && id.Name == "t" {
			r.f.Helpers++
		}
	}
}

// check notes a condition after which the function ends with an error.
func (r *reader) check(n *ast.IfStmt) {
	if len(n.Body.List) == 0 || !fails(n.Body.List, n.Cond) {
		return
	}
	names, root := operands(n.Cond)
	if len(names) > 0 {
		r.add(gone.Check, r.text(n.Cond), root, names, n)
	}
}

var (
	errorName = regexp.MustCompile(`^(?i:e|err\w*|\w*err|\w*error)$`)
	tellsFail = regexp.MustCompile(`(?i)err|fail|abort|reject|forbid|denied|unauthori[sz]ed|notfound|badrequest|panic|fatal|^exit$|writeheader`)
)

// fails reports whether a block leaves the function and says that something is wrong.
func fails(list []ast.Stmt, cond ast.Expr) bool {
	tells := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && tellsFail.MatchString(id.Name) {
				found = true
			}
			return !found
		})
		return found
	}
	switch s := list[len(list)-1].(type) {
	case *ast.ReturnStmt:
		for _, x := range s.Results {
			if id, ok := x.(*ast.Ident); ok && id.Name == "false" || tells(x) {
				return true
			}
		}
		if len(s.Results) > 0 {
			return false
		}
		if len(list) == 1 {
			return asksNil(cond)
		}
		return slices.ContainsFunc(list[:len(list)-1], func(s ast.Stmt) bool { return tells(s) })
	case *ast.ExprStmt:
		x, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		switch f := x.Fun.(type) {
		case *ast.Ident:
			return f.Name == "panic"
		case *ast.SelectorExpr:
			return f.Sel.Name == "Exit" || strings.HasPrefix(f.Sel.Name, "Fatal")
		}
	}
	return false
}

func asksNil(cond ast.Expr) bool {
	b, ok := cond.(*ast.BinaryExpr)
	if !ok || b.Op != token.EQL {
		return false
	}
	id, ok := b.Y.(*ast.Ident)
	return ok && id.Name == "nil"
}

// operands lists what a condition is about, and the first variable in it. Errors of
// calls are left out: such a condition belongs to its call.
func operands(cond ast.Expr) (names []string, root string) {
	ast.Inspect(cond, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			names = append(names, n.Sel.Name)
			if root == "" {
				root = rootOf(n)
			}
			if _, plain := n.X.(*ast.Ident); plain {
				return false
			}
		case *ast.Ident:
			switch n.Name {
			case "nil", "true", "false", "len", "cap", "string", "int":
				return true
			}
			if errorName.MatchString(n.Name) {
				return true
			}
			names = append(names, n.Name)
			if root == "" {
				root = n.Name
			}
		}
		return true
	})
	return names, root
}

func (r *reader) text(n ast.Node) string {
	lo, hi := r.offset(n.Pos()), r.offset(n.End())
	if lo < 0 || hi > len(r.src) || lo >= hi {
		return ""
	}
	const longest = 80
	s := []rune(strings.Join(strings.Fields(string(r.src[lo:hi])), " "))
	if len(s) > longest {
		return string(s[:longest]) + "…"
	}
	return string(s)
}

// rootOf is the variable or package an expression begins with.
func rootOf(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			e = x.X
		case *ast.CallExpr:
			e = x.Fun
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		default:
			return ""
		}
	}
}

// last is the last name of "a.b.C".
func last(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }
