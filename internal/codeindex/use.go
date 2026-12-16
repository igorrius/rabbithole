package codeindex

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Whether something is used, and whether a test reaches it, is asked of the graph. It
// has to be complete for that: a missing call would look like dead code.

// minBranches is how much logic a function needs to deserve a test.
const minBranches = 2

// Unused finds new declarations that nothing uses. dead are all of them, also the
// methods of an unused type, which have no marker of their own.
func (ix *Index) Unused(changed []analyzer.ChangedSymbol) (out []analyzer.Marker, dead map[analyzer.SymbolID]bool) {
	entry := map[analyzer.SymbolID]bool{}
	for _, e := range ix.Entries {
		entry[e.Symbol] = true
	}
	dead = map[analyzer.SymbolID]bool{}
	unusedType := map[string]bool{}
	for _, c := range changed {
		d := ix.Decls.Syms[c.ID]
		if c.Change != analyzer.Added || c.Test || d == nil || entry[c.ID] || d.Public || strings.Contains(string(c.ID), "·") {
			continue
		}
		switch c.Kind {
		case analyzer.KindFunc, analyzer.KindType, analyzer.KindVar:
		case analyzer.KindMethod:
			if len(d.FactsOf(FactInterface)) > 0 {
				continue
			}
		default:
			continue
		}
		used, tested := ix.usedBy(c.Symbol)
		if used {
			continue
		}
		dead[c.ID] = true
		text := "Nothing uses " + c.Name
		if tested {
			text = "Only tests use " + c.Name
		}
		if c.Kind == analyzer.KindType {
			unusedType[string(c.ID)] = true
		}
		out = append(out, analyzer.Marker{Kind: "unused", Path: c.Loc.Path, Line: c.Loc.Line, Text: text})
	}
	if len(unusedType) == 0 {
		return out, dead
	}
	// The methods of such a type are not worth a word of their own.
	kept := out[:0]
	for _, m := range out {
		owner, _, isMethod := strings.Cut(m.Text[strings.LastIndexByte(m.Text, ' ')+1:], ".")
		if !isMethod || !unusedType[ix.Decls.Files[m.Path].Pkg+"."+owner] {
			kept = append(kept, m)
		}
	}
	return kept, dead
}

// usedBy tells whether production code or tests use a declaration from outside of itself.
func (ix *Index) usedBy(s analyzer.Symbol) (production, tests bool) {
	locs, _ := ix.References(s.ID, maxUses)
	for _, l := range locs {
		if l.Path == s.Loc.Path && s.Loc.StartLine <= l.Line && l.Line <= s.Loc.EndLine {
			continue
		}
		if s.Kind == analyzer.KindType && ix.receiverAt(s, l) {
			continue
		}
		if f := ix.Decls.Files[l.Path]; f != nil && f.Test {
			tests = true
		} else {
			return true, tests
		}
	}
	for _, e := range ix.In[s.ID] { // also through an interface
		if from, ok := ix.Symbol(e.From); ok && e.From != s.ID && !ix.belongs(from, s) {
			if !from.Test {
				return true, tests
			}
			tests = true
		}
	}
	return false, tests
}

// belongs reports whether code is a method of a type, or a handler in one.
func (ix *Index) belongs(code, typ analyzer.Symbol) bool {
	if code.Kind == analyzer.KindHandler {
		in, _, _ := strings.Cut(string(code.ID), HandlerMark)
		code, _ = ix.Symbol(analyzer.SymbolID(in))
	}
	return code.Pkg == typ.Pkg && strings.HasPrefix(code.Name, typ.Name+".")
}

const maxUses = 1000

// receiverAt reports whether a place is in a method of the type itself.
func (ix *Index) receiverAt(s analyzer.Symbol, l analyzer.Location) bool {
	for _, d := range ix.Decls.AtLine(l.Path, l.Line) {
		if d.Sym.Kind == analyzer.KindMethod && strings.HasPrefix(d.Sym.Name, s.Name+".") && d.Sym.Pkg == s.Pkg {
			return true
		}
	}
	return false
}

// tested returns what tests reach, directly or through other code; nil if that cannot be told.
func (ix *Index) tested() map[analyzer.SymbolID]bool {
	if ix.Status.Mode != analyzer.ModeFull {
		return nil
	}
	var next []analyzer.SymbolID
	for id, d := range ix.Decls.Syms {
		if d.Sym.Test {
			next = append(next, id)
		}
	}
	if len(next) == 0 {
		return nil // nobody expects tests here
	}
	reached := map[analyzer.SymbolID]bool{}
	for len(next) > 0 {
		id := next[len(next)-1]
		next = next[:len(next)-1]
		if !reached[id] {
			reached[id] = true
			for _, e := range ix.Out[id] {
				next = append(next, e.To)
			}
		}
	}
	return reached
}

// Measures tells how much there is to the changed declarations.
func (ix *Index) Measures(changed []analyzer.ChangedSymbol) map[analyzer.SymbolID]analyzer.Measure {
	reached := ix.tested()
	out := map[analyzer.SymbolID]analyzer.Measure{}
	for _, c := range changed {
		d := ix.Decls.Syms[c.ID]
		if c.Change == analyzer.Deleted || d == nil {
			continue
		}
		isFunc := c.Kind == analyzer.KindFunc || c.Kind == analyzer.KindMethod
		out[c.ID] = analyzer.Measure{Branches: d.branches(), Touches: Texts(d.FactsOf(FactTouch)), Untested: isFunc && !c.Test && reached != nil && !reached[c.ID]}
	}
	return out
}

// Untested finds changed functions with some logic that no test reaches. It is no
// news about dead ones.
func (ix *Index) Untested(changed []analyzer.ChangedSymbol, dead map[analyzer.SymbolID]bool) []analyzer.Marker {
	measures := ix.Measures(changed)
	var out []analyzer.Marker
	for _, c := range changed {
		if m := measures[c.ID]; !dead[c.ID] && m.Untested && m.Branches >= minBranches {
			out = append(out, analyzer.Marker{Kind: "tests", Path: c.Loc.Path, Line: c.Loc.Line, Text: "No test reaches " + c.Name + ", not even through other code"})
		}
	}
	return out
}
