package codeindex

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// InputKind marks what a client sends and nobody looks at.
var InputKind = analyzer.MarkerKind{ID: "input", Name: "Input",
	About: "What a request brings and nothing on the way looks at: a value that becomes a part of the SQL text itself, or any text that is written to the database. Numbers, dates and IDs are checked by their type."}

// pointer are names of values that choose a row. What does not exist finds none, so
// looking at them first adds little. Neither does it for what browsers say of themselves.
var pointer = regexp.MustCompile(`(^|[a-z._-])(Id|ID|Ids|IDs|Uuid|UUID|Key|Code|Slug|Token|Hash)$|(^|[._-])(id|ids|uuid|key|code|slug|token|hash|[a-z]?id)$|^(userAgent|referer|User-Agent|Referer)$`)

// Flows returns the ways of values from requests into SQL.
func (ix *Index) Flows() []analyzer.Flow { return ix.Traced }

// Touches reports whether a change has added a line on the way of a value.
func Touches(f analyzer.Flow, added map[string]map[int]bool) bool {
	return slices.ContainsFunc(f.Steps, func(s analyzer.Spot) bool { return added[s.Path][s.Line] }) ||
		slices.ContainsFunc(f.Checks, func(c analyzer.Check) bool { return added[c.Path][c.Line] })
}

// InputMarkers finds values that nothing checks on ways the change has touched. One
// cause gets one marker: a statement whose text they change, however many ways lead
// there, or the place where they come in, wherever they are written.
func (ix *Index) InputMarkers(added map[string]map[int]bool) []analyzer.Marker {
	type found struct {
		flow   analyzer.Flow
		at     analyzer.Spot
		values []string
	}
	type key struct {
		place analyzer.Spot
		text  bool
	}
	var list []*found
	by := map[key]*found{}
	for _, f := range ix.Traced {
		if f.Ruled || f.Kind != "" || len(f.Steps) == 0 {
			continue
		}
		if f.Text && slices.ContainsFunc(f.Checks, func(c analyzer.Check) bool { return !c.Weak }) {
			continue
		}
		if !f.Text && (len(f.Checks) > 0 || !strings.HasPrefix(f.SQL, "writes ") || f.Value == "" || f.InPath || pointer.MatchString(f.Value)) {
			continue
		}
		// Where the value is put into a statement says most about its text; what is
		// stored is best checked where it comes in.
		steps := slices.Clone(f.Steps)
		if f.Text {
			slices.Reverse(steps)
		}
		i := slices.IndexFunc(steps, func(s analyzer.Spot) bool { return added[s.Path][s.Line] })
		if i < 0 {
			continue
		}
		k := key{steps[i], false}
		if f.Text {
			k = key{f.Steps[len(f.Steps)-1], true}
		}
		x := by[k]
		if x == nil {
			x = &found{flow: f, at: steps[i]}
			by[k] = x
			list = append(list, x)
		}
		if name := shownValue(f.Value); !slices.Contains(x.values, name) {
			x.values = append(x.values, name)
		}
	}
	var out []analyzer.Marker
	for _, x := range list {
		// `address` says nothing more next to `address.city`.
		x.values = slices.DeleteFunc(x.values, func(v string) bool {
			return slices.ContainsFunc(x.values, func(o string) bool { return strings.HasPrefix(o, strings.TrimSuffix(v, "`")+".") })
		})
		m := analyzer.Marker{Kind: InputKind.ID, Path: x.at.Path, Line: x.at.Line}
		plural := func(one, more string) string {
			if len(x.values) > 1 {
				return more
			}
			return one
		}
		if x.flow.Text {
			m.Text = fmt.Sprintf("%s from the request %s a part of the SQL text, and nothing on the way compares %s with what is allowed.", listed(x.values), plural("becomes", "become"), plural("it", "them"))
		} else {
			m.Text = fmt.Sprintf("%s from the request: the code %s, and nothing on the way checks %s.", listed(x.values), x.flow.SQL, plural("it", "them"))
		}
		for _, s := range x.flow.Steps {
			m.Places = append(m.Places, analyzer.Edge{From: s.Symbol, Kind: analyzer.EdgeCall, Site: analyzer.Location{Path: s.Path, Line: s.Line, Col: 1}})
		}
		out = append(out, m)
	}
	return out
}

func shownValue(name string) string {
	if name == "" {
		return "a value"
	}
	return "`" + name + "`"
}

// listed names the first values and counts the others.
func listed(names []string) string {
	const shown = 3
	if n := len(names) - shown; n > 1 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:shown], ", "), n)
	}
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	s := names[0]
	return strings.ToUpper(s[:1]) + s[1:]
}
