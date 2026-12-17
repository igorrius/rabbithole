package phproutemod

import (
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
)

func str(s string) *string { return &s }

func TestDetect(t *testing.T) {
	call := func(id, pkg, recv, name string, args ...entries.Value) entries.Fact {
		return entries.Fact{ID: id, Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: pkg, Recv: recv, Name: name}, Args: args}}
	}
	sym := call("b:1", `Symfony\Component\Routing\Attribute`, "", "Route", entries.Value{Const: str("/api/orders")})
	sym.Call.Named = map[string]entries.Value{"methods": {Items: []entries.Value{{Const: str("GET")}, {Const: str("post")}}}}
	sym.Decorates = &entries.Value{ID: "b:9"}
	got, err := Module{}.Detect(entries.Facts{Facts: []entries.Fact{
		call("a:1", laravel, "Route", "get", entries.Value{Const: str("/orders/{id}")}, entries.Value{Items: []entries.Value{{ID: "a:5", Text: "OrderController::class"}, {Const: str("show")}}}),
		call("a:2", laravel, "Route", "post", entries.Value{Const: str("x")}, entries.Value{ID: "a:6", Text: "function () { return 1; }"}),
		call("a:3", laravel, "Route", "match", entries.Value{Items: []entries.Value{{Const: str("get")}, {Const: str("head")}}}, entries.Value{Const: str("/m")}, entries.Value{ID: "a:7", Text: "Ping::class"}),
		call("a:4", laravel, "Route", "get", entries.Value{Const: str("/old")}, entries.Value{Const: str("Old@show")}),
		sym,
	}})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, f := range got {
		labels = append(labels, f.Label+" "+f.Run.Value+" "+f.Run.Method)
	}
	want := []string{"GET /orders/{id} a:5 show", "POST /x a:6 ", "GET /m a:7 __invoke", "HEAD /m a:7 __invoke", "GET /api/orders b:9 ", "POST /api/orders b:9 "}
	if !slices.Equal(labels, want) {
		t.Errorf("%q", labels)
	}
}
