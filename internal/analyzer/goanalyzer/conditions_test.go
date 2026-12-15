package goanalyzer

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
)

func TestConditionsOfCalls(t *testing.T) {
	a, _ := load(t, `
-- go.mod --
module m

go 1.24
-- a.go --
package a

import "net/http"

type Doer interface{ Do() }
type T struct{}

func (T) Do() {}

func run(err error, kind string, ch chan int, v any, d Doer) {
	plain()
	if check() {
		yes()
	} else {
		no()
	}
	if err == nil {
		first()
	} else if kind == "x" {
		second()
	}
	switch kind {
	case "a", "b":
		ab()
	default:
		other()
	}
	switch {
	case len(kind) > 3:
		long()
	}
	switch v.(type) {
	case int:
		number()
	}
	select {
	case n := <-ch:
		received(n)
	default:
		idle()
	}
	for _, c := range kind {
		each(c)
	}
	for {
		forever()
	}
	go background()
	defer cleanup()
	if err != nil {
		for i := 0; i < 3; i++ {
			d.Do()
		}
	}
	if err != nil {
		http.HandleFunc("/x", func(w http.ResponseWriter, r *http.Request) { inside() })
	}
	if 1 < 2 { if 2 < 3 { if 3 < 4 { if 4 < 5 { deep() } } } }
}

func main() { run(nil, "", nil, nil, T{}) }

func plain()       {}
func check() bool  { return true }
func yes()         {}
func no()          {}
func first()       {}
func second()      {}
func ab()          {}
func other()       {}
func long()        {}
func number()      {}
func received(int) {}
func idle()        {}
func each(rune)    {}
func forever()     {}
func background()  {}
func cleanup()     {}
func inside()      {}
func deep()        {}
`)
	got := map[string]string{}
	for _, id := range []analyzer.SymbolID{"m.run", "m.run$/x"} {
		for _, e := range a.Callees(id) {
			if e.Kind == analyzer.EdgeCall || e.Kind == analyzer.EdgeDynamic {
				got[strings.TrimPrefix(string(e.To), "m.")] = e.When
			}
		}
	}
	for name, want := range map[string]string{
		"plain": "", "check": "", "yes": "if check()", "no": "unless check()", "first": "if err == nil", "second": `if kind == "x"`,
		"ab": `kind is "a" or "b"`, "other": "otherwise", "long": "if len(kind) > 3", "number": "v is int", "received": "on n := <-ch", "idle": "otherwise",
		"each": "for each of kind", "forever": "in a loop", "background": "go", "cleanup": "defer", "(T).Do": "if err != nil, while i < 3",
		"inside": "", "deep": "…, if 2 < 3, if 3 < 4, if 4 < 5",
	} {
		if w, ok := got[name]; !ok || w != want {
			t.Errorf("%s: %q (found: %v), want %q", name, w, ok, want)
		}
	}
}
