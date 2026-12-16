package goanalyzer

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Code that does the same kind of work usually takes the same steps: handlers check
// access, methods of a store wrap their errors. A new function that leaves out a step
// nearly all of its neighbors take is worth a look. Only calls of functions of the
// repository are compared: these are the agreements of the team.

const (
	minNeighbors = 4 // that take the step
	// mostOf is the share of neighbors that take it, in percent.
	mostOf = 80
	// stepDepth is how far below a function a step may be taken for it.
	stepDepth = 3
)

// circle is a group of functions that do the same kind of work.
type circle struct {
	what    string // "handlers", for people
	members []analyzer.SymbolID
}

// missing is a step a function leaves out.
type missing struct {
	step analyzer.SymbolID
	of   int                 // neighbors
	by   []analyzer.SymbolID // those that take it
	what string
}

func (a *Analyzer) circles() []circle {
	groups := map[string]*circle{}
	put := func(key, what string, id analyzer.SymbolID) {
		c := groups[key]
		if c == nil {
			c = &circle{what: what}
			groups[key] = c
		}
		if !slices.Contains(c.members, id) {
			c.members = append(c.members, id)
		}
	}
	for _, e := range a.entries {
		switch e.Kind {
		case analyzer.EntryMain, analyzer.EntryExported, analyzer.EntryUnreached, analyzer.EntryTest:
			continue
		}
		if s, ok := a.Symbol(e.Symbol); ok && !s.Test {
			verb, area := routeOf(e.Label)
			what := fmt.Sprintf("other %s handlers", e.Tag)
			if area != "" {
				what = fmt.Sprintf("other handlers of %s under %s", verb, area)
			}
			put(strings.Join([]string{"entry", string(e.Kind), s.Pkg, verb, area}, " "), what, e.Symbol)
		}
	}
	for id, d := range a.ix.syms {
		if d.sym.Test || d.sym.Kind != analyzer.KindMethod {
			continue
		}
		recv, name, _ := strings.Cut(d.sym.Name, ".")
		if isExported(d.sym) {
			switch {
			case changers.MatchString(name):
				put("type changes "+d.sym.Pkg+"."+recv, "other methods of "+recv+" that change something", id)
			case readers.MatchString(name):
				put("type reads "+d.sym.Pkg+"."+recv, "other methods of "+recv+" that read", id)
			}
		}
		if len(d.factsOf(factIface)) > 0 {
			put("impl "+name+" "+d.sym.Signature[strings.Index(d.sym.Signature, ")")+1:], "other implementations of "+name, id)
		}
	}
	var out []circle
	for _, k := range slices.Sorted(maps.Keys(groups)) {
		if c := groups[k]; len(c.members) > minNeighbors {
			slices.Sort(c.members)
			out = append(out, *c)
		}
	}
	return out
}

// routeOf splits a label such as "POST /v1/admin/orders/{id}" into what the route
// does and the part of the API it belongs to.
func routeOf(label string) (verb, area string) {
	method, path, ok := strings.Cut(label, " ")
	if !ok || !strings.HasPrefix(path, "/") {
		return "", ""
	}
	verb = "changes"
	if method == "GET" || method == "HEAD" {
		verb = "reads"
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	n := 0
	for n < len(parts)-1 && n < areaDepth && !strings.HasPrefix(parts[n], "{") {
		n++
	}
	return verb, "/" + strings.Join(parts[:n], "/")
}

const areaDepth = 3

// Methods whose names do not begin with such a verb are not compared: it is not
// clear what they do.
var (
	changers = regexp.MustCompile(`^(Create|Add|Insert|Set|Update|Patch|Change|Edit|Rename|Move|Delete|Remove|Clear|Save|Store|Put|Replace|Approve|Reject|Accept|Decline|Cancel|Close|Reopen|Start|Stop|Enable|Disable|Publish|Unpublish|Send|Assign|Unassign|Attach|Detach|Archive|Restore|Merge|Confirm|Mark|Pin|Unpin|Grant|Revoke|Issue|Pay|Refund|Register|Submit)([A-Z0-9].*)?$`)
	readers  = regexp.MustCompile(`^(Get|List|Find|Load|Search|Count|Fetch|Read|Export)([A-Z0-9].*)?$`)
)

// trivial are names of functions that only put a value into another form.
var trivial = regexp.MustCompile(`^(?i:null|get|list|find|load|fetch|lookup|parse|format|fmt|scan|new|to|from|write|map|wrap|must|is|has|encode|decode|trim|string|len|ptr|deref|render|respond|json|log|now)([A-Z0-9_].*)?$|(?i)(err|error|json|key|string|time)$`)

// steps are the functions a function calls itself.
func (a *Analyzer) steps(id analyzer.SymbolID) map[analyzer.SymbolID]bool {
	out := map[analyzer.SymbolID]bool{}
	for _, e := range a.callees[id] {
		if (e.Kind == analyzer.EdgeCall || e.Kind == analyzer.EdgeDynamic) && e.To != id {
			out[e.To] = true
		}
	}
	return out
}

// takes reports whether a function gets to a step, also through other code.
func (a *Analyzer) takes(id, step analyzer.SymbolID, depth int) bool {
	if depth == 0 {
		return false
	}
	for s := range a.steps(id) {
		if s == step || a.takes(s, step, depth-1) {
			return true
		}
	}
	return false
}

// doesItself reports whether a function calls what a step consists of: it may not need
// the step for an object that is only being created, for example, but check the same.
func (a *Analyzer) doesItself(id, step analyzer.SymbolID) bool {
	own := a.steps(id)
	for s := range a.steps(step) {
		if sym, ok := a.Symbol(s); ok && own[s] && !trivial.MatchString(last(sym.Name)) {
			return true
		}
	}
	return false
}

// leavesOut finds the steps nearly all neighbors of a function take and it does not.
// A function may be in several circles, such as the handlers of a part of the API and
// the methods of a type: a step is told once, of the circle that agrees on it most.
func (a *Analyzer) leavesOut(id analyzer.SymbolID, circles []circle) []missing {
	var out []missing
	for _, c := range circles {
		if !slices.Contains(c.members, id) {
			continue
		}
		by := map[analyzer.SymbolID][]analyzer.SymbolID{}
		for _, m := range c.members {
			if m != id {
				for s := range a.steps(m) {
					by[s] = append(by[s], m)
				}
			}
		}
		of := len(c.members) - 1
		for step, takers := range by {
			if sym, ok := a.Symbol(step); !ok || sym.Test || trivial.MatchString(last(sym.Name)) {
				continue
			}
			if strings.HasSuffix(string(id), "Tx") && strings.HasSuffix(string(step), "Tx") {
				continue // it is given a transaction by its name
			}
			if step == id || len(takers) < minNeighbors || len(takers)*100 < mostOf*of || a.takes(id, step, stepDepth) || a.doesItself(id, step) {
				continue
			}
			out = append(out, missing{step, of, takers, c.what})
		}
	}
	// Stable, so that equal circles stay in their order.
	slices.SortStableFunc(out, func(x, y missing) int {
		return cmp.Or(cmp.Compare(len(y.by)*100/y.of, len(x.by)*100/x.of), cmp.Compare(len(y.by), len(x.by)), cmp.Compare(x.step, y.step))
	})
	told := map[analyzer.SymbolID]bool{}
	return slices.DeleteFunc(out, func(m missing) bool {
		again := told[m.step]
		told[m.step] = true
		return again
	})
}

// maxMissing is how many steps are told of one function.
const maxMissing = 2

var neighborsKind = analyzer.MarkerKind{ID: "neighbors", Name: "Neighbors",
	About: "New code that leaves out a step nearly all similar code around it takes, such as a check of access in the handlers beside it."}

// unlikeNeighbors compares the new functions of a change with similar ones.
func (a *Analyzer) unlikeNeighbors(changed []analyzer.ChangedSymbol) []analyzer.Marker {
	var out []analyzer.Marker
	var circles []circle
	for _, c := range changed {
		if c.Change != analyzer.Added || c.Test {
			continue
		}
		if circles == nil {
			circles = a.circles()
		}
		all := a.leavesOut(c.ID, circles)
		for _, m := range all[:min(len(all), maxMissing)] {
			step, _ := a.Symbol(m.step)
			out = append(out, analyzer.Marker{Kind: neighborsKind.ID, Path: c.Loc.Path, Line: c.Loc.Line, Places: a.calls(m.by, m.step),
				Text: fmt.Sprintf("%d of %d %s call %s, %s does not", len(m.by), m.of, m.what, step.Name, c.Name)})
		}
	}
	return out
}

// calls lists where functions call step, one place for each.
func (a *Analyzer) calls(from []analyzer.SymbolID, step analyzer.SymbolID) []analyzer.Edge {
	var out []analyzer.Edge
	for _, id := range from {
		if i := slices.IndexFunc(a.callees[id], func(e analyzer.Edge) bool { return e.To == step }); i >= 0 {
			out = append(out, a.callees[id][i])
		}
	}
	slices.SortFunc(out, func(x, y analyzer.Edge) int {
		return cmp.Or(cmp.Compare(x.Site.Path, y.Site.Path), cmp.Compare(x.Site.Line, y.Site.Line))
	})
	return out
}

// last is the name of a method without its type.
func last(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }
