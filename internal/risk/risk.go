// Package risk orders the functions of a change by how much they deserve to be read
// first. It only weighs what others have found out, and it always says why: the
// reasons are for the reviewer, the points are for the order.
package risk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Function is what is known about a changed declaration.
type Function struct {
	analyzer.ChangedSymbol
	Lines    int // written or deleted
	Branches int
	// Users are places outside of the change that use it.
	Users    int
	Untested bool     // no test reaches it; false if that is not known
	Touches  []string // sensitive subjects
	Markers  []Marker
	// Entries are the labels of registered entry points that lead to it.
	Entries []string
}

// Marker is a kind of markers found in a function.
type Marker struct {
	Kind, Name string
	Count      int
}

// Level of attention.
type Level string

const (
	High   Level = "high"
	Medium Level = "medium"
	Low    Level = "low"
)

const highFrom, mediumFrom = 8, 4

// Rated is a function with its place in the order.
type Rated struct {
	analyzer.ChangedSymbol
	Level Level `json:"level"`
	// Reasons, the weightiest first.
	Reasons []string `json:"reasons"`

	score, lines int
}

// markerPoints say how much one marker of a kind weighs; missing tests count on their own.
var markerPoints = map[string]int{"contract": 3, "gone": 3, "neighbors": 3, "concurrency": 3, "resources": 2, "errors": 1, "unused": 1, "hardcode": 1, "settings": 1, "tests": 0}

const (
	mostForMarkers = 5
	mostForTouches = 4
	// logic is how many branches a function needs before missing tests matter.
	logic = 2
	// touchUp: fewer changed lines leave a function much as it was.
	touchUp = 3
)

// steps gives one point for every limit that n reaches.
func steps(n int, limits ...int) int {
	p := 0
	for _, l := range limits {
		if n >= l {
			p++
		}
	}
	return p
}

// Rate orders functions, those to read first in front.
func Rate(functions []Function) []Rated {
	out := make([]Rated, 0, len(functions))
	for _, f := range functions {
		out = append(out, rate(f))
	}
	slices.SortStableFunc(out, func(a, b Rated) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.lines, a.lines), cmp.Compare(a.Loc.Path, b.Loc.Path), cmp.Compare(a.Loc.Line, b.Loc.Line))
	})
	return out
}

func rate(f Function) Rated {
	type reason struct {
		points int
		text   string
	}
	var why []reason
	add := func(points int, format string, args ...any) {
		if points > 0 {
			why = append(why, reason{points, fmt.Sprintf(format, args...)})
		}
	}
	new := ""
	if f.Change == analyzer.Added {
		new = "new "
	} else {
		add(steps(f.Users, 1, 4, 10), "used in %s", count(f.Users, "other place"))
	}
	add(steps(f.Lines, 10, 30, 100), "%s", count(f.Lines, new+"line"))
	branches := steps(f.Branches, 4, 8, 15)
	if f.Lines < touchUp {
		branches = min(branches, 1) // the size of a function says little about a small change in it
	}
	add(branches, "%s", count(f.Branches, "branch"))
	if f.Untested && f.Branches >= logic {
		add(2, "no test reaches it")
	}
	if len(f.Touches) > 0 {
		add(min(2*len(f.Touches), mostForTouches), "touches %s", strings.Join(f.Touches, " and "))
	}
	points, names := 0, []string{}
	for _, m := range f.Markers {
		if p, known := markerPoints[m.Kind]; p > 0 || !known {
			points += max(p, 1) * m.Count
			names = append(names, m.Name)
		}
	}
	add(min(points, mostForMarkers), "⚑ %s", strings.Join(names, ", "))
	if n := len(f.Entries); n > 0 {
		more := ""
		if n > 1 {
			more = fmt.Sprintf(" and %d more", n-1)
		}
		add(1, "runs from %s%s", f.Entries[0], more)
	}

	slices.SortStableFunc(why, func(a, b reason) int { return cmp.Compare(b.points, a.points) })
	r := Rated{ChangedSymbol: f.ChangedSymbol, Level: Low, Reasons: []string{}, lines: f.Lines}
	for _, w := range why {
		r.score += w.points
		r.Reasons = append(r.Reasons, w.text)
	}
	switch {
	case r.score >= highFrom:
		r.Level = High
	case r.score >= mediumFrom:
		r.Level = Medium
	}
	return r
}

func count(n int, what string) string {
	switch {
	case n == 1:
		return "1 " + what
	case strings.HasSuffix(what, "ch"):
		return fmt.Sprintf("%d %ses", n, what)
	}
	return fmt.Sprintf("%d %ss", n, what)
}
