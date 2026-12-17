package syntax

import (
	"encoding/json"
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
