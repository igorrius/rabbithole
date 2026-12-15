package routes

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
)

// fake is an in-memory graph. Symbols starting with "Test" are tests.
type fake struct {
	entries []analyzer.Entry
	edges   []analyzer.Edge
	out, in map[analyzer.SymbolID][]analyzer.Edge // used instead of edges when set
}

func (f *fake) Load(context.Context, analyzer.Source, func(analyzer.Progress)) (analyzer.Status, error) {
	return analyzer.Status{}, nil
}
func (f *fake) ChangedSymbols(context.Context, []diffparse.FileDiff) ([]analyzer.ChangedSymbol, error) {
	return nil, nil
}
func (f *fake) Symbol(id analyzer.SymbolID) (analyzer.Symbol, bool)                  { return sym(string(id)), true }
func (f *fake) EntryPoints() []analyzer.Entry                                        { return f.entries }
func (f *fake) Definition(string, int, int) (analyzer.Symbol, bool)                  { return analyzer.Symbol{}, false }
func (f *fake) At(string, int) (analyzer.Symbol, bool)                               { return analyzer.Symbol{}, false }
func (f *fake) Resolve(string, analyzer.SymbolID) []analyzer.Symbol                  { return nil }
func (f *fake) Fragments([]byte, analyzer.Place, analyzer.Place) []analyzer.Fragment { return nil }
func (f *fake) Similar(analyzer.SymbolID, int) []analyzer.Similar                    { return nil }
func (f *fake) Find(string, int) []analyzer.Symbol                                   { return nil }
func (f *fake) Occurrences(string, int, int) []analyzer.Span                         { return nil }
func (f *fake) Library(string) (string, bool)                                        { return "", false }
func (f *fake) Declared([]byte, int) (analyzer.Declared, bool)                       { return analyzer.Declared{}, false }
func (f *fake) References(analyzer.SymbolID, int) ([]analyzer.Location, int) {
	return nil, 0
}
func (f *fake) Callers(id analyzer.SymbolID) (out []analyzer.Edge) {
	if f.in != nil {
		return f.in[id]
	}
	for _, e := range f.edges {
		if e.To == id {
			out = append(out, e)
		}
	}
	return out
}
func (f *fake) TypeUses(analyzer.SymbolID) []analyzer.Edge { return nil }
func (f *fake) Callees(id analyzer.SymbolID) (out []analyzer.Edge) {
	if f.out != nil {
		return f.out[id]
	}
	for _, e := range f.edges {
		if e.From == id {
			out = append(out, e)
		}
	}
	return out
}

func sym(id string) analyzer.Symbol {
	return analyzer.Symbol{ID: analyzer.SymbolID(id), Name: id, Kind: analyzer.KindFunc, Test: strings.HasPrefix(id, "Test")}
}

// graph parses "a>b a~c": a calls b and refers to c as a value; call sites are numbered in order.
func graph(entries, edges string) *fake {
	f := &fake{}
	for _, e := range strings.Fields(entries) {
		kind := analyzer.EntryKind("http")
		if strings.HasPrefix(e, "Test") {
			kind = analyzer.EntryTest
		}
		f.entries = append(f.entries, analyzer.Entry{Symbol: analyzer.SymbolID(e), Kind: kind, Label: e})
	}
	for i, e := range strings.Fields(edges) {
		kind := analyzer.EdgeCall
		if strings.Contains(e, "~") {
			kind = analyzer.EdgeRef
			e = strings.Replace(e, "~", ">", 1)
		}
		from, to, _ := strings.Cut(e, ">")
		f.edges = append(f.edges, analyzer.Edge{From: analyzer.SymbolID(from), To: analyzer.SymbolID(to), Kind: kind, Site: analyzer.Location{Path: "x.go", Line: i + 1}})
	}
	return f
}

func changed(ids ...string) (out []analyzer.ChangedSymbol) {
	for _, id := range ids {
		out = append(out, analyzer.ChangedSymbol{Symbol: sym(id), Change: analyzer.Modified, HunkIDs: []string{"h-" + id}})
	}
	return out
}

// show renders "a(b* c(d↑))": * changed, ↑ repeat.
func show(n Node) string {
	s := string(n.Symbol.ID)
	if n.Change != "" {
		s += "*"
	}
	if n.Repeat {
		s += "↑"
	}
	var kids []string
	for _, c := range n.Children {
		kids = append(kids, show(c))
	}
	if len(kids) > 0 {
		s += "(" + strings.Join(kids, " ") + ")"
	}
	return s
}

func showAll(rs []Route) string {
	var s []string
	for _, r := range rs {
		s = append(s, fmt.Sprintf("%s:%s", r.Entry.Kind, show(r.Root)))
	}
	return strings.Join(s, "\n")
}

func TestBuild(t *testing.T) {
	tests := []struct{ name, entries, edges, changed, routes, tests string }{
		{"prunes irrelevant branches", "E", "E>a a>X a>b E>c c>d", "X", "http:E(a(X*))", ""},
		{"stops at entry", "main POST", "main>setup setup~POST POST>X", "X", "http:POST(X*)", ""},
		{"entry changed itself", "main POST", "main>setup setup~POST", "POST", "http:POST*", ""},
		{"entry calling another entry", "V1 V2", "V2>V1 V1>X", "X", "http:V1(X*)\nhttp:V2(V1(X*))", ""},
		{"test that only registers", "POST TestX", "TestX>setup setup~POST POST>X", "X", "http:POST(X*)", ""},
		{"changed below changed", "E", "E>X X>Y", "X Y", "http:E(X*(Y*))", ""},
		{"cycle", "E", "E>a a>b b>a b>X", "X", "http:E(a(b(a↑ X*)))", ""},
		{"diamond", "E", "E>a E>b a>c b>c c>X", "X", "http:E(a(c(X*)) b(c↑))", ""},
		{"same callee twice", "E", "E>X E>X", "X", "http:E(X*)", ""},
		{"children in call order", "E", "E>b E>a a>X b>X", "X", "http:E(b(X*) a(X*↑))", ""},
		{"unreached change", "E", "p>X", "X", "unreached:X*", ""},
		{"unreached cycle", "", "a>X X>a", "X", "unreached:X*(a(X*↑))", ""},
		{"shared by unreached and reached", "E", "E>X p>X", "X", "http:E(X*)", ""},
		{"tests separated", "E TestX", "E>X TestX>X", "X", "http:E(X*)", "test:TestX(X*)"},
		{"only tests reach it", "TestX", "TestX>X", "X", "unreached:X*", "test:TestX(X*)"},
		{"changed test", "TestX", "TestX>a", "TestX", "", "test:TestX*"},
		{"nearest first", "Far Near", "Far>a a>b b>X Near>X", "X", "http:Near(X*)\nhttp:Far(a(b(X*)))", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := Build(graph(tt.entries, tt.edges), changed(strings.Fields(tt.changed)...))
			if got := showAll(tree.Routes); got != tt.routes {
				t.Errorf("routes:\n%s\nwant:\n%s", got, tt.routes)
			}
			if got := showAll(tree.Tests); got != tt.tests {
				t.Errorf("tests:\n%s\nwant:\n%s", got, tt.tests)
			}
		})
	}
}

func TestUsesFollowCallsWithoutRepeats(t *testing.T) {
	g := graph("E", "E>T E>a a>T a>X")
	for i := range g.edges {
		if g.edges[i].To == "T" {
			g.edges[i].Kind = analyzer.EdgeUse
		}
	}
	if got := showAll(Build(g, changed("T", "X")).Routes); got != "http:E(a(X*) T*)" {
		t.Errorf("got %s", got)
	}
}

func TestUnreachedAfterRoutes(t *testing.T) {
	if got := showAll(Build(graph("E", "E>a a>X"), changed("A", "X")).Routes); got != "http:E(a(X*))\nunreached:A*" {
		t.Errorf("got %s", got)
	}
}

func TestUnreachedLabelIsQualified(t *testing.T) {
	c := changed("X")
	c[0].Pkg = "m/svc"
	if got := Build(graph("", ""), c).Routes[0].Entry.Label; got != "svc.X" {
		t.Errorf("label = %q", got)
	}
}

func TestNodeDetails(t *testing.T) {
	tree := Build(graph("E", "E>X"), changed("X"))
	x := tree.Routes[0].Root.Children[0]
	if x.Site.Line != 1 || x.Via != analyzer.EdgeCall || len(x.HunkIDs) != 1 || x.HunkIDs[0] != "h-X" {
		t.Errorf("node = %+v", x)
	}
}

func TestDeletedListed(t *testing.T) {
	gone := analyzer.ChangedSymbol{Symbol: sym("gone"), Change: analyzer.Deleted}
	tree := Build(graph("", ""), []analyzer.ChangedSymbol{gone})
	if len(tree.Deleted) != 1 || len(tree.Routes) != 0 {
		t.Errorf("tree = %+v", tree)
	}
}

// A big new package that nothing calls yet must not stall the analysis.
func TestManyUnreachedChangesAreFast(t *testing.T) {
	const n = 4000
	g := &fake{out: map[analyzer.SymbolID][]analyzer.Edge{}, in: map[analyzer.SymbolID][]analyzer.Edge{}}
	var ids []string
	for i := range n {
		from := fmt.Sprintf("f%d", i)
		ids = append(ids, from)
		for _, step := range []int{1, 2, 3, 5, 8, 13, 21, 34} {
			e := analyzer.Edge{From: analyzer.SymbolID(from), To: analyzer.SymbolID(fmt.Sprintf("f%d", (i+step)%n)), Kind: analyzer.EdgeCall}
			g.out[e.From] = append(g.out[e.From], e)
			g.in[e.To] = append(g.in[e.To], e)
		}
	}
	start := time.Now()
	tree := Build(g, changed(ids...))
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %s", d)
	}
	if len(tree.Routes) != 1 {
		t.Errorf("routes = %d, want one for the whole cycle", len(tree.Routes))
	}
}

func count(n Node) int {
	c := 1
	for _, k := range n.Children {
		c += count(k)
	}
	return c
}

func TestCapsEntriesAndNodes(t *testing.T) {
	var entries, edges []string
	for i := range 300 {
		entries = append(entries, fmt.Sprintf("E%d", i))
		for j := range 100 {
			edges = append(edges, fmt.Sprintf("E%d>m%d", i, j))
		}
	}
	for j := range 100 {
		edges = append(edges, fmt.Sprintf("m%d>X", j))
	}
	tree := Build(graph(strings.Join(entries, " "), strings.Join(edges, " ")), changed("X"))
	total := 0
	for _, r := range tree.Routes {
		total += count(r.Root)
	}
	if len(tree.Routes) != 50 || tree.HiddenEntries != 250 || !tree.Truncated || total > 2000 {
		t.Errorf("routes %d, hidden %d, truncated %v, nodes %d", len(tree.Routes), tree.HiddenEntries, tree.Truncated, total)
	}
}

func TestShortRoutesLeaveTheirShareToLongOnes(t *testing.T) {
	var edges []string
	var entries []string
	for i := range 30 {
		entries = append(entries, fmt.Sprintf("E%d", i))
		edges = append(edges, fmt.Sprintf("E%d>X", i))
	}
	for j := range 400 {
		edges = append(edges, fmt.Sprintf("E0>m%d m%d>X", j, j))
	}
	tree := Build(graph(strings.Join(entries, " "), strings.Join(edges, " ")), changed("X"))
	if tree.Truncated {
		t.Error("truncated although the whole tree fits the limit")
	}
}

// Caps must not make a change disappear from the tree.
func TestEveryChangedSymbolPresentDespiteCaps(t *testing.T) {
	var entries, edges, ids []string
	for i := range 60 {
		entries = append(entries, fmt.Sprintf("E%d", i))
		edges = append(edges, fmt.Sprintf("E%d>X%d", i, i))
		ids = append(ids, fmt.Sprintf("X%d", i))
	}
	for j := range 2500 {
		edges = append(edges, fmt.Sprintf("E0>m%d m%d>X0", j, j))
	}
	tree := Build(graph(strings.Join(entries, " "), strings.Join(edges, " ")), changed(ids...))
	found := map[analyzer.SymbolID]bool{}
	var walk func(Node)
	walk = func(n Node) {
		found[n.Symbol.ID] = true
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, r := range tree.Routes {
		walk(r.Root)
	}
	for _, id := range ids {
		if !found[analyzer.SymbolID(id)] {
			t.Errorf("%s is missing", id)
		}
	}
}
