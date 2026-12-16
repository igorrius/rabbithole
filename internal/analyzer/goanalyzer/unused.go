package goanalyzer

import (
	"fmt"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Whether something is used, and whether a test reaches it, is asked of the graph. It
// has to be complete for that: a missing call would look like dead code.

const (
	factIface    = "iface"    // a method that some interface asks for, so its callers may be out of sight
	factBranches = "branches" // how many a function has
)

// minBranches is how much logic a function needs to deserve a test.
const minBranches = 2

// noteInterfaces marks methods that code outside the repository may call through an interface.
func (a *Analyzer) noteInterfaces(loads [][]*packages.Package) {
	// Package errors asks for these without a named interface.
	asked := map[string]bool{"Error": true, "Is": true, "As": true, "Unwrap": true, "Timeout": true, "Temporary": true}
	for _, pkgs := range loads {
		packages.Visit(pkgs, nil, func(p *packages.Package) {
			if p.Types == nil {
				return
			}
			scope := p.Types.Scope()
			for _, n := range scope.Names() {
				if i, ok := scope.Lookup(n).Type().Underlying().(*types.Interface); ok {
					for m := range i.Methods() {
						asked[m.Name()] = true
					}
				}
			}
		})
	}
	for _, d := range a.ix.syms {
		if _, method, ok := strings.Cut(d.sym.Name, "."); ok && d.sym.Kind == analyzer.KindMethod && asked[method] {
			d.facts = append(d.facts, fact{kind: factIface})
		}
	}
}

// loneInterfaces finds interfaces of the repository with one implementation, next to
// them, and no other one in tests.
func (a *Analyzer) loneInterfaces(loads [][]*packages.Package) []found {
	impls := map[*decl]map[*decl]bool{}
	for _, pkgs := range loads {
		var ifaces, others []*types.Named
		for _, p := range pkgs {
			if p.Types == nil {
				continue
			}
			scope := p.Types.Scope()
			for _, n := range scope.Names() {
				tn, ok := scope.Lookup(n).(*types.TypeName)
				if !ok || tn.IsAlias() {
					continue
				}
				named, ok := tn.Type().(*types.Named)
				if !ok || named.TypeParams().Len() > 0 {
					continue
				}
				if i, ok := named.Underlying().(*types.Interface); !ok {
					others = append(others, named)
				} else if i.NumMethods() > 0 && i.IsMethodSet() {
					ifaces = append(ifaces, named)
				}
			}
		}
		if len(pkgs) == 0 {
			continue
		}
		fset := pkgs[0].Fset
		for _, i := range ifaces {
			d := a.declOf(fset, i.Obj())
			if d == nil {
				continue
			}
			if impls[d] == nil {
				impls[d] = map[*decl]bool{}
			}
			for _, t := range others {
				if types.Implements(types.NewPointer(t), i.Underlying().(*types.Interface)) {
					if x := a.declOf(fset, t.Obj()); x != nil {
						impls[d][x] = true
					}
				}
			}
		}
	}
	var out []found
	for i, all := range impls {
		if len(all) != 1 || i.sym.Test || a.public(i.sym) || a.ix.notes[i.sym.Loc.Path].generated {
			continue // others may implement a public one
		}
		for only := range all {
			// One in another package may be there to keep the packages apart.
			if !only.sym.Test && only.sym.Pkg == i.sym.Pkg {
				out = append(out, found{"unused", i.sym.Loc.Path, i.sym.Loc.Line, fmt.Sprintf("%s"+loneText+"%s, and tests have no other: is the interface needed yet?", i.sym.Name, only.sym.Name)})
			}
		}
	}
	return out
}

// public reports whether code outside the repository may use a declaration.
func (a *Analyzer) public(s analyzer.Symbol) bool {
	f := a.ix.files[s.Loc.Path]
	return isExported(s) && !strings.Contains("/"+s.Pkg+"/", "/internal/") && f != nil && f.pkgName != "main"
}

// loneText is what is said about an interface with one implementation, after its name.
const loneText = " has one implementation, "

// unused finds new declarations that nothing uses. dead are all of them, also the
// methods of an unused type, which have no marker of their own.
func (a *Analyzer) unused(changed []analyzer.ChangedSymbol) (out []analyzer.Marker, dead map[analyzer.SymbolID]bool) {
	entry := map[analyzer.SymbolID]bool{}
	for _, e := range a.entries {
		entry[e.Symbol] = true
	}
	dead = map[analyzer.SymbolID]bool{}
	unusedType := map[string]bool{}
	for _, c := range changed {
		d := a.ix.syms[c.ID]
		if c.Change != analyzer.Added || c.Test || d == nil || entry[c.ID] || a.public(c.Symbol) || strings.Contains(string(c.ID), "·") {
			continue
		}
		switch c.Kind {
		case analyzer.KindFunc, analyzer.KindType, analyzer.KindVar:
		case analyzer.KindMethod:
			if len(d.factsOf(factIface)) > 0 {
				continue
			}
		default:
			continue
		}
		used, tested := a.usedBy(c.Symbol)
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
		if !isMethod || !unusedType[a.pkgOf(m.Path)+"."+owner] {
			kept = append(kept, m)
		}
	}
	return kept, dead
}

func (a *Analyzer) pkgOf(path string) string { return a.ix.files[path].pkgPath }

// usedBy tells whether production code or tests use a declaration from outside of itself.
func (a *Analyzer) usedBy(s analyzer.Symbol) (production, tests bool) {
	locs, _ := a.References(s.ID, maxUses)
	for _, l := range locs {
		if l.Path == s.Loc.Path && s.Loc.StartLine <= l.Line && l.Line <= s.Loc.EndLine {
			continue
		}
		if s.Kind == analyzer.KindType && a.receiverAt(s, l) {
			continue
		}
		if strings.HasSuffix(l.Path, "_test.go") {
			tests = true
		} else {
			return true, tests
		}
	}
	for _, e := range a.callers[s.ID] { // also through an interface
		if from, ok := a.Symbol(e.From); ok && e.From != s.ID && !strings.HasPrefix(string(e.From), s.Pkg+".("+s.Name+").") {
			if !from.Test {
				return true, tests
			}
			tests = true
		}
	}
	return false, tests
}

const maxUses = 1000

// receiverAt reports whether a place is in a method of the type itself.
func (a *Analyzer) receiverAt(s analyzer.Symbol, l analyzer.Location) bool {
	for _, d := range a.ix.atLine(l.Path, l.Line) {
		if d.sym.Kind == analyzer.KindMethod && strings.HasPrefix(d.sym.Name, s.Name+".") && d.sym.Pkg == s.Pkg {
			return true
		}
	}
	return false
}

// tested returns what tests reach, directly or through other code; nil if that cannot be told.
func (a *Analyzer) tested() map[analyzer.SymbolID]bool {
	if a.status.Mode != analyzer.ModeFull {
		return nil
	}
	var next []analyzer.SymbolID
	for id, d := range a.ix.syms {
		if d.sym.Test {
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
			for _, e := range a.callees[id] {
				next = append(next, e.To)
			}
		}
	}
	return reached
}

func (d *decl) branches() int {
	for _, f := range d.factsOf(factBranches) {
		if n, err := strconv.Atoi(f.text); err == nil {
			return n
		}
	}
	return 0
}

// Measures tells how much there is to the changed declarations.
func (a *Analyzer) Measures(changed []analyzer.ChangedSymbol) map[analyzer.SymbolID]analyzer.Measure {
	reached := a.tested()
	out := map[analyzer.SymbolID]analyzer.Measure{}
	for _, c := range changed {
		d := a.ix.syms[c.ID]
		if c.Change == analyzer.Deleted || d == nil {
			continue
		}
		isFunc := c.Kind == analyzer.KindFunc || c.Kind == analyzer.KindMethod
		out[c.ID] = analyzer.Measure{Branches: d.branches(), Touches: texts(d.factsOf(factTouch)), Untested: isFunc && !c.Test && reached != nil && !reached[c.ID]}
	}
	return out
}

// untested finds changed functions with some logic that no test reaches. It is no
// news about dead ones.
func (a *Analyzer) untested(changed []analyzer.ChangedSymbol, dead map[analyzer.SymbolID]bool) []analyzer.Marker {
	measures := a.Measures(changed)
	var out []analyzer.Marker
	for _, c := range changed {
		if m := measures[c.ID]; !dead[c.ID] && m.Untested && m.Branches >= minBranches {
			out = append(out, analyzer.Marker{Kind: "tests", Path: c.Loc.Path, Line: c.Loc.Line, Text: "No test reaches " + c.Name + ", not even through other code"})
		}
	}
	return out
}
