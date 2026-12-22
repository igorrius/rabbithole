package codeindex

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Ident is a resolved identifier; columns are 1-based bytes, end is exclusive.
type Ident struct {
	Line, Col, End int
	Use            bool // not the declaration itself
	Target         analyzer.SymbolID
}

// Names answers definition and reference queries without the code.
type Names struct {
	Idents map[string][]Ident                        // by file, in source order
	Extra  map[analyzer.SymbolID]analyzer.Symbol     // locals, fields, interface methods, external symbols
	Refs   map[analyzer.SymbolID][]analyzer.Location // uses, declarations excluded
	// Aliases leads from a type alias to the type at the end of the chain.
	Aliases map[analyzer.SymbolID]analyzer.SymbolID
	Libs    map[string]string // library path to file
	// Impls leads from an interface to types, and from a method of one to methods.
	Impls map[analyzer.SymbolID][]analyzer.SymbolID
}

// NewNames returns an empty index of names.
func NewNames() *Names {
	return &Names{Idents: map[string][]Ident{}, Extra: map[analyzer.SymbolID]analyzer.Symbol{}, Refs: map[analyzer.SymbolID][]analyzer.Location{},
		Aliases: map[analyzer.SymbolID]analyzer.SymbolID{}, Libs: map[string]string{}, Impls: map[analyzer.SymbolID][]analyzer.SymbolID{}}
}

// identAt returns the identifier that contains or ends at the position.
func (ix *Index) identAt(path string, line, col int) (Ident, bool) {
	list := ix.Names.Idents[path]
	// The last identifier starting at or before the position.
	i := sort.Search(len(list), func(i int) bool {
		return list[i].Line > line || (list[i].Line == line && list[i].Col > col)
	}) - 1
	if i < 0 || list[i].Line != line || col > list[i].End {
		return Ident{}, false
	}
	return list[i], true
}

// Definition resolves the identifier that contains or ends at the position.
func (ix *Index) Definition(path string, line, col int) (analyzer.Symbol, bool) {
	id, ok := ix.identAt(path, line, col)
	if !ok {
		return analyzer.Symbol{}, false
	}
	return ix.Symbol(id.Target)
}

// Occurrences returns every place of the file that names the same thing.
func (ix *Index) Occurrences(path string, line, col int) []analyzer.Span {
	id, ok := ix.identAt(path, line, col)
	if !ok {
		return nil
	}
	var out []analyzer.Span
	for _, x := range ix.Names.Idents[path] {
		if x.Target == id.Target {
			out = append(out, analyzer.Span{Line: x.Line, Col: x.Col, End: x.End})
		}
	}
	return out
}

// References returns uses of a symbol, one per source line, ordered by place.
// Calls of a method through an interface count as its uses.
func (ix *Index) References(id analyzer.SymbolID, limit int) ([]analyzer.Location, int) {
	all := append([]analyzer.Location(nil), ix.Names.Refs[id]...)
	for _, e := range ix.In[id] {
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
func (ix *Index) Find(query string, limit int) []analyzer.Symbol {
	query = strings.ToLower(query)
	var out []analyzer.Symbol
	for _, d := range ix.Decls.Syms {
		if strings.Contains(strings.ToLower(d.Sym.Name), query) {
			out = append(out, d.Sym)
		}
	}
	SortMatches(out, query)
	return out[:min(limit, len(out))]
}

// SortMatches puts the closest matches of a search first, and production code.
func SortMatches(list []analyzer.Symbol, query string) {
	query = strings.ToLower(query)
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
	slices.SortFunc(list, func(x, y analyzer.Symbol) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(len(x.Name), len(y.Name)), cmp.Compare(x.ID, y.ID))
	})
}

// At returns the innermost declaration or handler around a line.
func (ix *Index) At(path string, line int) (analyzer.Symbol, bool) {
	list := ix.Decls.AtLine(path, line)
	if len(list) == 0 {
		return analyzer.Symbol{}, false
	}
	return list[0].Sym, true
}

// Mentions lists what lines of a file mention.
func (ix *Index) Mentions(path string, from, to int) []analyzer.Use {
	var out []analyzer.Use
	for _, id := range ix.Names.Idents[path] {
		if !id.Use || id.Line < from || id.Line > to {
			continue
		}
		if s, ok := ix.Symbol(id.Target); ok && s.Kind != analyzer.KindLocal && s.Kind != analyzer.KindPackage {
			out = append(out, analyzer.Use{Symbol: s, Line: id.Line})
		}
	}
	return out
}

// Functions lists the code of the repository that can run, by place.
func (ix *Index) Functions() []analyzer.Symbol {
	var out []analyzer.Symbol
	for _, d := range ix.Decls.Syms {
		switch d.Sym.Kind {
		case analyzer.KindFunc, analyzer.KindMethod, analyzer.KindHandler:
			out = append(out, d.Sym)
		}
	}
	slices.SortFunc(out, func(x, y analyzer.Symbol) int {
		return cmp.Or(cmp.Compare(x.Loc.Path, y.Loc.Path), cmp.Compare(x.Loc.Line, y.Loc.Line), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// Library returns the file behind a library path.
func (ix *Index) Library(path string) (string, bool) {
	file, ok := ix.Names.Libs[path]
	return file, ok
}
