package codeindex

import (
	"cmp"
	"fmt"
	"regexp"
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

// What Contract says first of a function that is called in another way now.
const (
	OtherSignature = "The signature has changed"
	OtherOrder     = "Parameters of the same type have changed places, so old calls still compile"
)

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
		places := ix.LeftAsTheyWere(c.ID, added)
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
			if slices.Contains(Texts(old.FactsOf(FactResult)), Unknown) && !slices.Contains(Texts(now.FactsOf(FactResult)), Unknown) {
				break // the code says now what may have been so before
			}
			what := cmp.Or(f.Text, "nil")
			if len(now.FactsOf(FactResult)) == 2 {
				what += " without an error"
			}
			mark(cmp.Or(f.Line, line), places, "%s can now return %s", now.Sym.Name, what)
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

// LeftAsTheyWere lists the places outside of tests that use a declaration and are
// not written by the change.
func (ix *Index) LeftAsTheyWere(id analyzer.SymbolID, added AddedLines) []analyzer.Edge {
	var out []analyzer.Edge
	for _, e := range ix.In[id] {
		if from, ok := ix.Symbol(e.From); ok && !from.Test && e.From != id && !added[e.Site.Path][e.Site.Line] {
			out = append(out, e)
		}
	}
	return out
}

// Unknown stands for a type the code does not say.
const Unknown = "?"

type param struct {
	name, typ string
	optional  bool
}

func (d *Decl) params() []param {
	var out []param
	for _, f := range d.FactsOf(FactParam) {
		name, typ, _ := strings.Cut(f.Text, " ")
		bare, optional := strings.CutSuffix(name, "?")
		out = append(out, param{bare, typ, optional})
	}
	return out
}

// signatureChange tells how the parameters and results differ, or "". What old calls
// and their callers can do with is no change.
func signatureChange(old, now *Decl) string {
	was, is := old.params(), now.params()
	changed := len(is) < len(was)
	for i, p := range is {
		if i >= len(was) {
			changed = changed || !p.optional
		} else {
			changed = changed || was[i].optional && !p.optional || !within(was[i].typ, p.typ)
		}
	}
	oldResults, results := Texts(old.FactsOf(FactResult)), Texts(now.FactsOf(FactResult))
	if len(oldResults) == 1 && oldResults[0] == "void" {
		oldResults = results // nobody has used it
	}
	if changed || !slices.EqualFunc(results, oldResults, within) {
		return OtherSignature
	}
	if len(was) != len(is) {
		return ""
	}
	names := func(list []param) (out []string) {
		for _, p := range list {
			out = append(out, p.name)
		}
		return out
	}
	before, after := names(was), names(is)
	if slices.Equal(before, after) {
		return ""
	}
	slices.Sort(before)
	slices.Sort(after)
	if slices.Equal(before, after) {
		return OtherOrder
	}
	return "" // a better name
}

// within reports whether every value of a type also is one of another, as far as their
// texts tell: "A" is within "A | B".
func within(typ, other string) bool {
	if typ == other || typ == Unknown || other == Unknown {
		return true
	}
	if has, ok := members(typ); ok {
		if wants, ok := members(other); ok {
			for name, w := range wants {
				h, there := has[name]
				if !there && !w.optional || there && (h.optional && !w.optional || !within(h.typ, w.typ)) {
					return false
				}
			}
			return true
		}
	}
	all := alternatives(other)
	return len(all) > 1 && !slices.ContainsFunc(alternatives(typ), func(t string) bool { return !slices.Contains(all, t) })
}

var remark = regexp.MustCompile(`(?s)/\*.*?\*/`)

// members reads "{ a: A; b?: B }", a type that tells its members itself.
func members(typ string) (map[string]param, bool) {
	typ = strings.TrimSpace(remark.ReplaceAllString(typ, ""))
	if !strings.HasPrefix(typ, "{") || !strings.HasSuffix(typ, "}") || strings.Contains(typ, "//") || len(Split(typ, "|&")) > 1 {
		return nil, false
	}
	out := map[string]param{}
	for _, m := range Split(typ[1:len(typ)-1], ";,") {
		name, t, ok := strings.Cut(m, ":")
		if !ok || strings.ContainsAny(name, "([{") {
			return nil, false // a method, or the type of an index
		}
		name, optional := strings.CutSuffix(strings.TrimSpace(name), "?")
		out[name] = param{name, strings.TrimSpace(t), optional}
	}
	return out, true
}

// alternatives splits "A | B<C | D>" into "A" and "B<C | D>".
func alternatives(typ string) []string {
	if strings.Contains(typ, "=>") {
		return []string{typ}
	}
	return Split(typ, "|")
}

// Split cuts a type where one of some characters is outside of any brackets.
func Split(typ, at string) []string {
	var out []string
	depth, from := 0, 0
	for i, r := range typ {
		switch {
		case strings.ContainsRune("<([{", r):
			depth++
		case r == '>' && i > 0 && typ[i-1] == '=': // an arrow
		case strings.ContainsRune(">)]}", r):
			depth--
		case depth == 0 && strings.ContainsRune(at, r):
			out = append(out, strings.TrimSpace(typ[from:i]))
			from = i + 1
		}
	}
	return slices.DeleteFunc(append(out, strings.TrimSpace(typ[from:])), func(s string) bool { return s == "" })
}

// WithoutAlternatives takes alternatives out of a type and tells which of them it had.
func WithoutAlternatives(typ string, out ...string) (rest string, had []string) {
	var kept []string
	for _, t := range alternatives(typ) {
		if slices.Contains(out, t) {
			had = append(had, t)
		} else {
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, " | "), had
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
