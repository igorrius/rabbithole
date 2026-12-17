// Package phproutemod finds HTTP routes of Laravel and Symfony.
package phproutemod

import (
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

const laravel = `Illuminate\Support\Facades`

var (
	verbs   = []string{"get", "post", "put", "patch", "delete", "options", "any", "match"}
	symfony = []string{`Symfony\Component\Routing\Attribute`, `Symfony\Component\Routing\Annotation`}
)

// Module is the module for HTTP in PHP.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "php-http", Name: "HTTP routes of Laravel and Symfony", Tag: "http",
		Description: "Route::get(…) of Laravel with a controller method or a function, and #[Route(…)] of Symfony above a method.",
		Libraries:   []string{"laravel/framework", "symfony/routing"}, Languages: []string{"php"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	for _, v := range verbs {
		in.Calls = append(in.Calls, entries.Func{Pkg: laravel, Recv: "Route", Name: v})
	}
	for _, pkg := range symfony {
		in.Calls = append(in.Calls, entries.Func{Pkg: pkg, Name: "Route"})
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
		c := f.Call
		if c.Func.Pkg == laravel {
			args := c.Args
			methods := []string{strings.ToUpper(c.Func.Name)}
			switch c.Func.Name {
			case "any":
				methods = []string{"ANY"}
			case "match":
				methods = nil
				for _, m := range args[0].Items {
					methods = append(methods, strings.ToUpper(m.String()))
				}
				args = args[1:]
			}
			if len(args) < 2 || args[0].Const == nil {
				continue
			}
			run, ok := handler(args[1])
			if !ok {
				continue
			}
			for _, m := range methods {
				out = append(out, entries.Found{Fact: f.ID, Label: m + " /" + strings.TrimPrefix(*args[0].Const, "/"), Run: run})
			}
			continue
		}
		if f.Decorates == nil || c.Args[0].Const == nil { // #[Route]
			continue
		}
		methods := []string{"ANY"}
		if list := c.Named["methods"].Items; len(list) > 0 {
			methods = nil
			for _, m := range list {
				methods = append(methods, strings.ToUpper(m.String()))
			}
		}
		for _, m := range methods {
			out = append(out, entries.Found{Fact: f.ID, Label: m + " " + *c.Args[0].Const, Run: entries.Run{Value: f.Decorates.ID}})
		}
	}
	return out, nil
}

// handler is what a route of Laravel runs: [Controller::class, 'method'], an
// invokable controller, or a function written in place.
func handler(v entries.Value) (entries.Run, bool) {
	if len(v.Items) == 2 && v.Items[1].Const != nil && strings.HasSuffix(v.Items[0].Text, "::class") {
		return entries.Run{Value: v.Items[0].ID, Method: *v.Items[1].Const}, true
	}
	if strings.HasSuffix(v.Text, "::class") {
		return entries.Run{Value: v.ID, Method: "__invoke"}, true
	}
	if v.ID != "" && v.Const == nil && len(v.Items) == 0 {
		return entries.Run{Value: v.ID}, true
	}
	return entries.Run{}, false
}
