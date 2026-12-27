package reactroutermod

import (
	"reflect"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
)

func str(s string) *string { return &s }

func TestDetect(t *testing.T) {
	obj := func(fields map[string]entries.Value) entries.Value { return entries.Value{Fields: fields} }
	facts := entries.Facts{Facts: []entries.Fact{
		{ID: "a:1", Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: "react-router", Name: "createBrowserRouter"}, Args: []entries.Value{{Items: []entries.Value{
			obj(map[string]entries.Value{"path": {Const: str("/orders")}, "element": {ID: "a:10"}, "children": {Items: []entries.Value{
				obj(map[string]entries.Value{"index": {Const: str("true")}, "Component": {ID: "a:20"}}),
				obj(map[string]entries.Value{"path": {Const: str(":id")}, "element": {ID: "a:30"}}),
			}}}),
			obj(map[string]entries.Value{"path": {Const: str("*")}}),
		}}}}},
		{ID: "b:1", Kind: entries.FactElement, Fields: map[string]entries.Value{"path": {Const: str("/admin")}}},
		{ID: "b:2", Kind: entries.FactElement, Parent: "b:1", Fields: map[string]entries.Value{"path": {Const: str("users")}, "element": {ID: "b:40", Type: "Users"}}},
		{ID: "b:3", Kind: entries.FactElement, Parent: "b:1", Fields: map[string]entries.Value{"path": {Const: str("text")}, "element": {ID: "b:50", Type: "p"}}},
	}}
	got, err := Module{}.Detect(facts)
	if err != nil {
		t.Fatal(err)
	}
	want := []entries.Found{
		{Fact: "a:1", Label: "/orders", Run: entries.Run{Value: "a:10"}},
		{Fact: "a:1", Label: "/orders", Run: entries.Run{Value: "a:20"}},
		{Fact: "a:1", Label: "/orders/:id", Run: entries.Run{Value: "a:30"}},
		{Fact: "b:2", Label: "/admin/users", Run: entries.Run{Value: "b:40"}},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("%d: %+v", i, got[i])
		}
	}
	if !(Module{}).Info().For("ts") || (Module{}).Info().For("go") {
		t.Error("languages")
	}
}
