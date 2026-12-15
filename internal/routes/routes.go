// Package routes turns a symbol graph and a set of changes into the route tree:
// paths from entry points to the changed code, with everything else pruned.
package routes

import (
	"path"
	"sort"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Limits keep the response readable when a widely used helper changes. The
// shortest path of every shown route, and one route per change, are kept even
// beyond the limits.
const (
	maxRoutes    = 50
	maxNodes     = 1500
	maxTests     = 20
	maxTestNodes = 500
)

// Node is one symbol on a route.
type Node struct {
	Symbol   analyzer.Symbol   `json:"symbol"`
	Change   analyzer.Change   `json:"change,omitempty"` // empty for unchanged code
	HunkIDs  []string          `json:"hunkIds,omitempty"`
	Site     analyzer.Location `json:"site"` // call site in the parent
	Via      analyzer.EdgeKind `json:"via,omitempty"`
	Repeat   bool              `json:"repeat,omitempty"` // expanded elsewhere in this route
	Children []Node            `json:"children,omitempty"`
}

// Route starts at an entry point.
type Route struct {
	Entry analyzer.Entry `json:"entry"`
	Root  Node           `json:"root"`
}

// Tree is everything the routes panel shows.
type Tree struct {
	Routes        []Route                  `json:"routes"`
	Tests         []Route                  `json:"tests"`
	Deleted       []analyzer.ChangedSymbol `json:"deleted"`
	HiddenEntries int                      `json:"hiddenEntries"`
	HiddenTests   int                      `json:"hiddenTests"`
	Truncated     bool                     `json:"truncated"`
	// TestsTruncated is the same for Tests, which have their own limits.
	TestsTruncated bool `json:"testsTruncated"`
}

type id = analyzer.SymbolID

type builder struct {
	a       analyzer.Analyzer
	changed map[id]analyzer.ChangedSymbol
	entry   map[id]analyzer.Entry // non-test entry points
	tree    Tree
}

// Build computes the route tree. Every changed symbol that still exists appears in it.
func Build(a analyzer.Analyzer, changed []analyzer.ChangedSymbol) Tree {
	b := &builder{a: a, changed: map[id]analyzer.ChangedSymbol{}, entry: map[id]analyzer.Entry{}}
	b.tree = Tree{Routes: []Route{}, Tests: []Route{}, Deleted: []analyzer.ChangedSymbol{}}
	var live []id
	for _, c := range changed {
		if c.Change == analyzer.Deleted {
			b.tree.Deleted = append(b.tree.Deleted, c)
			continue
		}
		b.changed[c.ID] = c
		live = append(live, c.ID)
	}

	var entries, tests []analyzer.Entry
	for _, e := range a.EntryPoints() {
		if e.Kind == analyzer.EntryTest {
			tests = append(tests, e)
		} else {
			entries = append(entries, e)
			b.entry[e.Symbol] = e
		}
	}

	// Production code: tests are invisible, and a route ends at the first entry point.
	prod := b.climb(live, func(from analyzer.Symbol) bool { return !from.Test }, func(s id) bool { _, ok := b.entry[s]; return ok })
	var prodLive, testLive []id
	for _, s := range live {
		if b.changed[s].Test {
			testLive = append(testLive, s)
		} else {
			prodLive = append(prodLive, s)
		}
	}
	entries = append(entries, b.unreached(entries, prod, prodLive)...)
	b.tree.Routes, b.tree.HiddenEntries, b.tree.Truncated = b.routes(entries, prod, prodLive, maxRoutes, maxNodes)

	// Tests may pass through production entry points on their way.
	all := b.climb(live, func(analyzer.Symbol) bool { return true }, func(id) bool { return false })
	tests = append(tests, b.unreached(tests, all, testLive)...)
	b.tree.Tests, b.tree.HiddenTests, b.tree.TestsTruncated = b.routes(tests, all, testLive, maxTests, maxTestNodes)
	return b.tree
}

// reach is the set of symbols from which a change can be reached.
type reach struct {
	dist map[id]int // calls to the nearest change
	next map[id]id  // next symbol on that shortest path
	ok   func(analyzer.Symbol) bool
}

// climb walks callers up from the changes, not going above symbols where stop is true.
func (b *builder) climb(from []id, ok func(analyzer.Symbol) bool, stop func(id) bool) reach {
	r := reach{dist: map[id]int{}, next: map[id]id{}, ok: ok}
	var queue []id
	for _, s := range from {
		if sym, found := b.a.Symbol(s); found && ok(sym) {
			r.dist[s] = 0
			queue = append(queue, s)
		}
	}
	for ; len(queue) > 0; queue = queue[1:] {
		s := queue[0]
		if stop(s) {
			continue
		}
		for _, e := range b.a.Callers(s) {
			if _, seen := r.dist[e.From]; seen {
				continue
			}
			if sym, found := b.a.Symbol(e.From); !found || !ok(sym) {
				continue
			}
			r.dist[e.From], r.next[e.From] = r.dist[s]+1, s
			queue = append(queue, e.From)
		}
	}
	return r
}

// steps lists edges a route follows from s, one per target: calls in source
// order, then types, variables and constants.
func (b *builder) steps(s id, r reach) []analyzer.Edge {
	var out []analyzer.Edge
	seen := map[id]bool{}
	for _, e := range b.a.Callees(s) {
		if _, in := r.dist[e.To]; !in || seen[e.To] {
			continue
		}
		if _, isEntry := b.entry[e.To]; isEntry && e.Kind == analyzer.EdgeRef {
			continue // registering a handler is not calling it
		}
		seen[e.To] = true
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Kind != analyzer.EdgeUse && out[j].Kind == analyzer.EdgeUse })
	return out
}

// covered returns the symbols reachable from start along routes.
func (b *builder) covered(start id, r reach, into map[id]bool) {
	stack := []id{start}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if into[s] {
			continue
		}
		into[s] = true
		for _, e := range b.steps(s, r) {
			stack = append(stack, e.To)
		}
	}
}

// unreached makes entries for changes that no entry point leads to.
func (b *builder) unreached(entries []analyzer.Entry, r reach, live []id) []analyzer.Entry {
	seen := map[id]bool{}
	for _, e := range entries {
		if _, ok := r.dist[e.Symbol]; ok {
			b.covered(e.Symbol, r, seen)
		}
	}
	var left []id
	for _, s := range live {
		if !seen[s] {
			left = append(left, s)
		}
	}
	// Start with changes that no other unreached change leads to.
	below := map[id]bool{}
	for _, s := range left {
		sub := map[id]bool{}
		b.covered(s, r, sub)
		for _, t := range left {
			if t != s && sub[t] {
				below[t] = true
			}
		}
	}
	sort.SliceStable(left, func(i, j int) bool { return !below[left[i]] && below[left[j]] })
	var out []analyzer.Entry
	for _, s := range left {
		if seen[s] {
			continue
		}
		b.covered(s, r, seen)
		sym := b.changed[s].Symbol
		out = append(out, analyzer.Entry{Symbol: s, Kind: analyzer.EntryUnreached, Label: path.Base(sym.Pkg) + "." + sym.Name, Site: sym.Loc})
	}
	return out
}

type link struct{ from, to id }

// routes builds trees for the entries that reach a change, nearest first.
func (b *builder) routes(entries []analyzer.Entry, r reach, live []id, limit, nodes int) ([]Route, int, bool) {
	var hit []analyzer.Entry
	for _, e := range entries {
		if _, ok := r.dist[e.Symbol]; ok {
			hit = append(hit, e)
		}
	}
	sort.SliceStable(hit, func(i, j int) bool {
		if ui, uj := hit[i].Kind == analyzer.EntryUnreached, hit[j].Kind == analyzer.EntryUnreached; ui != uj {
			return uj
		}
		if di, dj := r.dist[hit[i].Symbol], r.dist[hit[j].Symbol]; di != dj {
			return di < dj
		}
		return hit[i].Label < hit[j].Label
	})

	// must holds the links each shown route keeps whatever the limits say.
	must := make([]map[link]bool, len(hit))
	for i, e := range hit {
		must[i] = map[link]bool{}
		for s := e.Symbol; r.dist[s] > 0; s = r.next[s] {
			must[i][link{s, r.next[s]}] = true
		}
	}
	show := b.cover(hit, r, live, must)
	shown := 0
	for i := range hit {
		if show[i] {
			shown++
		}
	}
	for i := range hit {
		if !show[i] && shown < limit {
			show[i] = true
			shown++
		}
	}

	// Everyone gets an equal share; what short routes leave goes to shortened ones.
	out, truncated := []Route{}, false
	var short []int // routes to expand again, as indexes into hit and out
	var shortOut []int
	share := nodes / max(shown, 1)
	for i, e := range hit {
		if !show[i] {
			continue
		}
		root, n, complete := b.expand(e.Symbol, r, must[i], share)
		if complete {
			nodes -= n
		} else {
			short = append(short, i)
			shortOut = append(shortOut, len(out))
		}
		out = append(out, Route{Entry: e, Root: root})
	}
	for k, i := range short {
		root, n, complete := b.expand(hit[i].Symbol, r, must[i], max(nodes/(len(short)-k), share))
		nodes -= n
		truncated = truncated || !complete
		out[shortOut[k]].Root = root
	}
	return out, len(hit) - shown, truncated
}

// cover picks the nearest route for every change and pins the path to it.
func (b *builder) cover(hit []analyzer.Entry, r reach, live []id, must []map[link]bool) []bool {
	show := make([]bool, len(hit))
	missing := map[id]bool{}
	for _, s := range live {
		missing[s] = true
	}
	for i, e := range hit {
		if len(missing) == 0 {
			break
		}
		parent := map[id]id{}
		seen := map[id]bool{e.Symbol: true}
		for queue := []id{e.Symbol}; len(queue) > 0; queue = queue[1:] {
			s := queue[0]
			if missing[s] {
				delete(missing, s)
				show[i] = true
				for t := s; t != e.Symbol; t = parent[t] {
					must[i][link{parent[t], t}] = true
				}
			}
			for _, step := range b.steps(s, r) {
				if !seen[step.To] {
					seen[step.To] = true
					parent[step.To] = s
					queue = append(queue, step.To)
				}
			}
		}
	}
	return show
}

// expand builds one tree breadth-first, so a symbol is expanded where it is
// nearest to the entry point. It returns the number of nodes created and whether
// the budget was enough for all of them.
func (b *builder) expand(start id, r reach, must map[link]bool, budget int) (Node, int, bool) {
	type work struct {
		node *Node
		id   id
	}
	root := b.node(start)
	spare := budget - 1 - len(must)
	created, complete := 1, true
	expanded := map[id]bool{start: true}
	for queue := []work{{&root, start}}; len(queue) > 0; queue = queue[1:] {
		w := queue[0]
		for _, e := range b.steps(w.id, r) {
			if e.Kind == analyzer.EdgeUse && expanded[e.To] {
				continue // a type is interesting once, not at every mention
			}
			if !must[link{w.id, e.To}] {
				if spare <= 0 {
					complete = false
					continue
				}
				spare--
			}
			n := b.node(e.To)
			n.Site, n.Via = e.Site, e.Kind
			n.Repeat = expanded[e.To]
			w.node.Children = append(w.node.Children, n)
			created++
		}
		// Children no longer move: take their addresses only now.
		for i := range w.node.Children {
			if c := &w.node.Children[i]; !c.Repeat {
				expanded[c.Symbol.ID] = true
				queue = append(queue, work{c, c.Symbol.ID})
			}
		}
	}
	return root, created, complete
}

func (b *builder) node(s id) Node {
	if c, ok := b.changed[s]; ok {
		return Node{Symbol: c.Symbol, Change: c.Change, HunkIDs: c.HunkIDs}
	}
	sym, _ := b.a.Symbol(s)
	return Node{Symbol: sym}
}
