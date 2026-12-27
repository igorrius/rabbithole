// Package phproutemod finds HTTP routes of Laravel and Symfony.
package phproutemod

import (
	"maps"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

const (
	laravel = `Illuminate\Support\Facades`
	// controllers is where Laravel looks for those written as a string.
	controllers = `App\Http\Controllers`
)

var (
	verbs   = []string{"get", "post", "put", "patch", "delete", "options", "any", "match"}
	groups  = []string{"group", "prefix", "namespace", "controller", "only", "except"}
	symfony = []string{`Symfony\Component\Routing\Attribute`, `Symfony\Component\Routing\Annotation`}
)

// action is one of the routes that Route::resource makes.
type action struct{ method, verb, path string }

var actions = []action{
	{"index", "GET", ""}, {"create", "GET", "/create"}, {"store", "POST", ""}, {"show", "GET", "/{id}"},
	{"edit", "GET", "/{id}/edit"}, {"update", "PUT", "/{id}"}, {"destroy", "DELETE", "/{id}"},
}

// Module is the module for HTTP in PHP.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "php-http", Name: "HTTP routes of Laravel and Symfony", Tag: "http",
		Description: "Route::get(…) of Laravel with a controller method or a function, Route::resource(…) with its methods, the prefixes, namespaces and controllers of groups, and #[Route(…)] of Symfony above a method.",
		Libraries:   []string{"laravel/framework", "symfony/routing"}, Languages: []string{"php"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	for _, v := range slices.Concat(verbs, groups, []string{"resource", "apiResource", "resources", "apiResources"}) {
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
			out = append(out, routes(f)...)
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

// routes reads one call of Route.
func routes(f entries.Fact) []entries.Found {
	c, in := f.Call, around(f.Within)
	args := c.Args
	methods := []string{strings.ToUpper(c.Func.Name)}
	switch name := c.Func.Name; name {
	case "resource", "apiResource":
		if len(args) < 2 || args[0].Const == nil {
			return nil
		}
		return in.resource(f, *args[0].Const, args[1], strings.HasPrefix(name, "api"))
	case "resources", "apiResources":
		var out []entries.Found
		for _, path := range slices.Sorted(maps.Keys(args[0].Fields)) {
			out = append(out, in.resource(f, path, args[0].Fields[path], strings.HasPrefix(name, "api"))...)
		}
		return out
	case "any":
		methods = []string{"ANY"}
	case "match":
		methods = nil
		for _, m := range args[0].Items {
			methods = append(methods, strings.ToUpper(m.String()))
		}
		args = args[1:]
	default:
		if !slices.Contains(verbs, name) {
			return nil
		}
	}
	if len(args) < 2 || args[0].Const == nil {
		return nil
	}
	run, ok := in.handler(args[1])
	if !ok {
		return nil
	}
	var out []entries.Found
	for _, m := range methods {
		out = append(out, entries.Found{Fact: f.ID, Label: m + " " + in.path(*args[0].Const), Run: run})
	}
	return out
}

// group is what the groups around a route say about it.
type group struct {
	prefix     []string
	namespace  []string
	known      bool // the namespace is
	controller *entries.Value
}

func around(within []entries.Call) group {
	g := group{known: true}
	set := func(what string, v entries.Value) {
		switch what {
		case "prefix":
			if v.Const != nil {
				g.prefix = append(g.prefix, *v.Const)
			} else {
				g.prefix = append(g.prefix, "…") // only known when it runs
			}
		case "namespace":
			if v.Const != nil {
				g.namespace = append(g.namespace, class(*v.Const))
			} else {
				g.known = false
			}
		case "controller":
			g.controller = &v
		}
	}
	for _, c := range within {
		if len(c.Args) == 0 {
			continue
		}
		if c.Func.Name != "group" {
			set(c.Func.Name, c.Args[0])
			continue
		}
		for _, k := range []string{"prefix", "namespace", "controller"} { // Route::group(['prefix' => 'a'], …)
			if v, ok := c.Args[0].Fields[k]; ok {
				set(k, v)
			}
		}
	}
	return g
}

// path is that of a route with the prefixes of its groups.
func (g group) path(own string) string {
	var parts []string
	for _, p := range append(slices.Clone(g.prefix), own) {
		if p = strings.Trim(p, "/"); p != "" {
			parts = append(parts, p)
		}
	}
	return "/" + strings.Join(parts, "/")
}

// resource makes the routes of Route::resource('orders', OrderController::class).
func (g group) resource(f entries.Fact, name string, controller entries.Value, api bool) []entries.Found {
	// 'orders.items' is /orders/{id}/items.
	path := g.path(strings.ReplaceAll(strings.Trim(name, "/"), ".", "/{id}/"))
	only, except := map[string]bool{}, map[string]bool{}
	read := func(what string, list []entries.Value) bool {
		into := only
		if what == "except" {
			into = except
		}
		for _, v := range list {
			items := v.Items
			if v.Const != nil {
				items = []entries.Value{v}
			}
			if len(items) == 0 {
				return false // made elsewhere, so which routes there are is not known
			}
			for _, i := range items {
				if i.Const == nil {
					return false
				}
				into[*i.Const] = true
			}
		}
		return true
	}
	for _, c := range f.Call.Then {
		if (c.Func.Name == "only" || c.Func.Name == "except") && !read(c.Func.Name, c.Args) {
			return nil
		}
	}
	if len(f.Call.Args) > 2 {
		for _, what := range []string{"only", "except"} {
			if v, ok := f.Call.Args[2].Fields[what]; ok && !read(what, []entries.Value{v}) {
				return nil
			}
		}
	}
	run, ok := g.class(controller)
	if !ok {
		return nil
	}
	run.Optional = true // the routes are there, but a controller often has not all of them
	var out []entries.Found
	for _, a := range actions {
		if len(only) > 0 && !only[a.method] || except[a.method] || api && (a.method == "create" || a.method == "edit") {
			continue
		}
		run.Method = a.method
		out = append(out, entries.Found{Fact: f.ID, Label: a.verb + " " + strings.TrimSuffix(path, "/") + a.path, Run: run})
	}
	return out
}

// handler is what a route of Laravel runs: [Controller::class, 'method'],
// 'Controller@method', a method of the controller of the group, an invokable
// controller, or a function written in place.
func (g group) handler(v entries.Value) (entries.Run, bool) {
	if len(v.Items) == 2 && v.Items[1].Const != nil {
		run, ok := g.class(v.Items[0])
		run.Method = *v.Items[1].Const
		return run, ok
	}
	if v.Const != nil {
		name, method, ok := strings.Cut(*v.Const, "@")
		if ok {
			v.Const = &name
		} else if g.controller != nil {
			v, method = *g.controller, name
		} else {
			method = "__invoke"
		}
		run, ok := g.class(v)
		run.Method = method
		return run, ok
	}
	if run, ok := g.class(v); ok {
		run.Method = "__invoke"
		return run, true
	}
	if v.ID != "" && len(v.Items) == 0 {
		return entries.Run{Value: v.ID}, true
	}
	return entries.Run{}, false
}

// class is a controller: Controller::class, or a string, which the namespaces of the
// groups belong to.
func (g group) class(v entries.Value) (entries.Run, bool) {
	if strings.HasSuffix(v.Text, "::class") {
		return entries.Run{Value: v.ID}, true
	}
	if v.Const == nil || *v.Const == "" {
		return entries.Run{}, false
	}
	name := class(*v.Const)
	if strings.HasPrefix(*v.Const, `\`) {
		return entries.Run{Types: []string{name}}, true
	}
	if !g.known {
		return entries.Run{Types: []string{name}}, true
	}
	name = strings.Join(append(slices.Clone(g.namespace), name), `\`)
	return entries.Run{Types: []string{controllers + `\` + name, name}}, true
}

// class is the name in a string, where a backslash may be written twice.
func class(s string) string { return strings.Trim(strings.ReplaceAll(s, `\\`, `\`), `\`) }
