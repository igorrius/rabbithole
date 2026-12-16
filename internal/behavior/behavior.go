// Package behavior tells what entry points do differently after a change: not which
// lines are other ones, but what the program now reads, writes and calls.
package behavior

import (
	"cmp"
	"slices"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

// Side is one version of the code.
type Side interface {
	EntryPoints() []analyzer.Entry
	analyzer.Reaching
}

// Status of an entry point.
type Status string

const (
	Changed Status = "changed"
	New     Status = "new"
	Gone    Status = "gone"
)

// Route is an entry point that does something else than before.
type Route struct {
	Entry  analyzer.Entry    `json:"entry"`
	Status Status            `json:"status"`
	Gained []analyzer.Effect `json:"gained"`
	Lost   []analyzer.Effect `json:"lost"` // places are those of the base
}

type key struct {
	kind  analyzer.EntryKind
	label string
}

// entriesOf lists what runs on its own. Tests and exported functions do not.
func entriesOf(s Side) (list []analyzer.Entry, byKey map[key]analyzer.Entry) {
	byKey = map[key]analyzer.Entry{}
	for _, e := range s.EntryPoints() {
		switch e.Kind {
		case analyzer.EntryTest, analyzer.EntryExported, analyzer.EntryUnreached:
			continue
		}
		k := key{e.Kind, e.Label}
		if _, twice := byKey[k]; !twice {
			byKey[k] = e
			list = append(list, e)
		}
	}
	return list, byKey
}

// without leaves out the effects that are in other, too.
func without(list, other []analyzer.Effect) []analyzer.Effect {
	out := []analyzer.Effect{}
	for _, e := range list {
		if !slices.ContainsFunc(other, func(x analyzer.Effect) bool { return same(x, e) }) {
			out = append(out, e)
		}
	}
	return out
}

func same(a, b analyzer.Effect) bool { return a.Kind == b.Kind && a.Text == b.Text }

// Compare lists the entry points that are new, gone, or do something else. A main
// function comes last, with what no other entry point tells: nearly everything runs
// from there.
func Compare(base, head Side) []Route {
	was, before := entriesOf(base)
	is, now := entriesOf(head)
	var out []Route
	for _, e := range is {
		old, ok := before[key{e.Kind, e.Label}]
		does := head.Effects(e.Symbol)
		if !ok {
			out = append(out, Route{Entry: e, Status: New, Gained: without(does, nil), Lost: []analyzer.Effect{}})
			continue
		}
		did := base.Effects(old.Symbol)
		r := Route{Entry: e, Status: Changed, Gained: without(does, did), Lost: without(did, does)}
		if len(r.Gained)+len(r.Lost) > 0 {
			out = append(out, r)
		}
	}
	for _, e := range was {
		if _, ok := now[key{e.Kind, e.Label}]; !ok {
			out = append(out, Route{Entry: e, Status: Gone, Gained: []analyzer.Effect{}, Lost: without(base.Effects(e.Symbol), nil)})
		}
	}

	var gained, lost []analyzer.Effect
	for _, r := range out {
		if r.Entry.Kind != analyzer.EntryMain {
			gained, lost = append(gained, r.Gained...), append(lost, r.Lost...)
		}
	}
	kept := out[:0]
	for _, r := range out {
		if r.Entry.Kind == analyzer.EntryMain && r.Status == Changed {
			r.Gained, r.Lost = without(r.Gained, gained), without(r.Lost, lost)
			if len(r.Gained)+len(r.Lost) == 0 {
				continue
			}
		}
		kept = append(kept, r)
	}
	rank := func(r Route) int {
		if r.Entry.Kind == analyzer.EntryMain {
			return 3
		}
		return slices.Index([]Status{Changed, New, Gone}, r.Status)
	}
	slices.SortStableFunc(kept, func(a, b Route) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Entry.Label, b.Entry.Label))
	})
	return kept
}
