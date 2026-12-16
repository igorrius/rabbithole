package goanalyzer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// module is a Go module inside the repository; dir is repo-relative ("." for the root).
type module struct{ dir, path string }

// decl is a declaration with its byte span, doc comment included.
type decl struct {
	sym        analyzer.Symbol
	start, end int
	features   featureSet // of functions, see similar.go
	facts      []fact     // see contract.go
}

type fileIndex struct {
	pkgPath string
	pkgName string  // as declared in the file
	cgo     bool    // imports "C"
	decls   []*decl // in source order; registered literals follow
}

// index holds the declarations of one commit, built from syntax only.
type index struct {
	mods  []module // deepest first
	files map[string]*fileIndex
	syms  map[analyzer.SymbolID]*decl
	notes map[string]fileNotes // by file; only needed until the markers are found
}

// fileNotes is what the comments of a file say about its code.
type fileNotes struct {
	generated bool
	comments  map[int]bool // lines on which a comment ends
}

func newIndex(mods []module) *index {
	mods = append([]module(nil), mods...)
	sort.SliceStable(mods, func(i, j int) bool { return len(mods[i].dir) > len(mods[j].dir) })
	return &index{mods: mods, files: map[string]*fileIndex{}, syms: map[analyzer.SymbolID]*decl{}}
}

// pkgPath is the import path of the package in repo-relative dir. Without a
// module the directory itself is used.
func (ix *index) pkgPath(dir string) string {
	for _, m := range ix.mods {
		if m.dir == "." {
			return path.Join(m.path, dir)
		}
		if dir == m.dir || strings.HasPrefix(dir, m.dir+"/") {
			return path.Join(m.path, strings.TrimPrefix(dir, m.dir))
		}
	}
	return dir
}

// addFile indexes a file under its own directory's package.
func (ix *index) addFile(p string, src []byte) { ix.addFileAs(p, src, path.Dir(p)) }

// addFileAs indexes a file as if its package lived in dir.
func (ix *index) addFileAs(p string, src []byte, dir string) {
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, p, src, parser.ParseComments|parser.SkipObjectResolution)
	if f == nil || f.Name == nil {
		return
	}
	pkg := ix.pkgPath(dir)
	if strings.HasSuffix(p, "_test.go") && strings.HasSuffix(f.Name.Name, "_test") {
		pkg += "_test"
	}
	notes := fileNotes{generated: ast.IsGenerated(f), comments: map[int]bool{}}
	for _, c := range f.Comments {
		notes.comments[fset.PositionFor(c.End(), false).Line] = true
	}
	if ix.notes == nil {
		ix.notes = map[string]fileNotes{}
	}
	ix.notes[p] = notes
	b := &declBuilder{fset: fset, src: src, path: p, pkg: pkg, seen: map[string]int{}, imports: importNames(f)}
	for _, d := range f.Decls {
		b.add(d)
	}
	fi := &fileIndex{pkgPath: pkg, pkgName: f.Name.Name, decls: b.out}
	for _, imp := range f.Imports {
		fi.cgo = fi.cgo || imp.Path.Value == `"C"`
	}
	ix.files[p] = fi
	for _, d := range b.out {
		// The same name may be declared once per build configuration; the first file wins.
		if _, dup := ix.syms[d.sym.ID]; !dup {
			ix.syms[d.sym.ID] = d
		}
	}
}

// enclosing returns the innermost declaration around a byte offset.
func (ix *index) enclosing(p string, off int) *decl {
	f := ix.files[p]
	if f == nil {
		return nil
	}
	var best *decl
	for _, d := range f.decls {
		if d.start <= off && off < d.end && (best == nil || d.end-d.start < best.end-best.start) {
			best = d
		}
	}
	return best
}

// prefer makes IDs point to declarations in the given files. A name declared once
// per platform then means the one that was type-checked.
func (ix *index) prefer(files map[string]bool) {
	for p := range files {
		if f := ix.files[p]; f != nil {
			for _, d := range f.decls {
				if !files[ix.syms[d.sym.ID].sym.Loc.Path] {
					ix.syms[d.sym.ID] = d
				}
			}
		}
	}
}

// in returns the declaration of id in a particular file.
func (ix *index) in(p string, id analyzer.SymbolID) *decl {
	if f := ix.files[p]; f != nil {
		for _, d := range f.decls {
			if d.sym.ID == id {
				return d
			}
		}
	}
	return nil
}

// handlerAt returns the innermost handler literal that covers all lines from..to.
func (ix *index) handlerAt(p string, from, to int) *decl {
	f := ix.files[p]
	if f == nil {
		return nil
	}
	var best *decl
	for _, d := range f.decls {
		if d.sym.Kind == analyzer.KindHandler && d.sym.Loc.StartLine <= from && to <= d.sym.Loc.EndLine && (best == nil || d.end-d.start < best.end-best.start) {
			best = d
		}
	}
	return best
}

// atLine returns what a change of the line changes: the innermost handler, or
// the declarations that cover the line.
func (ix *index) atLine(p string, line int) []*decl {
	if h := ix.handlerAt(p, line, line); h != nil {
		return []*decl{h}
	}
	f := ix.files[p]
	if f == nil {
		return nil
	}
	var out []*decl
	for _, d := range f.decls {
		if d.sym.Loc.StartLine <= line && line <= d.sym.Loc.EndLine {
			out = append(out, d)
		}
	}
	return out
}

type declBuilder struct {
	fset      *token.FileSet
	src       []byte
	path, pkg string
	imports   map[string]string // path by the name in this file
	seen      map[string]int
	out       []*decl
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
				b.out[len(b.out)-1].features, b.out[len(b.out)-1].facts = features(d), b.funcFacts(d)
				return
			}
		}
		b.emit(d.Name, analyzer.KindFunc, d.Name.Name, d.Name.Name, sig, d.Doc, d)
		b.out[len(b.out)-1].features, b.out[len(b.out)-1].facts = features(d), b.funcFacts(d)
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
				b.out[len(b.out)-1].facts = b.typeFacts(s)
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
	b.out = append(b.out, &decl{
		sym: analyzer.Symbol{
			ID: analyzer.SymbolID(b.pkg + "." + local), Name: display, Pkg: b.pkg, Signature: sig, Kind: kind,
			Loc:  analyzer.Location{Path: b.path, Line: np.Line, Col: np.Column, StartLine: sp.Line, EndLine: ep.Line},
			Test: strings.HasSuffix(b.path, "_test.go"),
		},
		start: sp.Offset, end: ep.Offset,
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
