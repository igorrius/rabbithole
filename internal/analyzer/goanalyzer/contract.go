package goanalyzer

import (
	"go/ast"
	"go/token"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

func (b *declBuilder) line(p token.Pos) int { return b.fset.PositionFor(p, false).Line }

var namedError = regexp.MustCompile(`^(Err[A-Z]\w*|EOF)$`)

func (b *declBuilder) funcFacts(d *ast.FuncDecl) []codeindex.Fact {
	var out []codeindex.Fact
	list := func(kind string, l *ast.FieldList, named bool) (types []ast.Expr) {
		if l == nil {
			return nil
		}
		for _, f := range l.List {
			for i := range max(len(f.Names), 1) {
				text := b.text(f.Type.Pos(), f.Type.End())
				if named {
					name := "_"
					if i < len(f.Names) {
						name = f.Names[i].Name
					}
					text = name + " " + text
				}
				out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: b.line(f.Type.Pos())})
				types = append(types, f.Type)
			}
		}
		return types
	}
	list(codeindex.FactParam, d.Type.Params, true)
	results := list(codeindex.FactResult, d.Type.Results, false)
	if d.Body == nil {
		return out
	}
	for _, t := range b.touches(d) {
		out = append(out, codeindex.Fact{Kind: codeindex.FactTouch, Text: t, Line: b.line(d.Pos())})
	}
	branches := 0
	ast.Inspect(d.Body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
			branches++
		}
		return true
	})
	if branches > 0 {
		out = append(out, codeindex.Fact{Kind: codeindex.FactBranches, Text: strconv.Itoa(branches), Line: b.line(d.Pos())})
	}
	seen := map[string]bool{}
	add := func(kind, text string, at token.Pos) {
		if !seen[kind+text] {
			seen[kind+text] = true
			out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: b.line(at)})
		}
	}
	ast.Inspect(d.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if returnsNil(n, results) {
				add(codeindex.FactNil, "", n.Pos())
			}
			ast.Inspect(n, func(x ast.Node) bool {
				if id, ok := x.(*ast.Ident); ok && namedError.MatchString(id.Name) {
					add(codeindex.FactError, id.Name, n.Pos())
				}
				return true
			})
		case *ast.CallExpr:
			switch f := n.Fun.(type) {
			case *ast.Ident:
				if f.Name == "panic" {
					add(codeindex.FactStop, "panic", n.Pos())
				}
			case *ast.SelectorExpr:
				if x, ok := f.X.(*ast.Ident); ok && (x.Name == "os" && f.Sel.Name == "Exit" || x.Name == "log" && strings.HasPrefix(f.Sel.Name, "Fatal")) {
					add(codeindex.FactStop, "end the program", n.Pos())
				}
			}
		}
		return true
	})
	return out
}

// returnsNil reports whether a function gives its caller a nil pointer and nothing that tells why.
func returnsNil(r *ast.ReturnStmt, results []ast.Expr) bool {
	if len(r.Results) != len(results) || len(results) == 0 || len(results) > 2 {
		return false
	}
	if _, ok := results[0].(*ast.StarExpr); !ok {
		return false
	}
	if len(results) == 2 {
		if id, ok := results[1].(*ast.Ident); !ok || id.Name != "error" {
			return false
		}
	}
	for _, e := range r.Results {
		if id, ok := e.(*ast.Ident); !ok || id.Name != "nil" {
			return false
		}
	}
	return true
}

// formats are struct tags that name a field for other programs or for stored data.
var formats = []string{"json", "yaml", "xml", "db", "bson", "toml"}

func (b *declBuilder) typeFacts(s *ast.TypeSpec) []codeindex.Fact {
	st, ok := s.Type.(*ast.StructType)
	if !ok {
		return nil
	}
	var out []codeindex.Fact
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			continue
		}
		raw, err := strconv.Unquote(f.Tag.Value)
		if err != nil {
			continue
		}
		for _, format := range formats {
			name, _, _ := strings.Cut(reflect.StructTag(raw).Get(format), ",")
			if name != "" && name != "-" {
				out = append(out, codeindex.Fact{Kind: codeindex.FactName, Text: format + " " + name, Line: b.line(f.Pos())})
			}
		}
	}
	return out
}
