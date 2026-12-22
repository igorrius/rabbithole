// Package csharphttpmod finds HTTP routes of ASP.NET Core.
package csharphttpmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

const (
	mvc     = "Microsoft.AspNetCore.Mvc"
	builder = "Microsoft.AspNetCore.Builder"
)

var verbs = []string{"Get", "Post", "Put", "Patch", "Delete"}

// Module is the module for HTTP in C#.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "csharp-http", Name: "HTTP routes of ASP.NET Core", Tag: "http",
		Description: `Methods of controllers below [HttpGet("x")] and the like, with [Route] of the class, and app.MapGet("/x", …) with the groups of the same file. Routes that only follow from the names of controllers are not known.`,
		Libraries:   []string{"Microsoft.AspNetCore.App"}, Languages: []string{"cs"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	in := entries.Interests{Calls: []entries.Func{{Pkg: mvc, Name: "Route"}, {Pkg: mvc, Name: "HttpHead"}, {Pkg: mvc, Name: "HttpOptions"}}}
	for _, v := range verbs {
		in.Calls = append(in.Calls, entries.Func{Pkg: mvc, Name: "Http" + v}, entries.Func{Pkg: builder, Name: "Map" + v})
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	// A method may have its path in [Route] and its verb in [HttpGet].
	routes, verbed := map[string][]string{}, map[string]bool{}
	for _, f := range facts.Facts {
		if f.Decorates == nil || f.Call == nil {
			continue
		}
		if f.Call.Func.Name == "Route" {
			if p, ok := template(f.Call); ok {
				routes[f.Decorates.ID] = append(routes[f.Decorates.ID], p)
			}
		} else {
			verbed[f.Decorates.ID] = true
		}
	}
	var out []entries.Found
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall || f.Call == nil {
			continue
		}
		if f.Decorates == nil {
			if found, ok := mapped(f); ok {
				out = append(out, found)
			}
			continue
		}
		method := strings.ToUpper(strings.TrimPrefix(f.Call.Func.Name, "Http"))
		own, ok := template(f.Call)
		paths := []string{own}
		switch {
		case method == "ROUTE" && (verbed[f.Decorates.ID] || !ok):
			continue
		case method == "ROUTE":
			method = "ANY"
		case !ok && len(f.Call.Args) > 0:
			continue // a constant from elsewhere
		case !ok && len(routes[f.Decorates.ID]) > 0:
			paths = routes[f.Decorates.ID]
		}
		class, name, _ := strings.Cut(f.In, ".")
		var prefixes []string
		for _, c := range f.Within {
			if p, ok := template(&c); ok && c.Func.Name == "Route" {
				prefixes = append(prefixes, p)
			}
		}
		if len(prefixes) == 0 {
			if !ok && len(routes[f.Decorates.ID]) == 0 {
				continue // by the names of the controller and the method, or not at all
			}
			prefixes = []string{""}
		}
		for i, prefix := range prefixes {
			for _, p := range paths {
				path := join(prefix, p)
				if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~/") {
					if i > 0 {
						continue
					}
					path = "/" + strings.TrimLeft(p, "~/")
				}
				path = strings.NewReplacer("[controller]", strings.TrimSuffix(class, "Controller"), "[action]", name).Replace(path)
				out = append(out, entries.Found{Fact: f.ID, Label: method + " " + path, Run: entries.Run{Value: f.Decorates.ID}})
			}
		}
	}
	return out, nil
}

// mapped reads app.MapGet("/x", List).
func mapped(f entries.Fact) (entries.Found, bool) {
	if !strings.HasPrefix(f.Call.Func.Name, "Map") || len(f.Call.Args) < 2 || f.Call.Args[0].Const == nil {
		return entries.Found{}, false
	}
	prefix := ""
	for _, g := range f.Within {
		if len(g.Args) == 0 || g.Args[0].Const == nil {
			return entries.Found{}, false
		}
		prefix = join(prefix, *g.Args[0].Const)
	}
	return entries.Found{Fact: f.ID, Label: strings.ToUpper(strings.TrimPrefix(f.Call.Func.Name, "Map")) + " " + join(prefix, *f.Call.Args[0].Const), Run: entries.Run{Value: f.Call.Args[1].ID}}, true
}

// template is the path an attribute is given.
func template(c *entries.Call) (string, bool) {
	if len(c.Args) == 0 || c.Args[0].Const == nil {
		return "", false
	}
	return *c.Args[0].Const, true
}

func join(a, b string) string {
	a, b = strings.Trim(a, "/"), strings.Trim(b, "/")
	if a != "" && b != "" {
		a += "/"
	}
	return "/" + a + b
}
