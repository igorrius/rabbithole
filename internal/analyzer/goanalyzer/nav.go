package goanalyzer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// ident is a resolved identifier; columns are 1-based bytes, end is exclusive.
type ident struct {
	line, col, end int
	use            bool // not the declaration itself
	target         analyzer.SymbolID
}

// navIndex answers definition and reference queries after the packages are gone.
type navIndex struct {
	idents map[string][]ident                        // by file, in source order
	extra  map[analyzer.SymbolID]analyzer.Symbol     // locals, fields, interface methods, external symbols
	refs   map[analyzer.SymbolID][]analyzer.Location // uses, declarations excluded
	// aliases leads from a type alias to the type at the end of the chain.
	aliases map[analyzer.SymbolID]analyzer.SymbolID
	libs    map[string]string // library path to file
}

func newNavIndex() *navIndex {
	return &navIndex{idents: map[string][]ident{}, extra: map[analyzer.SymbolID]analyzer.Symbol{}, refs: map[analyzer.SymbolID][]analyzer.Location{},
		aliases: map[analyzer.SymbolID]analyzer.SymbolID{}, libs: map[string]string{}}
}

func (a *Analyzer) indexNames(pkgs []*packages.Package) {
	dirs := libraryDirs(pkgs)
	for _, p := range pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, f := range p.Syntax {
			file, _ := a.position(p.Fset, f.Package)
			if file == "" {
				continue
			}
			if _, done := a.nav.idents[file]; done {
				continue // the same file in a test variant
			}
			list := []ident{}
			ast.Inspect(f, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				obj, use := p.TypesInfo.Uses[id], true
				if obj == nil {
					obj, use = p.TypesInfo.Defs[id], false
				}
				if obj == nil {
					return true
				}
				target := a.target(p, obj, dirs)
				if real := aliased(obj); real != nil {
					if to := a.target(p, real, dirs); to != target {
						a.nav.aliases[target] = to
					}
				}
				pos := p.Fset.PositionFor(id.Pos(), false)
				list = append(list, ident{line: pos.Line, col: pos.Column, end: pos.Column + len(id.Name), use: use, target: target})
				if use {
					a.nav.refs[target] = append(a.nav.refs[target], analyzer.Location{Path: file, Line: pos.Line, Col: pos.Column})
				}
				return true
			})
			sort.SliceStable(list, func(i, j int) bool {
				if list[i].line != list[j].line {
					return list[i].line < list[j].line
				}
				return list[i].col < list[j].col
			})
			a.nav.idents[file] = list
		}
	}
}

// target returns the ID of an object, recording symbols the declaration index does not have.
func (a *Analyzer) target(p *packages.Package, obj types.Object, dirs map[string]string) analyzer.SymbolID {
	switch o := obj.(type) {
	case *types.Func:
		obj = o.Origin()
	case *types.Var:
		obj = o.Origin()
	}
	qualifier := func(q *types.Package) string { return q.Name() }
	file, pos := a.position(p.Fset, obj.Pos())
	if file == "" {
		if d := a.declNamed(obj); d != nil {
			return d.sym.ID
		}
		id := analyzer.SymbolID(obj.Name())
		if v, ok := obj.(*types.Var); ok && v.IsField() {
			at := p.Fset.Position(obj.Pos()) // a type of the package may have the same name
			id = analyzer.SymbolID(fmt.Sprintf("%s:%d:%s", at.Filename, at.Line, obj.Name()))
		} else if f, ok := obj.(*types.Func); ok {
			id = analyzer.SymbolID(f.FullName())
		} else if obj.Pkg() != nil {
			id = analyzer.SymbolID(obj.Pkg().Path() + "." + obj.Name())
		}
		if _, ok := a.nav.extra[id]; !ok {
			s := analyzer.Symbol{ID: id, Name: obj.Name(), Signature: types.ObjectString(obj, qualifier), Kind: kindOf(obj), Loc: analyzer.Location{External: true}}
			if obj.Pkg() != nil {
				s.Pkg = obj.Pkg().Path()
			}
			if dir, ok := dirs[filepath.Dir(pos.Filename)]; ok && pos.IsValid() {
				s.Loc.Path = analyzer.LibraryPrefix + dir + "/" + filepath.Base(pos.Filename)
				s.Loc.Line, s.Loc.Col, s.Loc.StartLine, s.Loc.EndLine = pos.Line, pos.Column, pos.Line, pos.Line
				a.nav.libs[s.Loc.Path] = pos.Filename
			}
			a.nav.extra[id] = s
		}
		return id
	}
	if d := a.ix.named(file, pos.Line, pos.Column); d != nil {
		return d.sym.ID
	}
	id := analyzer.SymbolID(fmt.Sprintf("%s:%d:%s", file, pos.Line, obj.Name()))
	if _, ok := a.nav.extra[id]; !ok {
		s := analyzer.Symbol{ID: id, Name: obj.Name(), Signature: types.ObjectString(obj, qualifier), Kind: kindOf(obj),
			Loc: analyzer.Location{Path: file, Line: pos.Line, Col: pos.Column, StartLine: pos.Line, EndLine: pos.Line}}
		if f := a.ix.files[file]; f != nil {
			s.Pkg = f.pkgPath
		}
		if o, ok := obj.(*types.PkgName); ok {
			s.Pkg, s.Signature = o.Imported().Path(), fmt.Sprintf("import %q", o.Imported().Path())
			if o.Name() != o.Imported().Name() {
				s.Signature = fmt.Sprintf("import %s %q", o.Name(), o.Imported().Path())
			}
		}
		a.nav.extra[id] = s
	}
	return id
}

// aliased returns the named type behind a type alias, or nil.
func aliased(obj types.Object) types.Object {
	tn, ok := obj.(*types.TypeName)
	if !ok || !tn.IsAlias() {
		return nil
	}
	switch t := types.Unalias(tn.Type()).(type) {
	case *types.Named:
		return t.Origin().Obj()
	case *types.Basic:
		return types.Universe.Lookup(t.Name()) // nil for unsafe.Pointer
	}
	return nil
}

// named returns the declaration whose name is at the given position.
func (ix *index) named(file string, line, col int) *decl {
	f := ix.files[file]
	if f == nil {
		return nil
	}
	i := sort.Search(len(f.decls), func(i int) bool {
		d := f.decls[i]
		return d.sym.Kind == analyzer.KindHandler || d.sym.Loc.Line > line || (d.sym.Loc.Line == line && d.sym.Loc.Col >= col)
	})
	if i < len(f.decls) && f.decls[i].sym.Kind != analyzer.KindHandler && f.decls[i].sym.Loc.Line == line && f.decls[i].sym.Loc.Col == col {
		return f.decls[i]
	}
	return nil
}

func kindOf(obj types.Object) analyzer.Kind {
	global := obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope()
	switch o := obj.(type) {
	case *types.PkgName:
		return analyzer.KindPackage
	case *types.Func:
		if o.Signature().Recv() != nil {
			return analyzer.KindMethod
		}
		return analyzer.KindFunc
	case *types.Var:
		if o.IsField() {
			return analyzer.KindField
		}
		if global {
			return analyzer.KindVar
		}
	case *types.Const:
		if global {
			return analyzer.KindConst
		}
	case *types.TypeName:
		if global {
			return analyzer.KindType
		}
	}
	return analyzer.KindLocal
}

// identAt returns the identifier that contains or ends at the position.
func (a *Analyzer) identAt(path string, line, col int) (ident, bool) {
	list := a.nav.idents[path]
	// The last identifier starting at or before the position.
	i := sort.Search(len(list), func(i int) bool {
		return list[i].line > line || (list[i].line == line && list[i].col > col)
	}) - 1
	if i < 0 || list[i].line != line || col > list[i].end {
		return ident{}, false
	}
	return list[i], true
}

// Definition resolves the identifier that contains or ends at the position.
func (a *Analyzer) Definition(path string, line, col int) (analyzer.Symbol, bool) {
	id, ok := a.identAt(path, line, col)
	if !ok {
		return analyzer.Symbol{}, false
	}
	return a.Symbol(id.target)
}

// Occurrences returns every place of the file that names the same thing.
func (a *Analyzer) Occurrences(path string, line, col int) []analyzer.Span {
	id, ok := a.identAt(path, line, col)
	if !ok {
		return nil
	}
	var out []analyzer.Span
	for _, x := range a.nav.idents[path] {
		if x.target == id.target {
			out = append(out, analyzer.Span{Line: x.line, Col: x.col, End: x.end})
		}
	}
	return out
}

// References returns uses of a symbol, one per source line, ordered by place.
// Calls of a method through an interface count as its uses.
func (a *Analyzer) References(id analyzer.SymbolID, limit int) ([]analyzer.Location, int) {
	all := append([]analyzer.Location(nil), a.nav.refs[id]...)
	for _, e := range a.callers[id] {
		if e.Kind == analyzer.EdgeDynamic {
			all = append(all, e.Site)
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Path != all[j].Path {
			return all[i].Path < all[j].Path
		}
		return all[i].Line < all[j].Line
	})
	var out []analyzer.Location
	total := 0
	for i, l := range all {
		if i > 0 && l.Path == all[i-1].Path && l.Line == all[i-1].Line {
			continue
		}
		total++
		if len(out) < limit {
			out = append(out, l)
		}
	}
	return out, total
}

// Find looks for declarations by a part of their name.
func (a *Analyzer) Find(query string, limit int) []analyzer.Symbol {
	query = strings.ToLower(query)
	var out []analyzer.Symbol
	for _, d := range a.ix.syms {
		if strings.Contains(strings.ToLower(d.sym.Name), query) {
			out = append(out, d.sym)
		}
	}
	rank := func(s analyzer.Symbol) int {
		r := 2
		switch last := strings.ToLower(s.Name[strings.LastIndex(s.Name, ".")+1:]); {
		case last == query:
			r = 0
		case strings.HasPrefix(last, query):
			r = 1
		}
		if s.Test {
			r += 3
		}
		return r
	}
	slices.SortFunc(out, func(x, y analyzer.Symbol) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(len(x.Name), len(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	return out[:min(limit, len(out))]
}

// At returns the innermost declaration or handler around a line.
func (a *Analyzer) At(path string, line int) (analyzer.Symbol, bool) {
	list := a.ix.atLine(path, line)
	if len(list) == 0 {
		return analyzer.Symbol{}, false
	}
	return list[0].sym, true
}

// Mentions lists what lines of a file mention.
func (a *Analyzer) Mentions(path string, from, to int) []analyzer.Use {
	var out []analyzer.Use
	for _, id := range a.nav.idents[path] {
		if !id.use || id.line < from || id.line > to {
			continue
		}
		if s, ok := a.Symbol(id.target); ok && s.Kind != analyzer.KindLocal && s.Kind != analyzer.KindPackage {
			out = append(out, analyzer.Use{Symbol: s, Line: id.line})
		}
	}
	return out
}

// Functions lists the code of the repository that can run, by place.
func (a *Analyzer) Functions() []analyzer.Symbol {
	var out []analyzer.Symbol
	for _, d := range a.ix.syms {
		switch d.sym.Kind {
		case analyzer.KindFunc, analyzer.KindMethod, analyzer.KindHandler:
			out = append(out, d.sym)
		}
	}
	slices.SortFunc(out, func(x, y analyzer.Symbol) int {
		return cmp.Or(cmp.Compare(x.Loc.Path, y.Loc.Path), cmp.Compare(x.Loc.Line, y.Loc.Line), cmp.Compare(x.ID, y.ID))
	})
	return out
}
