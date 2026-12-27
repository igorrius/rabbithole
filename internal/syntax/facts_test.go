package syntax

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/entries"
)

func TestFactsForModules(t *testing.T) {
	const src = `import { Route as R, createBrowserRouter } from "react-router";
import * as RR from 'react-router-dom';
import { Route } from "./mine";
const r = createBrowserRouter([{ path: "/a", element: <A />, children: [{ index: true, Component: B }] }]);
const x = <RR.Routes><R path={` + "`/o`" + `} element={<Orders x="1" />}><R path="new" element={<New />} /></R><Route path="/no" /></RR.Routes>;
`
	g, _ := For("a.tsx")
	facts, err := g.Facts("a.tsx", []byte(src), entries.Interests{
		Calls:    []entries.Func{{Pkg: "react-router", Name: "createBrowserRouter"}},
		Elements: []entries.Func{{Pkg: "react-router", Name: "Route"}, {Pkg: "react-router-dom", Name: "Routes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 4 {
		b, _ := json.MarshalIndent(facts, "", " ")
		t.Fatalf("%s", b)
	}
	call := facts[0].Call
	route := call.Args[0].Items[0]
	if call.Func.Name != "createBrowserRouter" || *route.Fields["path"].Const != "/a" || route.Fields["element"].Type != "A" || route.Fields["children"].Items[0].Fields["Component"].Text != "B" {
		t.Errorf("%+v", call)
	}
	if id := route.Fields["element"].ID; src[atoi(t, id):][:1] != "A" {
		t.Errorf("the ID of an element leads to its name: %s", id)
	}
	routes, orders, nested := facts[1], facts[2], facts[3]
	if routes.Type != "react-router-dom.Routes" || orders.Type != "react-router.Route" || orders.Parent != routes.ID || nested.Parent != orders.ID {
		t.Errorf("%+v\n%+v\n%+v", routes, orders, nested)
	}
	if *orders.Fields["path"].Const != "/o" || orders.Fields["element"].Type != "Orders" || *nested.Fields["path"].Const != "new" {
		t.Errorf("%+v", orders.Fields)
	}
}

func atoi(t *testing.T, id string) int {
	t.Helper()
	n := 0
	for _, r := range id[strings.LastIndexByte(id, ':')+1:] {
		n = n*10 + int(r-'0')
	}
	return n
}

func TestFactsOfServers(t *testing.T) {
	const src = `import express, { Router } from "express";
import Fastify from "fastify";

const app = express();
const api = express.Router();
const admin = Router();
const server = await Fastify({ logger: true });

app.get("/health", (req, res) => res.send("ok"));
api.post("/orders/:id", auth, createOrder);
admin.delete("/users", removeUser);
server.route({ method: "PUT", url: "/stock", handler: putStock });
other.get("/no", x);
`
	g, _ := For("a.ts")
	facts, err := g.Facts("a.ts", []byte(src), entries.Interests{Calls: []entries.Func{
		{Pkg: "express", Recv: "default", Name: "get"}, {Pkg: "express", Recv: "Router", Name: "post"}, {Pkg: "express", Recv: "Router", Name: "delete"},
		{Pkg: "fastify", Recv: "default", Name: "route"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range facts {
		got = append(got, f.Call.Func.Recv+"."+f.Call.Func.Name+" "+f.Call.Args[0].String())
	}
	want := "default.get /health|Router.post /orders/:id|Router.delete /users|default.route { method: \"PUT\", url: \"/stock\", handler: putStock }"
	if strings.Join(got, "|") != want {
		t.Errorf("%q", got)
	}
}

func TestFactsOfPython(t *testing.T) {
	const src = `import flask as fl
from fastapi import FastAPI, APIRouter as Router
from django.urls import path
from . import views

app = FastAPI()
api = Router(prefix="/v1")
web = fl.Flask(__name__)

@app.get("/orders/{id}", status_code=200)
async def get_order(id: int):
    return id

@api.post(f"/items/{x}")
def post_item():
    pass

@web.route("/hello", methods=["GET", "POST"])
def hello():
    return ""

urlpatterns = [path("orders/<int:id>/", views.detail, name="d"), path("", index)]
`
	g, _ := For("a.py")
	facts, err := g.Facts("a.py", []byte(src), entries.Interests{Calls: []entries.Func{
		{Pkg: "fastapi", Recv: "FastAPI", Name: "get"}, {Pkg: "fastapi", Recv: "APIRouter", Name: "post"},
		{Pkg: "flask", Recv: "Flask", Name: "route"}, {Pkg: "django.urls", Name: "path"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range facts {
		x := f.Call.Func.Recv + "." + f.Call.Func.Name + " " + f.Call.Args[0].String()
		if f.Decorates != nil {
			x += " @" + f.Decorates.Text
		}
		if m, ok := f.Call.Named["methods"]; ok {
			x += fmt.Sprintf(" %d methods", len(m.Items))
		}
		if len(f.Call.Args) > 1 {
			x += " > " + f.Call.Args[1].Text
		}
		got = append(got, x)
	}
	want := `FastAPI.get /orders/{id} @get_order|APIRouter.post f"/items/{x}" @post_item|Flask.route /hello @hello 2 methods|.path orders/<int:id>/ > views.detail|.path  > index`
	if strings.Join(got, "|") != want {
		t.Errorf("%q", got)
	}
}

func TestFactsOfPHPChains(t *testing.T) {
	const src = `<?php
use Illuminate\Support\Facades\Route;

Route::group(['prefix' => 'admin'], function () {
    Route::prefix('old')->name('x')->group(function () {
        Route::resource('posts', 'PostController')->names('p')->only(['store']);
    });
    Route::get('/a', 'A@b')->name('a');
});
Route::middleware('web')->get('/c', fn () => Route::put('/never', 'N'));
other(Route::get('/d', 'D@d'));
`
	var in entries.Interests
	for _, name := range []string{"group", "prefix", "resource", "only", "get"} {
		in.Calls = append(in.Calls, entries.Func{Pkg: `Illuminate\Support\Facades`, Recv: "Route", Name: name})
	}
	g, _ := For("web.php")
	facts, err := g.Facts("web.php", []byte(src), in)
	if err != nil {
		t.Fatal(err)
	}
	names := func(list []entries.Call) string {
		var out []string
		for _, c := range list {
			out = append(out, c.Func.Name)
		}
		return strings.Join(out, ",")
	}
	var got []string
	ids := map[string]bool{}
	for _, f := range facts {
		ids[f.ID] = true
		got = append(got, fmt.Sprintf("%s %d:%d in [%s] then [%s]", f.Call.Func.Name, f.At.Line, f.At.Col, names(f.Within), names(f.Call.Then)))
	}
	want := []string{
		"group 4:1 in [] then []",
		"prefix 5:5 in [group] then [group]",
		"group 5:38 in [group,prefix] then []",
		"resource 6:9 in [group,prefix,group] then [only]",
		"only 6:65 in [group,prefix,group,resource] then []",
		"get 8:5 in [group] then []",
		"get 10:27 in [] then []",
		"get 11:7 in [] then []",
	}
	if !slices.Equal(got, want) || len(ids) != len(want) {
		t.Errorf("%s", strings.Join(got, "\n"))
	}
}
