package goanalyzer

import (
	"cmp"
	"go/ast"
	"go/printer"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

const (
	maxConditions = 3  // around one call, the innermost ones
	maxCondition  = 48 // characters
)

// condition is a part of a file that runs only in some case.
type condition struct {
	from, to int
	text     string
}

// conditions lists what decides whether code of a file runs: branches, cases,
// loops, go and defer, by where they begin.
func conditions(fset *token.FileSet, file *ast.File) []condition {
	var out []condition
	add := func(n ast.Node, text string) {
		if n == nil {
			return
		}
		r := []rune(strings.Join(strings.Fields(text), " "))
		if len(r) > maxCondition {
			r = append(r[:maxCondition-1], '…')
		}
		out = append(out, condition{fset.PositionFor(n.Pos(), false).Offset, fset.PositionFor(n.End(), false).Offset, string(r)})
	}
	clauses := func(body *ast.BlockStmt, subject string) {
		for _, s := range body.List {
			c, ok := s.(*ast.CaseClause)
			if !ok {
				continue
			}
			values := make([]string, len(c.List))
			for i, e := range c.List {
				values[i] = types.ExprString(e)
			}
			text := "otherwise"
			switch {
			case len(values) > 0 && subject == "":
				text = "if " + strings.Join(values, " or ")
			case len(values) > 0:
				text = subject + " is " + strings.Join(values, " or ")
			}
			for _, b := range c.Body {
				add(b, text)
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.IfStmt:
			add(n.Body, "if "+types.ExprString(n.Cond))
			if b, ok := n.Else.(*ast.BlockStmt); ok { // "else if" says enough by itself
				add(b, "unless "+types.ExprString(n.Cond))
			}
		case *ast.SwitchStmt:
			subject := ""
			if n.Tag != nil {
				subject = types.ExprString(n.Tag)
			}
			clauses(n.Body, subject)
		case *ast.TypeSwitchStmt:
			clauses(n.Body, subjectOf(n))
		case *ast.SelectStmt:
			for _, s := range n.Body.List {
				c, ok := s.(*ast.CommClause)
				if !ok {
					continue
				}
				text := "otherwise"
				if c.Comm != nil {
					var b strings.Builder
					_ = printer.Fprint(&b, fset, c.Comm)
					text = "on " + b.String()
				}
				for _, b := range c.Body {
					add(b, text)
				}
			}
		case *ast.ForStmt:
			text := "in a loop"
			if n.Cond != nil {
				text = "while " + types.ExprString(n.Cond)
			}
			add(n.Body, text)
		case *ast.RangeStmt:
			add(n.Body, "for each of "+types.ExprString(n.X))
		case *ast.GoStmt:
			add(n.Call, "go")
		case *ast.DeferStmt:
			add(n.Call, "defer")
		}
		return true
	})
	slices.SortStableFunc(out, func(a, b condition) int { return cmp.Compare(a.from, b.from) }) // outer ones stay first
	return out
}

func subjectOf(n *ast.TypeSwitchStmt) string {
	var e ast.Expr
	switch a := n.Assign.(type) {
	case *ast.AssignStmt:
		e = a.Rhs[0]
	case *ast.ExprStmt:
		e = a.X
	}
	if t, ok := e.(*ast.TypeAssertExpr); ok {
		return types.ExprString(t.X)
	}
	return "type"
}

// when tells under which conditions of a declaration a place in it runs, or "".
func when(all []condition, d *codeindex.Decl, off int) string {
	var texts []string
	first, _ := slices.BinarySearchFunc(all, d.Start, func(c condition, start int) int { return cmp.Compare(c.from, start) })
	for _, c := range all[first:] {
		if c.from > off {
			break
		}
		if off < c.to {
			texts = append(texts, c.text)
		}
	}
	if len(texts) > maxConditions {
		texts = slices.Insert(texts[len(texts)-maxConditions:], 0, "…")
	}
	return strings.Join(texts, ", ")
}
