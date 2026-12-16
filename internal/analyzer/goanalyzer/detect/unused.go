package detect

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Whether anything uses a declaration is found with the call graph, outside of this package.
var unusedDetector = Detector{
	ID: "unused", Name: "Dead and extra", run: findDeadCode,
	About: "New code that nothing uses, or only tests, branches that can never run, and an interface with one implementation.",
}

func findDeadCode(p *Pass) {
	if p.Test {
		return
	}
	ast.Inspect(p.File, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt:
			p.unreachable(n.List)
		case *ast.CaseClause:
			p.unreachable(n.Body)
		case *ast.CommClause:
			p.unreachable(n.Body)
		case *ast.IfStmt:
			p.neverTrue(n)
		}
		return true
	})
	p.repeatedConditions()
}

// unreachable finds a statement after one that always leaves.
func (p *Pass) unreachable(list []ast.Stmt) {
	for i, s := range list[:max(len(list)-1, 0)] {
		leaves := false
		switch s := s.(type) {
		case *ast.ReturnStmt:
			leaves = true
		case *ast.BranchStmt:
			leaves = s.Tok != token.FALLTHROUGH
		case *ast.ExprStmt:
			call, ok := s.X.(*ast.CallExpr)
			leaves = ok && (p.builtin(call, "panic") || isFunc(p.callee(call), "os", "Exit"))
		}
		if !leaves {
			continue
		}
		if _, label := list[i+1].(*ast.LabeledStmt); !label {
			p.report(list[i+1], "This code never runs: the line before it always leaves")
		}
		return
	}
}

// neverTrue finds conditions that are the same every time. Named constants are often
// switches for a build.
func (p *Pass) neverTrue(i *ast.IfStmt) {
	tv, ok := p.Info.Types[i.Cond]
	if !ok || tv.Value == nil {
		return
	}
	named := false
	ast.Inspect(i.Cond, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if c, ok := p.Info.Uses[id].(*types.Const); ok && c.Pkg() != nil {
				named = true
			}
		}
		return true
	})
	if !named {
		p.report(i, "This condition is always "+tv.Value.String())
	}
}

// repeatedConditions finds "else if" with a condition that was asked already.
func (p *Pass) repeatedConditions() {
	inner := map[*ast.IfStmt]bool{}
	ast.Inspect(p.File, func(n ast.Node) bool {
		i, ok := n.(*ast.IfStmt)
		if !ok || inner[i] {
			return true
		}
		asked := map[string]bool{}
		for ; i != nil; i, _ = i.Else.(*ast.IfStmt) {
			inner[i] = true
			text := types.ExprString(i.Cond)
			if i.Init != nil || p.calls(i.Cond) {
				asked = map[string]bool{} // the answer may be another one now
				continue
			}
			if asked[text] {
				p.report(i.Cond, "This branch never runs: the same was asked above")
			}
			asked[text] = true
		}
		return true
	})
}

func (p *Pass) calls(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			found = true
		case *ast.UnaryExpr:
			found = found || n.Op == token.ARROW
		}
		return !found
	})
	return found
}
