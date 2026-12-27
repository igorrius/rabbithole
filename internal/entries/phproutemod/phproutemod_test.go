package phproutemod

import (
	"slices"
	"strings"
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
		labels = append(labels, f.Label+" "+f.Run.Value+strings.Join(f.Run.Types, "|")+" "+f.Run.Method)
	}
	want := []string{"GET /orders/{id} a:5 show", "POST /x a:6 ", "GET /m a:7 __invoke", "HEAD /m a:7 __invoke", `GET /old App\Http\Controllers\Old|Old show`, "GET /api/orders b:9 ", "POST /api/orders b:9 "}
	if !slices.Equal(labels, want) {
		t.Errorf("%q", labels)
	}
}

func TestGroupsAndResources(t *testing.T) {
	text := func(s string) entries.Value { return entries.Value{Const: &s, Text: "'" + s + "'"} }
	class := func(id string) entries.Value { return entries.Value{ID: id, Text: id + "::class"} }
	list := func(names ...string) (out entries.Value) {
		for _, n := range names {
			out.Items = append(out.Items, text(n))
		}
		return out
	}
	call := func(name string, args ...entries.Value) entries.Call {
		return entries.Call{Func: entries.Func{Pkg: laravel, Recv: "Route", Name: name}, Args: args}
	}
	with := func(c entries.Call, then ...entries.Call) entries.Call { c.Then = then; return c }
	admin := call("group", entries.Value{Fields: map[string]entries.Value{"prefix": text("admin"), "namespace": text("Admin")}})
	unknown := entries.Value{Text: "$x"}
	for name, c := range map[string]struct {
		within []entries.Call
		call   entries.Call
		want   []string
	}{
		"all": {nil, call("resource", text("/orders"), class("O")), []string{"GET /orders O index", "GET /orders/create O create", "POST /orders O store",
			"GET /orders/{id} O show", "GET /orders/{id}/edit O edit", "PUT /orders/{id} O update", "DELETE /orders/{id} O destroy"}},
		"api": {nil, with(call("apiResource", text("orders.items"), class("O")), call("except", text("index"), text("show"))),
			[]string{"POST /orders/{id}/items O store", "PUT /orders/{id}/items/{id} O update", "DELETE /orders/{id}/items/{id} O destroy"}},
		"only":         {nil, with(call("resource", text("a"), class("O")), call("only", list("store"))), []string{"POST /a O store"}},
		"option":       {nil, call("resource", text("a"), class("O"), entries.Value{Fields: map[string]entries.Value{"only": list("store")}}), []string{"POST /a O store"}},
		"only unknown": {nil, with(call("resource", text("a"), class("O")), call("only", unknown)), nil},
		"several":      {nil, with(call("resources", entries.Value{Fields: map[string]entries.Value{"b": class("B"), "a": class("A")}})), nil},
		"names in strings": {[]entries.Call{admin}, with(call("resource", text("a"), text("SeoController")), call("only", text("store"))),
			[]string{`POST /admin/a App\Http\Controllers\Admin\SeoController|Admin\SeoController store`}},
		"absolute":          {[]entries.Call{admin}, call("get", text("a"), text(`\\Shop\\Seo@list`)), []string{`GET /admin/a Shop\Seo list`}},
		"controller":        {[]entries.Call{admin, call("prefix", text("x")), call("controller", class("C")), call("group", unknown)}, call("get", text("/"), text("list")), []string{"GET /admin/x C list"}},
		"unknown prefix":    {[]entries.Call{call("prefix", unknown)}, call("get", text("/a"), class("C")), []string{"GET /…/a C __invoke"}},
		"unknown namespace": {[]entries.Call{call("namespace", unknown)}, call("get", text("/a"), text("C@a")), []string{"GET /a C a"}},
		"no path":           {nil, call("resource", unknown, class("O")), nil},
		"no controller":     {nil, call("resource", text("a"), unknown), nil},
	} {
		got, err := Module{}.Detect(entries.Facts{Facts: []entries.Fact{{ID: "f", Kind: entries.FactCall, Call: &c.call, Within: c.within}}})
		if err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, f := range got {
			labels = append(labels, f.Label+" "+f.Run.Value+strings.Join(f.Run.Types, "|")+" "+f.Run.Method)
		}
		if name == "several" {
			if len(got) != 14 || labels[0] != "GET /a A index" || labels[7] != "GET /b B index" {
				t.Errorf("several: %q", labels)
			}
			continue
		}
		if !slices.Equal(labels, c.want) {
			t.Errorf("%s: %q", name, labels)
		}
	}
}
