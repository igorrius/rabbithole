package nodehttpmod

import (
	"reflect"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
)

func str(s string) *string { return &s }

func TestDetect(t *testing.T) {
	call := func(id, recv, name string, args ...entries.Value) entries.Fact {
		return entries.Fact{ID: id, Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: "express", Recv: recv, Name: name}, Args: args}}
	}
	got, err := Module{}.Detect(entries.Facts{Facts: []entries.Fact{
		call("a:1", "default", "get", entries.Value{Const: str("/health")}, entries.Value{ID: "a:5"}),
		call("a:2", "Router", "post", entries.Value{Const: str("/orders/:id")}, entries.Value{ID: "a:6"}, entries.Value{ID: "a:7"}),
		call("a:3", "default", "all", entries.Value{Const: str("/x")}, entries.Value{ID: "a:8"}),
		call("a:4", "default", "get", entries.Value{Text: "path"}, entries.Value{ID: "a:9"}),
		call("a:5", "default", "get", entries.Value{Const: str("title")}),
		call("b:1", "default", "route", entries.Value{Fields: map[string]entries.Value{"method": {Const: str("PUT")}, "url": {Const: str("/stock")}, "handler": {ID: "b:2"}}}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := []entries.Found{
		{Fact: "a:1", Label: "GET /health", Run: entries.Run{Value: "a:5"}},
		{Fact: "a:2", Label: "POST /orders/:id", Run: entries.Run{Value: "a:7"}},
		{Fact: "a:3", Label: "ANY /x", Run: entries.Run{Value: "a:8"}},
		{Fact: "b:1", Label: "PUT /stock", Run: entries.Run{Value: "b:2"}},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("%d: %+v", i, got[i])
		}
	}
}
