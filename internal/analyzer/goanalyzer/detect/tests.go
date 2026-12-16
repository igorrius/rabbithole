package detect

import (
	"go/ast"
	"go/types"
	"strings"
)

// Which code the tests reach is found with the call graph, outside of this package.
var testsDetector = Detector{
	ID: "tests", Name: "Tests", run: findEmptyTests,
	About: "Changed logic that no test reaches, tests that check nothing and tests that are always skipped.",
}

func findEmptyTests(p *Pass) {
	if !p.Test {
		return
	}
	for _, d := range p.File.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Body == nil || !strings.HasPrefix(f.Name.Name, "Test") || len(f.Type.Params.List) != 1 || !isType(p.Info.TypeOf(f.Type.Params.List[0].Type), "testing", "T") {
			continue
		}
		if s := p.skipped(f.Body); s != nil {
			p.report(s, f.Name.Name+" is always skipped")
		} else if !p.checks(f.Body) {
			p.report(f.Name, f.Name.Name+" checks nothing: only a panic can make it fail")
		}
	}
}

func (p *Pass) skipped(body *ast.BlockStmt) ast.Stmt {
	for _, s := range body.List {
		if e, ok := s.(*ast.ExprStmt); ok {
			if call, ok := e.X.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && p.isT(sel.X) && strings.HasPrefix(sel.Sel.Name, "Skip") && sel.Sel.Name != "Skipped" {
					return s
				}
			}
		}
	}
	return nil
}

func (p *Pass) isT(e ast.Expr) bool { return isType(p.Info.TypeOf(e), "testing", "T") }

// checks reports whether a test can fail: it says so itself or gives t to other code.
func (p *Pass) checks(body *ast.BlockStmt) bool {
	found := false
	harmless := map[*ast.Ident]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			id, ok := n.X.(*ast.Ident)
			if !ok || !p.isT(id) {
				break
			}
			switch n.Sel.Name {
			case "Run", "Log", "Logf", "Parallel", "Helper", "TempDir", "Setenv", "Chdir", "Cleanup", "Name", "Context", "Skip", "Skipf", "SkipNow", "Deadline", "Output":
				harmless[id] = true
			}
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" && p.isT(sel.X) && len(n.Args) == 2 {
				if _, literal := n.Args[1].(*ast.FuncLit); !literal {
					found = true
				}
			}
			found = found || p.builtin(n, "panic")
		case *ast.Ident:
			if _, ok := p.Info.Uses[n].(*types.Var); ok && p.isT(n) && !harmless[n] {
				found = true
			}
		}
		return !found
	})
	return found
}
