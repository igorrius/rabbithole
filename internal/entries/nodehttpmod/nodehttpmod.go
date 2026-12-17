// Package nodehttpmod finds HTTP routes of Express and Fastify.
package nodehttpmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

var verbs = []string{"get", "post", "put", "patch", "delete", "head", "options", "all"}

// makers are the functions of a library whose values register routes.
var makers = map[string][]string{"express": {"default", "Router"}, "fastify": {"default"}}

// Module is the module for Express and Fastify.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "node-http", Name: "HTTP routes of Express and Fastify", Tag: "http",
		Description: "Handlers registered with app.get(…), router.post(…) and fastify.route({…}) on values made in the same file.",
		Libraries:   []string{"express", "fastify"}, Languages: []string{"ts"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	for lib, list := range makers {
		for _, recv := range list {
			for _, v := range verbs {
				in.Calls = append(in.Calls, entries.Func{Pkg: lib, Recv: recv, Name: v})
			}
			in.Calls = append(in.Calls, entries.Func{Pkg: lib, Recv: recv, Name: "route"})
		}
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall || len(f.Call.Args) == 0 {
			continue
		}
		args := f.Call.Args
		if f.Call.Func.Name == "route" { // fastify.route({ method, url, handler })
			o := args[0].Fields
			if h, ok := o["handler"]; ok && o["url"].Const != nil {
				out = append(out, entries.Found{Fact: f.ID, Label: method(o["method"].String()) + " " + o["url"].String(), Run: entries.Run{Value: h.ID}})
			}
			continue
		}
		if len(args) < 2 || args[0].Const == nil || !strings.HasPrefix(*args[0].Const, "/") {
			continue
		}
		// Those before the last one are middleware.
		out = append(out, entries.Found{Fact: f.ID, Label: method(f.Call.Func.Name) + " " + *args[0].Const, Run: entries.Run{Value: args[len(args)-1].ID}})
	}
	return out, nil
}

func method(m string) string {
	m = strings.ToUpper(strings.Trim(m, "\"'`"))
	if m == "ALL" || m == "" {
		return "ANY"
	}
	return m
}
