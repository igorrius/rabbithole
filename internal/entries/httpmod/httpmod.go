// Package httpmod finds HTTP routes of net/http and chi, also those kept in maps.
package httpmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

// pattern describes a call that registers a handler. Another router means more
// rows in patterns.
type pattern struct {
	method     string // fixed HTTP method, "" if it comes from methodArg or the path
	methodArg  int    // -1 if none
	pathArg    int
	handlerArg int
}

var patterns, groups = func() (map[entries.Func]pattern, map[entries.Func]bool) {
	routes := map[entries.Func]pattern{}
	for _, recv := range []string{"", "ServeMux"} {
		for _, name := range []string{"Handle", "HandleFunc"} {
			routes[entries.Func{Pkg: "net/http", Recv: recv, Name: name}] = pattern{methodArg: -1, pathArg: 0, handlerArg: 1}
		}
	}
	groups := map[entries.Func]bool{}
	for _, pkg := range []string{"github.com/go-chi/chi", "github.com/go-chi/chi/v5"} {
		for _, recv := range []string{"Router", "Mux"} {
			for _, verb := range []string{"Get", "Post", "Put", "Patch", "Delete", "Head", "Options"} {
				routes[entries.Func{Pkg: pkg, Recv: recv, Name: verb}] = pattern{method: strings.ToUpper(verb), methodArg: -1, pathArg: 0, handlerArg: 1}
			}
			for _, name := range []string{"Handle", "HandleFunc"} {
				routes[entries.Func{Pkg: pkg, Recv: recv, Name: name}] = pattern{methodArg: -1, pathArg: 0, handlerArg: 1}
			}
			for _, name := range []string{"Method", "MethodFunc"} {
				routes[entries.Func{Pkg: pkg, Recv: recv, Name: name}] = pattern{methodArg: 0, pathArg: 1, handlerArg: 2}
			}
			groups[entries.Func{Pkg: pkg, Recv: recv, Name: "Route"}] = true // Route(pattern, func(r Router))
		}
	}
	return routes, groups
}()

// Module is the module for HTTP.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "http", Name: "HTTP routes", Tag: "http",
		Description: "Handlers registered with net/http or chi, and maps from paths to handlers.",
		Libraries:   []string{"net/http", "github.com/go-chi/chi"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	in := entries.Interests{Tables: true, Handler: &entries.Handler{
		Interface: "net/http.Handler", Method: "ServeHTTP", Params: []string{"net/http.ResponseWriter", "*net/http.Request"},
	}}
	for f := range patterns {
		in.Calls = append(in.Calls, f)
	}
	for f := range groups {
		in.Calls = append(in.Calls, f)
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		switch f.Kind {
		case entries.FactTable:
			if label := f.Key.String(); strings.Contains(label, "/") {
				out = append(out, entries.Found{Fact: f.ID, Label: label, Run: entries.Run{Value: f.Value.ID}})
			}
		case entries.FactCall:
			p, ok := patterns[f.Call.Func]
			if !ok || len(f.Call.Args) <= p.handlerArg {
				continue
			}
			label := f.Call.Args[p.pathArg].String()
			for i := len(f.Within) - 1; i >= 0; i-- {
				if w := f.Within[i]; groups[w.Func] && len(w.Args) == 2 {
					label = w.Args[0].String() + label
				}
			}
			method := p.method
			if p.methodArg >= 0 {
				method = f.Call.Args[p.methodArg].String()
			}
			if method != "" {
				label = method + " " + label
			}
			out = append(out, entries.Found{Fact: f.ID, Label: label, Run: entries.Run{Value: f.Call.Args[p.handlerArg].ID}})
		}
	}
	return out, nil
}
