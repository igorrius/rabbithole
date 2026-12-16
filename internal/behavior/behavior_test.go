package behavior

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

type side map[string]string // "kind label": effects, separated by commas

func (s side) EntryPoints() []analyzer.Entry {
	var out []analyzer.Entry
	for k := range s {
		kind, label, _ := strings.Cut(k, " ")
		out = append(out, analyzer.Entry{Symbol: analyzer.SymbolID(k), Kind: analyzer.EntryKind(kind), Tag: kind, Label: label})
	}
	return out
}

func (s side) Effects(id analyzer.SymbolID) []analyzer.Effect {
	var out []analyzer.Effect
	for e := range strings.SplitSeq(s[string(id)], ",") {
		if e != "" {
			out = append(out, analyzer.Effect{Kind: "database", Text: e})
		}
	}
	return out
}

func TestCompare(t *testing.T) {
	base := side{
		"http POST /orders": "writes orders,reads users",
		"http GET /orders":  "reads orders",
		"http GET /old":     "reads old",
		"main shop":         "reads config,writes orders,reads users",
		"test TestA":        "reads a",
		"exported Do":       "reads a",
	}
	head := side{
		"http POST /orders": "writes orders,writes audit",
		"http GET /orders":  "reads orders",
		"http GET /new":     "reads new",
		"http GET /empty":   "",
		"main shop":         "reads config,writes orders,writes audit,reads new,deletes files",
		"test TestA":        "reads b",
		"exported Do":       "reads b",
	}
	var got []string
	texts := func(sign string, list []analyzer.Effect) (out string) {
		for _, e := range list {
			out += " " + sign + e.Text
		}
		return out
	}
	for _, r := range Compare(base, head) {
		got = append(got, string(r.Status)+" "+r.Entry.Label+texts("+", r.Gained)+texts("-", r.Lost))
	}
	want := []string{
		"changed POST /orders +writes audit -reads users",
		"new GET /empty",
		"new GET /new +reads new",
		"gone GET /old -reads old",
		"changed shop +deletes files", // the rest is told at the routes
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
