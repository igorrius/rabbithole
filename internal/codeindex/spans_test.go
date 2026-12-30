package codeindex

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// What is found around a place must not depend on how it is looked for.
func TestDeclarationsAroundAPlace(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		var list []*Decl
		for i := range r.IntN(12) {
			from := 1 + r.IntN(20)
			d := decl("a.x", "p", fmt.Sprint(i), from, from+r.IntN(8))
			if r.IntN(3) == 0 {
				d.Sym.Kind = analyzer.KindHandler
			}
			list = append(list, d)
		}
		ix := NewDecls(nil)
		f := &File{Decls: list}
		ix.Add("a.x", f)
		ix.Enclosing("a.x", 1) // before one more is added
		if len(list) > 0 {
			f.Decls = append(f.Decls, decl("a.x", "p", "late", 3, 30))
		}
		smallest := func(fits func(*Decl) bool) *Decl {
			var best *Decl
			for _, d := range f.Decls {
				if fits(d) && (best == nil || d.End-d.Start < best.End-best.Start) {
					best = d
				}
			}
			return best
		}
		for line := range 32 {
			if got, want := ix.Enclosing("a.x", line*100+50), smallest(func(d *Decl) bool { return d.Start <= line*100+50 && line*100+50 < d.End }); got != want {
				t.Fatalf("around %d: %v, not %v", line, got, want)
			}
			handler := smallest(func(d *Decl) bool {
				return d.Sym.Kind == analyzer.KindHandler && d.Sym.Loc.StartLine <= line && line+1 <= d.Sym.Loc.EndLine
			})
			if got := ix.HandlerAt("a.x", line, line+1); got != handler {
				t.Fatalf("handler at %d: %v, not %v", line, got, handler)
			}
			if ix.HandlerAt("a.x", line, line) != nil {
				continue
			}
			var want []*Decl
			for _, d := range f.Decls {
				if d.Sym.Loc.StartLine <= line && line <= d.Sym.Loc.EndLine {
					want = slices.DeleteFunc(want, func(o *Decl) bool { return o.holds(d) })
					want = append(want, d)
				}
			}
			if got := ix.AtLine("a.x", line); !slices.Equal(got, want) {
				t.Fatalf("at line %d: %v, not %v", line, got, want)
			}
		}
	}
}
