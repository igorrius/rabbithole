package goanalyzer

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

// snapshot is everything a loaded Analyzer knows, in a form that is quick to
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
	Edges    []int // see edgeWidth
	TypeUses []int
	Entries  []analyzer.Entry
	Found    []int // see foundWidth
}

type fileSnapshot struct {
	Path, Pkg, Name int
	CGO             bool
	Indexed         bool // has names in the navigation index, maybe zero of them
	Decls           []declSnapshot
	Idents          []int // see identWidth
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
}

const (
	identWidth = 4 // lines since the previous one, column, length*2 + (1 if a use), target
	edgeWidth  = 7 // from, to, kind, path, line, column, when
	foundWidth = 4 // kind, path, line, text
	factWidth  = 3 // kind, text, line
)

// encode packs the results of Load.
func (a *Analyzer) encode(st analyzer.Status) ([]byte, error) {
	s := snapshot{Status: st, Entries: a.entries}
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

	for _, m := range a.ix.mods {
		s.Mods = append(s.Mods, num(m.dir), num(m.path))
	}
	places := map[*decl][2]int{}
	for i, p := range slices.Sorted(maps.Keys(a.ix.files)) {
		f := a.ix.files[p]
		fs := fileSnapshot{Path: num(p), Pkg: num(f.pkgPath), Name: num(f.pkgName), CGO: f.cgo}
		for j, d := range f.decls {
			places[d] = [2]int{i, j}
			ds := declSnapshot{Sym: symbol(d.sym), Start: d.start, End: d.end, Features: d.features}
			for _, f := range d.facts {
				ds.Facts = append(ds.Facts, num(f.kind), num(f.text), f.line)
			}
			fs.Decls = append(fs.Decls, ds)
		}
		idents, indexed := a.nav.idents[p]
		fs.Indexed = indexed
		line := 0
		for _, id := range idents {
			size := (id.end - id.col) * 2
			if id.use {
				size++
			}
			fs.Idents = append(fs.Idents, id.line-line, id.col, size, num(string(id.target)))
			line = id.line
		}
		s.Files = append(s.Files, fs)
	}
	for p := range a.nav.idents {
		if a.ix.files[p] == nil {
			return nil, fmt.Errorf("%s is not indexed", p)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(a.ix.syms)) {
		at, ok := places[a.ix.syms[id]]
		if !ok {
			return nil, fmt.Errorf("%s is declared in no file", id)
		}
		s.Syms = append(s.Syms, at[0], at[1])
	}
	for _, id := range slices.Sorted(maps.Keys(a.nav.extra)) {
		s.Extra = append(s.Extra, symbol(a.nav.extra[id]))
	}
	for _, id := range slices.Sorted(maps.Keys(a.nav.aliases)) {
		s.Aliases = append(s.Aliases, num(string(id)), num(string(a.nav.aliases[id])))
	}
	for _, p := range slices.Sorted(maps.Keys(a.nav.libs)) {
		s.Libs = append(s.Libs, num(p), num(a.nav.libs[p]))
	}
	for _, f := range a.found {
		s.Found = append(s.Found, num(f.kind), num(f.path), f.line, num(f.text))
	}
	s.Edges, s.TypeUses = edges(a.callees), edges(a.typeUses)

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

// restore brings back what encode packed. The analyzer stays as it was on error.
func (a *Analyzer) restore(data []byte) (st analyzer.Status, err error) {
	defer func() {
		if r := recover(); r != nil { // a number that points nowhere
			err = fmt.Errorf("damaged: %v", r)
		}
	}()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return st, err
	}
	// The checksum is at the very end, so everything is read before anything is used.
	raw, err := io.ReadAll(zr)
	if err != nil {
		return st, err
	}
	var s snapshot
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&s); err != nil {
		return st, err
	}
	if s.Status.Mode == "" {
		return st, errors.New("no status")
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

	var mods []module
	for m := range slices.Chunk(s.Mods, 2) {
		mods = append(mods, module{dir: str(m[0]), path: str(m[1])})
	}
	ix, nav := newIndex(mods), newNavIndex()
	for _, fs := range s.Files {
		f := &fileIndex{pkgPath: str(fs.Pkg), pkgName: str(fs.Name), cgo: fs.CGO}
		for _, d := range fs.Decls {
			x := &decl{sym: symbol(d.Sym), start: d.Start, end: d.End, features: d.Features}
			for v := range slices.Chunk(d.Facts, factWidth) {
				x.facts = append(x.facts, fact{kind: str(v[0]), text: str(v[1]), line: v[2]})
			}
			f.decls = append(f.decls, x)
		}
		p := str(fs.Path)
		ix.files[p] = f
		if !fs.Indexed {
			continue
		}
		list := make([]ident, 0, len(fs.Idents)/identWidth)
		line := 0
		for v := range slices.Chunk(fs.Idents, identWidth) {
			line += v[0]
			id := ident{line: line, col: v[1], end: v[1] + v[2]/2, use: v[2]%2 == 1, target: analyzer.SymbolID(str(v[3]))}
			list = append(list, id)
			if id.use {
				nav.refs[id.target] = append(nav.refs[id.target], analyzer.Location{Path: p, Line: id.line, Col: id.col})
			}
		}
		nav.idents[p] = list
	}
	for v := range slices.Chunk(s.Syms, 2) {
		d := ix.files[str(s.Files[v[0]].Path)].decls[v[1]]
		ix.syms[d.sym.ID] = d
	}
	for _, x := range s.Extra {
		nav.extra[analyzer.SymbolID(str(x.ID))] = symbol(x)
	}
	for v := range slices.Chunk(s.Aliases, 2) {
		nav.aliases[analyzer.SymbolID(str(v[0]))] = analyzer.SymbolID(str(v[1]))
	}
	for v := range slices.Chunk(s.Libs, 2) {
		nav.libs[str(v[0])] = str(v[1])
	}
	callees, callers := byEnds(edges(s.Edges))
	typeUses, _ := byEnds(edges(s.TypeUses))

	var marks []found
	for v := range slices.Chunk(s.Found, foundWidth) {
		marks = append(marks, found{kind: str(v[0]), path: str(v[1]), line: v[2], text: str(v[3])})
	}

	if s.Status.Problems == nil {
		s.Status.Problems = []analyzer.Problem{} // gob does not keep empty lists
	}
	a.ix, a.nav, a.entries, a.found = ix, nav, s.Entries, marks
	a.callees, a.callers, a.typeUses = callees, callers, typeUses
	return s.Status, nil
}
