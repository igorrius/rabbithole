// Package rusthttpmod finds HTTP routes of axum, Actix Web and Rocket.
package rusthttpmod

import (
	"slices"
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
		Description: `.route("/x", get(…)) of axum and .route("/x", web::get().to(…)) of Actix Web, and functions below an attribute such as #[get("/x")]. Their addresses include the prefixes of the scopes and routers they are mounted in.`,
		Libraries:   []string{"axum", "actix-web", "rocket"}, Languages: []string{"rs"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	in := entries.Interests{Mounts: true, Calls: []entries.Func{{Pkg: "axum::routing", Name: "any"}, {Pkg: "actix_web::web", Name: "to"}}}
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
	mounted := newPrefixes(facts.Facts)
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall || f.Key == nil || f.Key.Const == nil {
			continue
		}
		run := f.Decorates
		var prefixes []string
		if run != nil {
			prefixes = mounted.of(run.ID)
		} else {
			if len(f.Call.Args) != 1 {
				continue
			}
			run, prefixes = &f.Call.Args[0], mounted.at(f)
		}
		method := strings.ToUpper(f.Call.Func.Name)
		if method == "TO" { // web::to(…) answers every method
			method = "ANY"
		}
		for _, p := range prefixes {
			out = append(out, entries.Found{Fact: f.ID, Label: method + " " + address(p, *f.Key.Const, f.Call.Func.Pkg), Run: entries.Run{Value: run.ID}})
		}
	}
	return known(out), nil
}

// known leaves out addresses below a prefix that is not known if the route is also found
// without one: then the prefix is a setting that may be empty.
func known(all []entries.Found) []entries.Found {
	seen := map[[2]string]bool{}
	for _, f := range all {
		seen[[2]string{f.Fact, f.Label}] = true
	}
	return slices.DeleteFunc(all, func(f entries.Found) bool {
		method, rest, ok := strings.Cut(f.Label, " "+unknown)
		if rest == "" {
			rest = "/"
		}
		return ok && seen[[2]string{f.Fact, method + " " + rest}]
	})
}
