// Package rusthttpmod finds HTTP routes of axum, Actix Web and Rocket.
package rusthttpmod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

var verbs = []string{"get", "post", "put", "patch", "delete", "head", "options", "trace", "connect"}

// Module is the module for HTTP in Rust.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "rust-http", Name: "HTTP routes of axum, Actix Web and Rocket", Tag: "http",
		Description: `.route("/x", get(…)) of axum and .route("/x", web::get().to(…)) of Actix Web, and functions below an attribute such as #[get("/x")]. The prefix of a nested router or scope is not added.`,
		Libraries:   []string{"axum", "actix-web", "rocket"}, Languages: []string{"rs"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	in := entries.Interests{Calls: []entries.Func{{Pkg: "axum::routing", Name: "any"}, {Pkg: "actix_web::web", Name: "to"}}}
	for _, pkg := range []string{"axum::routing", "actix_web::web", "actix_web", "rocket"} {
		for _, v := range verbs {
			in.Calls = append(in.Calls, entries.Func{Pkg: pkg, Name: v})
		}
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	var out []entries.Found
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall || f.Key == nil || f.Key.Const == nil {
			continue
		}
		run := f.Decorates
		if run == nil {
			if len(f.Call.Args) != 1 {
				continue
			}
			run = &f.Call.Args[0]
		}
		method := strings.ToUpper(f.Call.Func.Name)
		if method == "TO" { // web::to(…) answers every method
			method = "ANY"
		}
		out = append(out, entries.Found{Fact: f.ID, Label: method + " /" + strings.TrimPrefix(*f.Key.Const, "/"), Run: entries.Run{Value: run.ID}})
	}
	return out, nil
}
