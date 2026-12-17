package pyhttpmod

import (
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
)

func str(s string) *string { return &s }

func TestDetect(t *testing.T) {
	call := func(id, pkg, recv, name string, dec string, args ...entries.Value) entries.Fact {
		f := entries.Fact{ID: id, Kind: entries.FactCall, Call: &entries.Call{Func: entries.Func{Pkg: pkg, Recv: recv, Name: name}, Args: args}}
		if dec != "" {
			f.Decorates = &entries.Value{ID: dec}
		}
		return f
	}
	route := call("b:1", "flask", "Flask", "route", "b:9", entries.Value{Const: str("/hello")})
	route.Call.Named = map[string]entries.Value{"methods": {Items: []entries.Value{{Const: str("get")}, {Const: str("POST")}}}}
	got, err := Module{}.Detect(entries.Facts{Facts: []entries.Fact{
		call("a:1", "fastapi", "FastAPI", "get", "a:9", entries.Value{Const: str("/orders/{id}")}),
		call("a:2", "fastapi", "APIRouter", "post", "", entries.Value{Const: str("/no")}),
		route,
		call("c:1", "django.urls", "", "path", "", entries.Value{Const: str("orders/<int:id>/")}, entries.Value{ID: "c:5", Text: "views.detail"}),
		call("c:2", "django.urls", "", "path", "", entries.Value{Const: str("api/")}, entries.Value{ID: "c:6", Text: "include(\"api.urls\")"}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, f := range got {
		labels = append(labels, f.Label+" "+f.Run.Value)
	}
	if want := []string{"GET /orders/{id} a:9", "GET /hello b:9", "POST /hello b:9", "ANY /orders/<int:id>/ c:5"}; !slices.Equal(labels, want) {
		t.Errorf("%q", labels)
	}
}
