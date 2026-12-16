package goanalyzer

import (
	"go/ast"
	"go/token"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// features describes a function by its syntax.
func features(d *ast.FuncDecl) []uint32 {
	if d.Body == nil {
		return nil
	}
	var out codeindex.Features
	add := out.Add
	for _, w := range codeindex.Words(d.Name.Name) {
		add("name", w)
	}
	for _, l := range []*ast.FieldList{d.Type.Params, d.Type.Results} {
		if l != nil {
			for _, f := range l.List {
				add("type", typeText(f.Type))
			}
		}
	}
	ast.Inspect(d.Body, func(n ast.Node) bool {
		token := ""
		switch n := n.(type) {
		case nil:
			return false
		case *ast.SelectorExpr:
			add("uses", n.Sel.Name)
			token = "." + n.Sel.Name
		case *ast.CallExpr:
			token = "call"
			if id, ok := n.Fun.(*ast.Ident); ok {
				add("calls", id.Name)
			}
		case *ast.BasicLit:
			token = n.Kind.String()
			if len(n.Value) > 1 { // 0 and 1 say nothing
				add("literal", n.Value)
			}
		case *ast.BinaryExpr:
			token = n.Op.String()
			if l, ok := n.Y.(*ast.BasicLit); ok {
				add("op", n.Op.String()+l.Value)
			}
		case *ast.AssignStmt:
			token = n.Tok.String()
		case *ast.UnaryExpr:
			token = "u" + n.Op.String()
		case *ast.CompositeLit:
			token = "lit"
			if n.Type != nil {
				add("makes", typeText(n.Type))
			}
		case *ast.IfStmt:
			token = "if"
		case *ast.ForStmt, *ast.RangeStmt:
			token = "for"
		case *ast.SwitchStmt, *ast.TypeSwitchStmt:
			token = "switch"
		case *ast.ReturnStmt:
			token = "return"
		case *ast.IndexExpr, *ast.SliceExpr:
			token = "index"
		case *ast.FuncLit:
			token = "func"
		case *ast.DeferStmt:
			token = "defer"
		case *ast.GoStmt:
			token = "go"
		}
		if token != "" {
			out.Shape(token)
		}
		return true
	})
	return out.Sorted()
}

func typeText(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + typeText(t.X)
	case *ast.SelectorExpr:
		return typeText(t.X) + "." + t.Sel.Name
	case *ast.ArrayType:
		return "[]" + typeText(t.Elt)
	case *ast.Ellipsis:
		return "[]" + typeText(t.Elt)
	case *ast.MapType:
		return "map[" + typeText(t.Key) + "]" + typeText(t.Value)
	case *ast.FuncType:
		return "func"
	case *ast.InterfaceType:
		return "interface"
	}
	return token.ILLEGAL.String()
}
