package goanalyzer

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

const alike = `
-- go.mod --
module m

go 1.24
-- money/money.go --
package money

import "fmt"

func Format(cents int64, currency string) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d %s", sign, cents/100, cents%100, currency)
}
-- text/text.go --
package text

import "strings"

func Lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, t)
		}
	}
	return out
}

func Upper(s string) string { return strings.ToUpper(s) }
-- api/api.go --
package api

import (
	"fmt"
	"strings"
)

type Order struct {
	Total    int64
	Currency string
}
type API struct{ totals map[int]string }

func (a *API) display(id int, o Order) string {
	if s, ok := a.totals[id]; ok {
		return s
	}
	s := fmt.Sprintf("%d.%02d %s", o.Total/100, o.Total%100, o.Currency)
	a.totals[id] = s
	return s
}

func readRows(input string) []string {
	var rows []string
	for _, row := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		if clean := strings.TrimSpace(row); clean != "" && !strings.HasPrefix(clean, "#") {
			rows = append(rows, clean)
		}
	}
	return rows
}

func unrelated(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		total += i * 7
	}
	switch {
	case total > 50:
		return total - 50
	}
	return total
}

type A struct{}
type B struct{}

func (A) Describe(m map[string]int) string { m["a"]++; return strings.Repeat("a", m["a"]) + "first" }
func (B) Describe(m map[string]int) string { m["b"]--; return strings.Repeat("b", m["b"]) + "second" }
`

func TestSimilar(t *testing.T) {
	a, _ := load(t, alike)
	names := func(a *Analyzer, id string) string {
		var out []string
		for _, s := range a.Similar(analyzer.SymbolID(id), 5) {
			out = append(out, string(s.Symbol.ID))
		}
		return strings.Join(out, " ")
	}
	for id, want := range map[string]string{
		"m/api.readRows":      "m/text.Lines",   // the same with other names
		"m/api.(API).display": "m/money.Format", // only a part of it repeats
		"m/api.unrelated":     "",
		"m/text.Upper":        "", // too short to tell
		"m/api.(A).Describe":  "", // another implementation of the same method
		"m/api.gone":          "",
	} {
		if got := names(a, id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	if s := a.Similar("m/api.readRows", 1); s[0].Score < 0.6 {
		t.Errorf("score %v", s[0].Score)
	}
	// The saved index knows it too.
	st := &memStore{m: map[string][]byte{}}
	launch(t, st, "t", alike)
	if b, status, _ := launch(t, st, "t", alike); !status.Cached || names(b, "m/api.readRows") != "m/text.Lines" {
		t.Errorf("from the saved index: cached %v, %q", status.Cached, names(b, "m/api.readRows"))
	}
}

func TestWords(t *testing.T) {
	for name, want := range map[string]string{"parseHTTPHeader": "parse http header", "readRows": "read rows", "ID": "id", "snake_case": "snake case", "x": ""} {
		if got := strings.Join(codeindex.Words(name), " "); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
