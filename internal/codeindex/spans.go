package codeindex

import (
	"cmp"
	"slices"
	"sort"
)

// spans finds the declarations around a place without looking at all of a file:
// generated ones have tens of thousands.
type spans struct {
	n    int   // of declarations it was made from
	at   []int // declarations by where they begin
	from []int
	to   []int // the furthest end of these and all before
}

func newSpans(decls []*Decl, span func(*Decl) (from, to int)) *spans {
	s := &spans{n: len(decls), at: make([]int, len(decls)), from: make([]int, len(decls)), to: make([]int, len(decls))}
	for i := range decls {
		s.at[i] = i
	}
	start := func(i int) int { from, _ := span(decls[i]); return from }
	slices.SortStableFunc(s.at, func(a, b int) int { return cmp.Compare(start(a), start(b)) })
	furthest := 0
	for i, d := range s.at {
		from, to := span(decls[d])
		furthest = max(furthest, to)
		s.from[i], s.to[i] = from, furthest
	}
	return s
}

// around calls do with the number of every declaration that has begun at a place and may
// not have ended, the last one first.
func (s *spans) around(place int, do func(i int)) {
	for i := sort.SearchInts(s.from, place+1) - 1; i >= 0 && s.to[i] > place; i-- {
		do(s.at[i])
	}
}

// byOffset and byLine are made when they are asked for first, and again after a
// declaration was added.
func (f *File) byOffset() *spans {
	s := f.offsets.Load()
	if s == nil || s.n != len(f.Decls) {
		s = newSpans(f.Decls, func(d *Decl) (int, int) { return d.Start, d.End })
		f.offsets.Store(s)
	}
	return s
}

func (f *File) byLine() *spans {
	s := f.lines.Load()
	if s == nil || s.n != len(f.Decls) {
		s = newSpans(f.Decls, func(d *Decl) (int, int) { return d.Sym.Loc.StartLine, d.Sym.Loc.EndLine + 1 })
		f.lines.Store(s)
	}
	return s
}
