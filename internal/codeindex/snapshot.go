package codeindex

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// snapshot is everything an index knows, in a form that is quick to
// write and read: strings are numbered, places in the code are plain numbers.
type snapshot struct {
	Status   analyzer.Status
	Strings  []string
	Mods     []int // dir, path
	Files    []fileSnapshot
	Syms     []int // file, declaration in it
	Extra    []symbolSnapshot
	Aliases  []int // alias, type behind it
	Libs     []int // library path, file
	Impls    []int // interface or method of one, what implements it
	Edges    []int // see edgeWidth
	TypeUses []int
	Entries  []analyzer.Entry
	Found    []int // see foundWidth
	Flows    []analyzer.Flow
}

type fileSnapshot struct {
	Path, Pkg int
	Test      bool
	Indexed   bool // has names in the navigation index, maybe zero of them
	Decls     []declSnapshot
	Idents    []int // see identWidth
}

type symbolSnapshot struct {
	ID, Name, Pkg, Sig, Kind int
	Path                     int
	Line, Col, Start, End    int
	Test, External           bool
}

type declSnapshot struct {
	Sym        symbolSnapshot
	Start, End int
	Features   []uint32
	Facts      []int // see factWidth
	Exported   bool
	Public     bool
}

const (
	identWidth = 4 // lines since the previous one, column, length*2 + (1 if a use), target
	edgeWidth  = 7 // from, to, kind, path, line, column, when
	foundWidth = 4 // kind, path, line, text
	factWidth  = 3 // kind, text, line
)

// Encode packs an index for later runs.
func (ix *Index) Encode() ([]byte, error) {
	s := snapshot{Status: ix.Status, Entries: ix.Entries, Flows: ix.Traced}
	numbers := map[string]int{}
	num := func(v string) int {
		n, ok := numbers[v]
		if !ok {
			n = len(s.Strings)
			numbers[v] = n
			s.Strings = append(s.Strings, v)
		}
		return n
	}
	symbol := func(x analyzer.Symbol) symbolSnapshot {
		return symbolSnapshot{ID: num(string(x.ID)), Name: num(x.Name), Pkg: num(x.Pkg), Sig: num(x.Signature), Kind: num(string(x.Kind)),
			Path: num(x.Loc.Path), Line: x.Loc.Line, Col: x.Loc.Col, Start: x.Loc.StartLine, End: x.Loc.EndLine, Test: x.Test, External: x.Loc.External}
	}
	edges := func(byFrom map[analyzer.SymbolID][]analyzer.Edge) []int {
		var out []int
		for _, from := range slices.Sorted(maps.Keys(byFrom)) {
			for _, e := range byFrom[from] {
				out = append(out, num(string(e.From)), num(string(e.To)), num(string(e.Kind)), num(e.Site.Path), e.Site.Line, e.Site.Col, num(e.When))
			}
		}
		return out
	}

	for _, m := range ix.Decls.Mods {
		s.Mods = append(s.Mods, num(m.Dir), num(m.Path))
	}
	places := map[*Decl][2]int{}
	for i, p := range slices.Sorted(maps.Keys(ix.Decls.Files)) {
		f := ix.Decls.Files[p]
		fs := fileSnapshot{Path: num(p), Pkg: num(f.Pkg), Test: f.Test}
		for j, d := range f.Decls {
			places[d] = [2]int{i, j}
			ds := declSnapshot{Sym: symbol(d.Sym), Start: d.Start, End: d.End, Features: d.Features, Exported: d.Exported, Public: d.Public}
			for _, f := range d.Facts {
				ds.Facts = append(ds.Facts, num(f.Kind), num(f.Text), f.Line)
			}
			fs.Decls = append(fs.Decls, ds)
		}
		idents, indexed := ix.Names.Idents[p]
		fs.Indexed = indexed
		line := 0
		for _, id := range idents {
			size := (id.End - id.Col) * 2
			if id.Use {
				size++
			}
			fs.Idents = append(fs.Idents, id.Line-line, id.Col, size, num(string(id.Target)))
			line = id.Line
		}
		s.Files = append(s.Files, fs)
	}
	for p := range ix.Names.Idents {
		if ix.Decls.Files[p] == nil {
			return nil, fmt.Errorf("%s is not indexed", p)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ix.Decls.Syms)) {
		at, ok := places[ix.Decls.Syms[id]]
		if !ok {
			return nil, fmt.Errorf("%s is declared in no file", id)
		}
		s.Syms = append(s.Syms, at[0], at[1])
	}
	for _, id := range slices.Sorted(maps.Keys(ix.Names.Extra)) {
		s.Extra = append(s.Extra, symbol(ix.Names.Extra[id]))
	}
	for _, id := range slices.Sorted(maps.Keys(ix.Names.Aliases)) {
		s.Aliases = append(s.Aliases, num(string(id)), num(string(ix.Names.Aliases[id])))
	}
	for _, p := range slices.Sorted(maps.Keys(ix.Names.Libs)) {
		s.Libs = append(s.Libs, num(p), num(ix.Names.Libs[p]))
	}
	for _, id := range slices.Sorted(maps.Keys(ix.Names.Impls)) {
		for _, by := range ix.Names.Impls[id] {
			s.Impls = append(s.Impls, num(string(id)), num(string(by)))
		}
	}
	for _, f := range ix.Found {
		s.Found = append(s.Found, num(f.Kind), num(f.Path), f.Line, num(f.Text))
	}
	s.Edges, s.TypeUses = edges(ix.Out), edges(ix.Types)

	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if err := gob.NewEncoder(zw).Encode(s); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode brings back what Encode packed.
func Decode(data []byte) (ix *Index, err error) {
	defer func() {
		if r := recover(); r != nil { // a number that points nowhere
			ix, err = nil, fmt.Errorf("damaged: %v", r)
		}
	}()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// The checksum is at the very end, so everything is read before anything is used.
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	var s snapshot
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&s); err != nil {
		return nil, err
	}
	if s.Status.Mode == "" {
		return nil, errors.New("no status")
	}

	str := func(n int) string { return s.Strings[n] }
	symbol := func(x symbolSnapshot) analyzer.Symbol {
		return analyzer.Symbol{ID: analyzer.SymbolID(str(x.ID)), Name: str(x.Name), Pkg: str(x.Pkg), Signature: str(x.Sig), Kind: analyzer.Kind(str(x.Kind)), Test: x.Test,
			Loc: analyzer.Location{Path: str(x.Path), Line: x.Line, Col: x.Col, StartLine: x.Start, EndLine: x.End, External: x.External}}
	}
	edges := func(v []int) []analyzer.Edge {
		out := make([]analyzer.Edge, 0, len(v)/edgeWidth)
		for e := range slices.Chunk(v, edgeWidth) {
			out = append(out, analyzer.Edge{From: analyzer.SymbolID(str(e[0])), To: analyzer.SymbolID(str(e[1])), Kind: analyzer.EdgeKind(str(e[2])),
				Site: analyzer.Location{Path: str(e[3]), Line: e[4], Col: e[5]}, When: str(e[6])})
		}
		return out
	}

	var mods []Module
	for m := range slices.Chunk(s.Mods, 2) {
		mods = append(mods, Module{Dir: str(m[0]), Path: str(m[1])})
	}
	ix = New(mods)
	nav := ix.Names
	for _, fs := range s.Files {
		f := &File{Pkg: str(fs.Pkg), Test: fs.Test}
		for _, d := range fs.Decls {
			x := &Decl{Sym: symbol(d.Sym), Start: d.Start, End: d.End, Features: d.Features, Exported: d.Exported, Public: d.Public}
			for v := range slices.Chunk(d.Facts, factWidth) {
				x.Facts = append(x.Facts, Fact{Kind: str(v[0]), Text: str(v[1]), Line: v[2]})
			}
			f.Decls = append(f.Decls, x)
		}
		p := str(fs.Path)
		ix.Decls.Files[p] = f
		if !fs.Indexed {
			continue
		}
		list := make([]Ident, 0, len(fs.Idents)/identWidth)
		line := 0
		for v := range slices.Chunk(fs.Idents, identWidth) {
			line += v[0]
			id := Ident{Line: line, Col: v[1], End: v[1] + v[2]/2, Use: v[2]%2 == 1, Target: analyzer.SymbolID(str(v[3]))}
			list = append(list, id)
			if id.Use {
				nav.Refs[id.Target] = append(nav.Refs[id.Target], analyzer.Location{Path: p, Line: id.Line, Col: id.Col})
			}
		}
		nav.Idents[p] = list
	}
	for v := range slices.Chunk(s.Syms, 2) {
		d := ix.Decls.Files[str(s.Files[v[0]].Path)].Decls[v[1]]
		ix.Decls.Syms[d.Sym.ID] = d
	}
	for _, x := range s.Extra {
		nav.Extra[analyzer.SymbolID(str(x.ID))] = symbol(x)
	}
	for v := range slices.Chunk(s.Aliases, 2) {
		nav.Aliases[analyzer.SymbolID(str(v[0]))] = analyzer.SymbolID(str(v[1]))
	}
	for v := range slices.Chunk(s.Libs, 2) {
		nav.Libs[str(v[0])] = str(v[1])
	}
	for v := range slices.Chunk(s.Impls, 2) {
		id := analyzer.SymbolID(str(v[0]))
		nav.Impls[id] = append(nav.Impls[id], analyzer.SymbolID(str(v[1])))
	}
	ix.Seal(edges(s.Edges), edges(s.TypeUses))
	for v := range slices.Chunk(s.Found, foundWidth) {
		ix.Found = append(ix.Found, Found{Kind: str(v[0]), Path: str(v[1]), Line: v[2], Text: str(v[3])})
	}
	ix.Entries, ix.Status, ix.Traced = s.Entries, s.Status, s.Flows
	for i := range ix.Traced {
		if ix.Traced[i].Checks == nil {
			ix.Traced[i].Checks = []analyzer.Check{}
		}
	}
	if ix.Status.Problems == nil {
		ix.Status.Problems = []analyzer.Problem{} // gob does not keep empty lists
	}
	return ix, nil
}
