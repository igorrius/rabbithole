// Package codeindex holds what a language has read of one commit: declarations,
// names, the edges between them, entry points and findings. All of it is plain data
// that says nothing about the language it comes from. The package answers every
// question that needs no more than that, so a new language gets the answers for free,
// and it packs an index for later runs.
package codeindex

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Index of a commit. A language fills it, Seal completes it; afterwards it does not
// change, and its methods are safe for concurrent use.
type Index struct {
	Decls *Decls
	Names *Names
	// Out, In and Types are set by Seal.
	Out, In map[analyzer.SymbolID][]analyzer.Edge
	// Types are edges between types: control does not flow through declarations.
	Types   map[analyzer.SymbolID][]analyzer.Edge
	Entries []analyzer.Entry
	Found   []Found // in the whole commit, not only in a change
	Status  analyzer.Status
	Traced  []analyzer.Flow // see Flows

	likeOnce sync.Once
	like     *likeness // see likeness

	entryOnce sync.Once
	isEntry   map[analyzer.SymbolID]bool // see Effects

	implOnce    sync.Once
	implemented map[string][]analyzer.Symbol // by file, see Implemented

	namesOnce sync.Once
	names     map[string][]analyzer.SymbolID // see byName
}

// New returns an empty index. Packages are named after the modules they are in.
func New(mods []Module) *Index { return &Index{Decls: NewDecls(mods), Names: NewNames()} }

// Seal adds the edges.
func (ix *Index) Seal(edges, types []analyzer.Edge) {
	ix.Out, ix.In = byEnds(edges)
	ix.Types, _ = byEnds(types)
}

// Symbol returns a declaration by ID.
func (ix *Index) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool) {
	s, ok := ix.Names.Extra[id]
	if d := ix.Decls.Syms[id]; d != nil {
		s, ok = d.Sym, true
	}
	s.AliasOf = ix.Names.Aliases[id]
	return s, ok
}

// Callees returns outgoing edges in source order.
func (ix *Index) Callees(id analyzer.SymbolID) []analyzer.Edge { return ix.Out[id] }

// TypeUses returns the types a type declaration mentions, in source order.
func (ix *Index) TypeUses(id analyzer.SymbolID) []analyzer.Edge { return ix.Types[id] }

// Callers returns incoming edges ordered by call site.
func (ix *Index) Callers(id analyzer.SymbolID) []analyzer.Edge { return ix.In[id] }

// byEnds groups edges by where they start and by where they lead, both in source order.
func byEnds(edges []analyzer.Edge) (from, to map[analyzer.SymbolID][]analyzer.Edge) {
	slices.SortFunc(edges, func(a, b analyzer.Edge) int {
		return cmp.Or(cmp.Compare(a.Site.Path, b.Site.Path), cmp.Compare(a.Site.Line, b.Site.Line), cmp.Compare(a.Site.Col, b.Site.Col),
			cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.From, b.From))
	})
	from, to = map[analyzer.SymbolID][]analyzer.Edge{}, map[analyzer.SymbolID][]analyzer.Edge{}
	for _, e := range edges {
		from[e.From] = append(from[e.From], e)
		to[e.To] = append(to[e.To], e)
	}
	return from, to
}

// EntryPoints returns entry points ordered by place.
func (ix *Index) EntryPoints() []analyzer.Entry { return ix.Entries }

// Found is what a detector has found.
type Found struct {
	Kind, Path string
	Line       int
	Text       string
}

// Implements lists the types of a file that implement interfaces everyone knows.
func (ix *Index) Implements(path string) []analyzer.Implements {
	out := []analyzer.Implements{}
	f := ix.Decls.Files[path]
	if f == nil {
		return out
	}
	for _, d := range f.Decls {
		for _, x := range d.FactsOf(FactStandard) {
			name, methods, _ := strings.Cut(x.Text, "\n")
			out = append(out, analyzer.Implements{Line: d.Sym.Loc.Line, Type: d.Sym.Name, Interface: name, Methods: methods})
		}
	}
	return out
}
