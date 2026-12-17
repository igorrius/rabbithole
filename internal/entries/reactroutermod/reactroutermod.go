// Package reactroutermod finds the pages of React Router: routes written as
// <Route> elements or as objects of createBrowserRouter and its siblings.
package reactroutermod

import (
	"path"
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

var libraries = []string{"react-router", "react-router-dom"}

// routers take a list of route objects as their first argument.
var routers = []string{"createBrowserRouter", "createHashRouter", "createMemoryRouter", "createStaticRouter", "useRoutes"}

// Module is the module for React Router.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "react-router", Name: "Pages of React Router", Tag: "page",
		Description: "Components shown for a path: <Route> elements and the route objects of createBrowserRouter.",
		Libraries:   libraries, Languages: []string{"ts"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	for _, lib := range libraries {
		for _, r := range routers {
			in.Calls = append(in.Calls, entries.Func{Pkg: lib, Name: r})
		}
		in.Elements = append(in.Elements, entries.Func{Pkg: lib, Name: "Route"})
	}
	return in
}

// Detect finds pages.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	paths := map[string]string{} // of elements, by fact
	for _, f := range facts.Facts {
		switch f.Kind {
		case entries.FactElement:
			p := join(paths[f.Parent], f.Fields)
			paths[f.ID] = p
			if run, ok := shown(f.Fields); ok {
				out = append(out, entries.Found{Fact: f.ID, Label: label(p), Run: entries.Run{Value: run}})
			}
		case entries.FactCall:
			if len(f.Call.Args) > 0 {
				out = objects(out, f.ID, "", f.Call.Args[0].Items)
			}
		}
	}
	return out, nil
}

// objects adds the pages of route objects and their children.
func objects(out []entries.Found, fact, parent string, list []entries.Value) []entries.Found {
	for _, o := range list {
		if o.Fields == nil {
			continue
		}
		p := join(parent, o.Fields)
		if run, ok := shown(o.Fields); ok {
			out = append(out, entries.Found{Fact: fact, Label: label(p), Run: entries.Run{Value: run}})
		}
		out = objects(out, fact, p, o.Fields["children"].Items)
	}
	return out
}

// join is the path of a route within its parent; an index route has that of the parent.
func join(parent string, fields map[string]entries.Value) string {
	v, ok := fields["path"]
	if !ok {
		return parent
	}
	p := v.String()
	if strings.HasPrefix(p, "/") || parent == "" {
		return p
	}
	return path.Join(parent, p)
}

// shown is the ID of the component a route shows.
func shown(fields map[string]entries.Value) (string, bool) {
	for _, k := range []string{"element", "Component", "component"} {
		v, ok := fields[k]
		// <p>text</p> is no code of the repository.
		if intrinsic := v.Type != "" && strings.ToLower(v.Type[:1]) == v.Type[:1]; ok && v.ID != "" && !intrinsic {
			return v.ID, true
		}
	}
	return "", false
}

func label(p string) string {
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}
