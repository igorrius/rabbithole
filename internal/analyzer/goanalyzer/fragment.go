package goanalyzer

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"unicode"
	"unicode/utf8"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Fragments needs only the source, so it also works before Load and for code
// that does not build.
func (a *Analyzer) Fragments(_ string, src []byte, from, to analyzer.Place) []analyzer.Fragment {
	fset := token.NewFileSet()
	file, _ := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if file == nil || !file.Package.IsValid() {
		return nil
	}
	tf := fset.File(file.Package)
	start, ok1 := offset(tf, src, from)
	end, ok2 := offset(tf, src, to)
	if !ok1 || !ok2 {
		return nil
	}
	if start > end {
		start, end = end, start
	}
	if start == end {
		start, end, ok1 = wordAt(src, start)
	} else {
		start, end, ok1 = trim(src, start, end)
	}
	if !ok1 {
		return nil
	}
	lo, hi := tf.Pos(start), tf.Pos(end)
	for _, c := range file.Comments {
		if c.Pos() <= lo && hi <= c.End() {
			return nil
		}
	}

	place := func(p token.Pos) analyzer.Place {
		at := tf.PositionFor(p, false)
		return analyzer.Place{Line: at.Line, Col: at.Column}
	}
	var out []analyzer.Fragment // outermost first
	add := func(kind string, p, e token.Pos, name *ast.Ident) {
		f := analyzer.Fragment{Kind: kind, From: place(p), To: place(min(e, tf.Pos(len(src))))}
		if name != nil {
			f.Name = place(name.Pos())
		}
		if n := len(out); n > 0 && out[n-1].From == f.From && out[n-1].To == f.To {
			out = out[:n-1] // the inner one knows better what it is
		}
		out = append(out, f)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || lo < n.Pos() || n.End() < hi {
			return false
		}
		switch n := n.(type) {
		case *ast.File, *ast.FieldList, *ast.CommentGroup:
		case *ast.BlockStmt:
			statements(n.List, lo, hi, add)
		case *ast.CaseClause:
			add("statement", n.Pos(), n.End(), nil)
			statements(n.Body, lo, hi, add)
		case *ast.CommClause:
			add("statement", n.Pos(), n.End(), nil)
			statements(n.Body, lo, hi, add)
		case *ast.SelectorExpr:
			add("name", n.Pos(), n.End(), n.Sel)
			return n.X.End() >= hi // the name alone is less than what is meant
		default:
			add(kindOfNode(n), n.Pos(), n.End(), nameOf(n))
		}
		return true
	})
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// statements adds the run of statements a selection touches, if there are several.
func statements(list []ast.Stmt, lo, hi token.Pos, add func(string, token.Pos, token.Pos, *ast.Ident)) {
	first, last := -1, -1
	for i, s := range list {
		if s.End() > lo && s.Pos() < hi {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if last > first {
		add("statements", list[first].Pos(), list[last].End(), nil)
	}
}

func kindOfNode(n ast.Node) string {
	switch n.(type) {
	case *ast.Ident:
		return "name"
	case *ast.CallExpr:
		return "call"
	case *ast.FuncDecl:
		return "function"
	case *ast.FuncType:
		return "signature"
	case ast.Stmt:
		return "statement"
	case ast.Decl, ast.Spec, *ast.Field:
		return "declaration"
	}
	return "expression"
}

// nameOf returns the name a piece of code is about, or nil.
func nameOf(n ast.Node) *ast.Ident {
	switch n := n.(type) {
	case *ast.Ident:
		return n
	case *ast.SelectorExpr:
		return n.Sel
	case *ast.CallExpr:
		return nameOf(n.Fun)
	case *ast.ExprStmt:
		return nameOf(n.X)
	case *ast.StarExpr:
		return nameOf(n.X)
	case *ast.UnaryExpr:
		return nameOf(n.X)
	case *ast.ParenExpr:
		return nameOf(n.X)
	case *ast.IndexExpr:
		return nameOf(n.X)
	case *ast.IndexListExpr:
		return nameOf(n.X)
	case *ast.CompositeLit:
		if n.Type != nil {
			return nameOf(n.Type)
		}
	case *ast.KeyValueExpr:
		return nameOf(n.Key)
	case *ast.FuncDecl:
		return n.Name
	case *ast.TypeSpec:
		return n.Name
	case *ast.ValueSpec:
		return n.Names[0]
	case *ast.Field:
		if len(n.Names) > 0 {
			return n.Names[0]
		}
		return nameOf(n.Type)
	}
	return nil
}

func offset(f *token.File, src []byte, p analyzer.Place) (int, bool) {
	if p.Line < 1 || p.Line > f.LineCount() || p.Col < 1 {
		return 0, false
	}
	off := f.Offset(f.LineStart(p.Line)) + p.Col - 1
	return off, off <= len(src)
}

func word(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordAt returns the word that contains or touches a position, otherwise the
// character after or before it. False means there is only space.
func wordAt(src []byte, at int) (from, to int, ok bool) {
	from, to = at, at
	for from > 0 {
		r, n := utf8.DecodeLastRune(src[:from])
		if !word(r) {
			break
		}
		from -= n
	}
	for to < len(src) {
		r, n := utf8.DecodeRune(src[to:])
		if !word(r) {
			break
		}
		to += n
	}
	if from < to {
		return from, to, true
	}
	if r, n := utf8.DecodeRune(src[at:]); n > 0 && !unicode.IsSpace(r) {
		return at, at + n, true
	}
	if r, n := utf8.DecodeLastRune(src[:at]); n > 0 && !unicode.IsSpace(r) {
		return at - n, at, true
	}
	return 0, 0, false
}

func trim(src []byte, from, to int) (int, int, bool) {
	s := src[from:to]
	from += len(s) - len(bytes.TrimLeftFunc(s, unicode.IsSpace))
	to -= len(s) - len(bytes.TrimRightFunc(s, unicode.IsSpace))
	return from, to, from < to
}
