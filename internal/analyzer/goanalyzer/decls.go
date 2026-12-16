package goanalyzer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

// fileNotes is what else a file says. It is only needed until Load has ended.
type fileNotes struct {
	pkgName   string // as declared in the file
	cgo       bool   // imports "C"
	generated bool
	comments  map[int]bool // lines on which a comment ends
}

// addFile indexes a file as if its package lived in dir. ok is false if it is no Go code.
func addFile(ix *codeindex.Decls, p string, src []byte, dir string) (notes fileNotes, ok bool) {
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, p, src, parser.ParseComments|parser.SkipObjectResolution)
	if f == nil || f.Name == nil {
		return notes, false
	}
	pkg := ix.PkgPath(dir)
	if isTest(p) && strings.HasSuffix(f.Name.Name, "_test") {
		pkg += "_test"
	}
	notes = fileNotes{pkgName: f.Name.Name, generated: ast.IsGenerated(f), comments: map[int]bool{}}
	for _, c := range f.Comments {
		notes.comments[fset.PositionFor(c.End(), false).Line] = true
	}
	for _, imp := range f.Imports {
		notes.cgo = notes.cgo || imp.Path.Value == `"C"`
	}
	b := &declBuilder{fset: fset, src: src, path: p, pkg: pkg, seen: map[string]int{}, imports: importNames(f)}
	for _, d := range f.Decls {
		b.add(d)
	}
	for _, d := range b.out {
		d.Exported = isExported(d.Sym)
		d.Public = d.Exported && !strings.Contains("/"+pkg+"/", "/internal/") && f.Name.Name != "main"
	}
	ix.Add(p, &codeindex.File{Pkg: pkg, Test: isTest(p), Decls: b.out})
	return notes, true
}

func isTest(path string) bool { return strings.HasSuffix(path, "_test.go") }

type declBuilder struct {
	fset      *token.FileSet
	src       []byte
	path, pkg string
	imports   map[string]string // path by the name in this file
	seen      map[string]int
	out       []*codeindex.Decl
}

func (b *declBuilder) add(d ast.Decl) {
	switch d := d.(type) {
	case *ast.FuncDecl:
		end := d.End()
		if d.Body != nil {
			end = d.Body.Pos()
		}
		sig := b.text(d.Type.Pos(), end) // Type.Pos is the "func" keyword
		if d.Recv != nil && len(d.Recv.List) > 0 {
			if recv := recvName(d.Recv.List[0].Type); recv != "" {
				b.emit(d.Name, analyzer.KindMethod, "("+recv+")."+d.Name.Name, recv+"."+d.Name.Name, sig, d.Doc, d)
				b.out[len(b.out)-1].Features, b.out[len(b.out)-1].Facts = features(d), b.funcFacts(d)
				return
			}
		}
		b.emit(d.Name, analyzer.KindFunc, d.Name.Name, d.Name.Name, sig, d.Doc, d)
		b.out[len(b.out)-1].Features, b.out[len(b.out)-1].Facts = features(d), b.funcFacts(d)
	case *ast.GenDecl:
		for _, s := range d.Specs {
			var node ast.Node = s
			var doc *ast.CommentGroup
			if !d.Lparen.IsValid() {
				node, doc = d, d.Doc
			}
			switch s := s.(type) {
			case *ast.TypeSpec:
				if s.Doc != nil {
					doc = s.Doc
				}
				b.emit(s.Name, analyzer.KindType, s.Name.Name, s.Name.Name, "type "+b.firstLine(s), doc, node)
				b.out[len(b.out)-1].Facts = b.typeFacts(s)
			case *ast.ValueSpec:
				if s.Doc != nil {
					doc = s.Doc
				}
				kind := analyzer.KindVar
				if d.Tok == token.CONST {
					kind = analyzer.KindConst
				}
				for _, n := range s.Names {
					b.emit(n, kind, n.Name, n.Name, d.Tok.String()+" "+b.firstLine(s), doc, node)
				}
			}
		}
	}
}

func (b *declBuilder) emit(name *ast.Ident, kind analyzer.Kind, local, display, sig string, doc *ast.CommentGroup, node ast.Node) {
	if name.Name == "_" || (name.Name == "init" && kind == analyzer.KindFunc) {
		b.seen[name.Name]++
		local = fmt.Sprintf("%s·%s·%d", name.Name, path.Base(b.path), b.seen[name.Name])
	}
	start := node.Pos()
	if doc != nil && doc.Pos() < start {
		start = doc.Pos()
	}
	np, sp, ep := b.fset.PositionFor(name.Pos(), false), b.fset.PositionFor(start, false), b.fset.PositionFor(node.End(), false)
	b.out = append(b.out, &codeindex.Decl{
		Sym: analyzer.Symbol{
			ID: analyzer.SymbolID(b.pkg + "." + local), Name: display, Pkg: b.pkg, Signature: sig, Kind: kind,
			Loc:  analyzer.Location{Path: b.path, Line: np.Line, Col: np.Column, StartLine: sp.Line, EndLine: ep.Line},
			Test: strings.HasSuffix(b.path, "_test.go"),
		},
		Start: sp.Offset, End: ep.Offset,
	})
}

// text is the source between two positions on one line.
func (b *declBuilder) text(from, to token.Pos) string {
	lo, hi := b.fset.PositionFor(from, false).Offset, b.fset.PositionFor(to, false).Offset
	if lo < 0 || hi > len(b.src) || lo >= hi {
		return ""
	}
	s := strings.Join(strings.Fields(string(b.src[lo:hi])), " ")
	return strings.NewReplacer("( ", "(", ", )", ")").Replace(s)
}

func (b *declBuilder) firstLine(n ast.Node) string {
	lo, hi := b.fset.PositionFor(n.Pos(), false).Offset, b.fset.PositionFor(n.End(), false).Offset
	if lo < 0 || hi > len(b.src) || lo >= hi {
		return ""
	}
	s, _, _ := strings.Cut(string(b.src[lo:hi]), "\n")
	return strings.TrimSpace(s)
}

// recvName is the receiver's type name without pointer and type parameters.
func recvName(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}
