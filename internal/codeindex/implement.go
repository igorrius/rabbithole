package codeindex

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Implement notes that a type implements an interface, or a method the one an
// interface asks for. It may be told more than once.
func (n *Names) Implement(iface, by analyzer.SymbolID) {
	if iface != by && !slices.Contains(n.Impls[iface], by) {
		n.Impls[iface] = append(n.Impls[iface], by)
	}
}

// Implementations returns what implements an interface or a method of one: production
// code first, then tests, then libraries.
func (ix *Index) Implementations(id analyzer.SymbolID) ([]analyzer.Symbol, error) {
	list := ix.Names.Impls[id]
	if real, ok := ix.Names.Aliases[id]; ok && len(list) == 0 {
		list = ix.Names.Impls[real]
	}
	out := make([]analyzer.Symbol, 0, len(list))
	for _, by := range list {
		if s, ok := ix.Symbol(by); ok {
			out = append(out, s)
		}
	}
	SortImplementations(out)
	return out, nil
}

// SortImplementations puts first what is most likely looked for.
func SortImplementations(list []analyzer.Symbol) {
	rank := func(s analyzer.Symbol) int {
		switch {
		case s.Loc.External:
			return 2
		case s.Test:
			return 1
		}
		return 0
	}
	slices.SortFunc(list, func(x, y analyzer.Symbol) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), strings.Compare(x.Loc.Path, y.Loc.Path), cmp.Compare(x.Loc.Line, y.Loc.Line), cmp.Compare(x.ID, y.ID))
	})
}

// Implemented lists the interfaces of a file and their methods that something
// implements, by place.
func (ix *Index) Implemented(path string) []analyzer.Implemented {
	ix.implOnce.Do(func() {
		ix.implemented = map[string][]analyzer.Symbol{}
		for _, id := range slices.Sorted(maps.Keys(ix.Names.Impls)) {
			if s, ok := ix.Symbol(id); ok && !s.Loc.External {
				ix.implemented[s.Loc.Path] = append(ix.implemented[s.Loc.Path], s)
			}
		}
		for _, list := range ix.implemented {
			slices.SortStableFunc(list, func(x, y analyzer.Symbol) int {
				return cmp.Or(cmp.Compare(x.Loc.Line, y.Loc.Line), cmp.Compare(x.Loc.Col, y.Loc.Col))
			})
		}
	})
	var out []analyzer.Implemented
	for _, s := range ix.implemented[path] {
		if by, err := ix.Implementations(s.ID); err == nil && len(by) > 0 {
			out = append(out, analyzer.Implemented{Symbol: s, By: by})
		}
	}
	return out
}
