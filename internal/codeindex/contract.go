package codeindex

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// A function can change what it promises while the code that relies on it stays as
// it was. To notice that, facts about declarations are compared with the base.

// ContractKind is the kind of markers Contract finds.
var ContractKind = analyzer.MarkerKind{ID: "contract", Name: "Contract",
	About: "A changed function that promises something else now, with the places that still use it as before: another signature, parameters in another order, a new nil or panic, an error that is gone. Also names in JSON and other formats."}

// news returns the facts of a kind that only head has.
func news(base, head *Decl, kind string) []Fact {
	old := Texts(base.FactsOf(kind))
	return slices.DeleteFunc(head.FactsOf(kind), func(f Fact) bool { return slices.Contains(old, f.Text) })
}

// Contract compares the changed declarations with the base.
func (ix *Index) Contract(base *Decls, changed []analyzer.ChangedSymbol, added AddedLines) []analyzer.Marker {
	exported := map[analyzer.SymbolID]bool{}
	for _, e := range ix.Entries {
		if e.Kind == analyzer.EntryExported {
			exported[e.Symbol] = true
		}
	}
	var out []analyzer.Marker
	for _, c := range changed {
		old, now := base.Syms[c.ID], ix.Decls.Syms[c.ID]
		if c.Change != analyzer.Modified || c.Test || old == nil || now == nil {
			continue
		}
		mark := func(line int, places []analyzer.Edge, format string, args ...any) {
			out = append(out, analyzer.Marker{Kind: ContractKind.ID, Path: now.Sym.Loc.Path, Line: line, Places: places, Text: fmt.Sprintf(format, args...)})
		}
		if c.Kind == analyzer.KindType {
			for _, n := range renamed(old, now) {
				mark(cmp.Or(n.Line, now.Sym.Loc.Line), nil, "%s", n.Text)
			}
			continue
		}
		if c.Kind != analyzer.KindFunc && c.Kind != analyzer.KindMethod {
			continue
		}
		places := ix.leftAsTheyWere(c.ID, added)
		line := now.Sym.Loc.Line
		switch how := signatureChange(old, now); {
		case how == "":
		case len(places) > 0:
			mark(line, places, "%s. It was: %s", how, old.Sym.Signature)
		case exported[c.ID]:
			mark(line, nil, "%s, and code outside this repository may use it. It was: %s", how, old.Sym.Signature)
		}
		if len(places) == 0 {
			continue
		}
		for _, f := range news(old, now, FactNil) {
			if len(now.FactsOf(FactResult)) == 2 {
				mark(f.Line, places, "%s can now return nil without an error", now.Sym.Name)
			} else {
				mark(f.Line, places, "%s can now return nil", now.Sym.Name)
			}
		}
		for _, f := range news(old, now, FactStop) {
			mark(f.Line, places, "%s can now %s", now.Sym.Name, f.Text)
		}
		if gone := news(now, old, FactError); len(gone) > 0 {
			mark(line, places, "%s does not return %s itself any more", now.Sym.Name, strings.Join(Texts(gone), ", "))
		}
	}
	return out
}

// leftAsTheyWere lists the places outside of tests that use a declaration and are
// not written by the change.
func (ix *Index) leftAsTheyWere(id analyzer.SymbolID, added AddedLines) []analyzer.Edge {
	var out []analyzer.Edge
	for _, e := range ix.In[id] {
		if from, ok := ix.Symbol(e.From); ok && !from.Test && e.From != id && !added[e.Site.Path][e.Site.Line] {
			out = append(out, e)
		}
	}
	return out
}

// signatureChange tells how the parameters and results differ, or "".
func signatureChange(old, now *Decl) string {
	split := func(d *Decl) (names, types []string) {
		for _, p := range d.FactsOf(FactParam) {
			name, typ, _ := strings.Cut(p.Text, " ")
			names, types = append(names, name), append(types, typ)
		}
		return names, types
	}
	oldNames, oldTypes := split(old)
	names, types := split(now)
	if !slices.Equal(oldTypes, types) || !slices.Equal(Texts(old.FactsOf(FactResult)), Texts(now.FactsOf(FactResult))) {
		return "The signature has changed"
	}
	if slices.Equal(oldNames, names) {
		return ""
	}
	slices.Sort(oldNames)
	slices.Sort(names)
	if slices.Equal(oldNames, names) {
		return "Parameters of the same type have changed places, so old calls still compile"
	}
	return "" // a better name
}

// renamed tells which names in formats are gone. A field often has the same name in
// several formats: that is one fact.
func renamed(old, now *Decl) []Fact {
	type change struct {
		what string
		line int
	}
	var order []change
	in := map[change][]string{} // formats
	gained := news(old, now, FactName)
	for _, gone := range news(now, old, FactName) {
		format, name, _ := strings.Cut(gone.Text, " ")
		to := change{fmt.Sprintf("name %q is gone", name), 0}
		// One name for another is a new name; more of them cannot be told apart.
		same := slices.DeleteFunc(slices.Clone(gained), func(f Fact) bool { return !strings.HasPrefix(f.Text, format+" ") })
		if len(same) == 1 {
			to = change{fmt.Sprintf("name %q is now %q", name, strings.TrimPrefix(same[0].Text, format+" ")), same[0].Line}
		}
		if in[to] == nil {
			order = append(order, to)
		}
		in[to] = append(in[to], format)
	}
	var out []Fact
	for _, c := range order {
		out = append(out, Fact{FactName, fmt.Sprintf("The %s %s: stored data and other programs may still use the old one", strings.Join(in[c], " and "), c.what), c.line})
	}
	return out
}

// AddedLines are the new-side lines a change has written, by file.
type AddedLines map[string]map[int]bool

// LinesOf lists the lines that files add.
func LinesOf(files []diffparse.FileDiff) AddedLines {
	out := AddedLines{}
	for _, f := range files {
		lines := map[int]bool{}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Kind == diffparse.KindAdd {
					lines[l.NewNo] = true
				}
			}
		}
		out[f.NewPath] = lines
	}
	return out
}
