package goanalyzer

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// libraryDirs names the directories of all packages by what people know them as:
// module, version and the directory in it.
func libraryDirs(roots []*packages.Package) map[string]string {
	dirs := map[string]string{}
	packages.Visit(roots, nil, func(p *packages.Package) {
		if len(p.GoFiles) == 0 {
			return
		}
		name := "std/" + p.PkgPath
		if m := p.Module; m != nil {
			name = m.Path
			if m.Version != "" {
				name += "@" + m.Version
			}
			name += strings.TrimPrefix(p.PkgPath, m.Path)
		}
		dirs[filepath.Dir(p.GoFiles[0])] = name
	})
	return dirs
}

// Outline lists the declarations of a source.
func (a *Analyzer) Outline(p string, src []byte) []analyzer.Symbol {
	ix := codeindex.NewDecls(nil)
	if _, ok := addFile(ix, p, src, path.Dir(p)); !ok {
		return nil
	}
	return ix.Files[p].Symbols()
}

// Declared finds the declaration whose name is on a line, also a field or an
// interface method inside of a type.
func (a *Analyzer) Declared(_ string, src []byte, line int) (analyzer.Declared, bool) {
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if f == nil {
		return analyzer.Declared{}, false
	}
	at := func(p token.Pos) int { return fset.PositionFor(p, false).Line }
	made := func(n ast.Node, docs ...*ast.CommentGroup) analyzer.Declared {
		d := analyzer.Declared{From: at(n.Pos()), To: at(n.End())}
		for _, c := range docs {
			if c != nil && d.Doc == "" {
				d.Doc = strings.TrimSpace(c.Text())
				d.From = min(d.From, at(c.Pos()))
			}
		}
		return d
	}
	var found *analyzer.Declared
	named := func(n ast.Node, names []*ast.Ident, docs ...*ast.CommentGroup) {
		for _, id := range names {
			if at(id.Pos()) == line && found == nil {
				d := made(n, docs...)
				found = &d
			}
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			named(d, []*ast.Ident{d.Name}, d.Doc)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				// Alone, the keyword belongs to it and so does the comment above.
				var whole ast.Node = s
				var above *ast.CommentGroup
				if !d.Lparen.IsValid() {
					whole, above = d, d.Doc
				}
				switch s := s.(type) {
				case *ast.TypeSpec:
					named(whole, []*ast.Ident{s.Name}, above, s.Doc, s.Comment)
				case *ast.ValueSpec:
					named(whole, s.Names, above, s.Doc, s.Comment)
				}
			}
		}
	}
	if found == nil {
		ast.Inspect(f, func(n ast.Node) bool {
			if field, ok := n.(*ast.Field); ok {
				named(field, field.Names, field.Doc, field.Comment)
			}
			return found == nil
		})
	}
	if found == nil {
		return analyzer.Declared{}, false
	}
	return *found, true
}
