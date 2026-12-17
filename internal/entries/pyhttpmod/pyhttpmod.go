// Package pyhttpmod finds HTTP routes of FastAPI, Flask and Django.
package pyhttpmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

var verbs = []string{"get", "post", "put", "patch", "delete", "head", "options"}

// makers are the classes whose objects register routes with a decorator.
var makers = map[string][]string{"fastapi": {"FastAPI", "APIRouter"}, "flask": {"Flask", "Blueprint"}}

// Module is the module for HTTP in Python.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "python-http", Name: "HTTP routes of FastAPI, Flask and Django", Tag: "http",
		Description: "Functions decorated with @app.get(…) or @app.route(…) on objects made in the same file, and path(…) of Django.",
		Libraries:   []string{"fastapi", "flask", "django"}, Languages: []string{"py"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	for lib, classes := range makers {
		for _, c := range classes {
			for _, v := range append(verbs, "route", "api_route") {
				in.Calls = append(in.Calls, entries.Func{Pkg: lib, Recv: c, Name: v})
			}
		}
	}
	for _, name := range []string{"path", "re_path"} {
		in.Calls = append(in.Calls, entries.Func{Pkg: "django.urls", Name: name})
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall || len(f.Call.Args) == 0 || f.Call.Args[0].Const == nil {
			continue
		}
		route := *f.Call.Args[0].Const
		if f.Call.Func.Pkg == "django.urls" {
			if len(f.Call.Args) > 1 && !strings.HasPrefix(f.Call.Args[1].Text, "include(") {
				out = append(out, entries.Found{Fact: f.ID, Label: "ANY /" + strings.TrimPrefix(route, "/"), Run: entries.Run{Value: f.Call.Args[1].ID}})
			}
			continue
		}
		if f.Decorates == nil {
			continue
		}
		for _, m := range methods(f.Call) {
			out = append(out, entries.Found{Fact: f.ID, Label: m + " " + route, Run: entries.Run{Value: f.Decorates.ID}})
		}
	}
	return out, nil
}

// methods are those of a verb, or of methods=[…]; a route without them is for GET.
func methods(c *entries.Call) []string {
	switch c.Func.Name {
	case "route", "api_route":
		list := c.Named["methods"].Items
		if len(list) == 0 {
			return []string{"GET"}
		}
		var out []string
		for _, m := range list {
			out = append(out, strings.ToUpper(m.String()))
		}
		return out
	}
	return []string{strings.ToUpper(c.Func.Name)}
}
