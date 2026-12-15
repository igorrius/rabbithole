package httpmod

import (
	"encoding/json"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Modules get nothing but facts, so they can be tested without any code.
func TestDetect(t *testing.T) {
	str := func(s string) entries.Value { return entries.Value{ID: "p", Text: `"` + s + `"`, Const: &s} }
	route := entries.Func{Pkg: "github.com/go-chi/chi/v5", Recv: "Router", Name: "Route"}
	facts := entries.Facts{Version: entries.Version, Facts: []entries.Fact{
		{ID: "1", Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: "net/http", Name: "HandleFunc"}, Args: []entries.Value{{ID: "p", Text: "prefix+path"}, {ID: "h1"}}}},
		{ID: "2", Kind: entries.FactCall, Call: &entries.Call{Func: route, Args: []entries.Value{str("/api"), {ID: "f"}}}},
		{ID: "3", Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: "github.com/go-chi/chi/v5", Recv: "Router", Name: "Post"}, Args: []entries.Value{str("/x"), {ID: "h3"}}},
			Within: []entries.Call{{Func: route, Args: []entries.Value{str("/api"), {ID: "f"}}}, {Func: route, Args: []entries.Value{str("/v1"), {ID: "f"}}}}},
		{ID: "4", Kind: entries.FactTable, Key: &entries.Value{Text: "name"}, Value: &entries.Value{ID: "h4"}},
	}}
	got, err := Module{}.Detect(facts)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if want := `[{"fact":"1","label":"prefix+path","run":{"value":"h1"}},{"fact":"3","label":"POST /api/v1/x","run":{"value":"h3"}}]`; string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}
