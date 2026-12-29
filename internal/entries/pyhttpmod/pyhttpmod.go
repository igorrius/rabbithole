// Package pyhttpmod finds HTTP routes of FastAPI, Flask and Django, and of what is
// commonly used with them: Flask-RESTful, Flask-RESTX, flask-smorest and Django REST
// framework. Handlers are functions, or classes with a method per verb.
package pyhttpmod

import (
	"maps"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

var verbs = []string{"get", "post", "put", "patch", "delete", "head", "options"}

// makers are the classes whose objects register routes with a decorator.
var makers = map[string][]string{
	"fastapi": {"FastAPI", "APIRouter"}, "flask": {"Flask", "Blueprint"}, "flask_smorest": {"Blueprint"},
	"flask_restx": {"Api", "Namespace", "namespace"}, "flask_restplus": {"Api", "Namespace", "namespace"},
}

// resources are the classes whose objects take a class and its paths.
var resources = map[string][]string{
	"flask_restful": {"Api"}, "flask_restx": {"Api", "Namespace", "namespace"}, "flask_restplus": {"Api", "Namespace", "namespace"},
}

// routers of Django REST framework take a path and a class.
var routers = map[string][]string{
	"rest_framework": {"DefaultRouter", "SimpleRouter"}, "rest_framework.routers": {"DefaultRouter", "SimpleRouter"},
	"rest_framework_nested": {"NestedDefaultRouter", "NestedSimpleRouter"}, "rest_framework_nested.routers": {"NestedDefaultRouter", "NestedSimpleRouter"},
}

// unknown stands for a part of a path that is only known when the application runs.
const unknown = "…"

// Module is the module for HTTP in Python.
type Module struct{}

// Info describes the module.
func (Module) Info() entries.Info {
	return entries.Info{
		ID: "python-http", Name: "HTTP routes of FastAPI, Flask and Django", Tag: "http",
		Description: "Functions and classes decorated with @app.get(…) or @app.route(…), app.add_url_rule(…), the prefixes of blueprints and routers, resources of Flask-RESTful and Flask-RESTX, path(…) and include(…) of Django with functions and class-based views, and routers of Django REST framework.",
		Libraries:   []string{"fastapi", "flask", "django", "flask-restful", "flask-restx", "flask-smorest", "djangorestframework"}, Languages: []string{"py"},
	}
}

// Interests of the module.
func (Module) Interests() entries.Interests {
	var in entries.Interests
	add := func(of map[string][]string, names ...string) {
		for _, lib := range slices.Sorted(maps.Keys(of)) {
			for _, c := range of[lib] {
				for _, n := range names {
					in.Calls = append(in.Calls, entries.Func{Pkg: lib, Recv: c, Name: n})
				}
			}
		}
	}
	add(makers, append(slices.Clone(verbs), "route", "api_route")...)
	add(map[string][]string{"flask": makers["flask"], "flask_smorest": {"Blueprint"}}, "add_url_rule")
	add(resources, "add_resource", "resource")
	add(routers, "register")
	in.Calls = append(in.Calls, entries.Func{Pkg: "django.urls", Name: "path"}, entries.Func{Pkg: "django.urls", Name: "re_path"},
		entries.Func{Pkg: "django.conf.urls", Name: "url"}, entries.Func{Pkg: "django.conf.urls.i18n", Name: "i18n_patterns"},
		entries.Func{Pkg: "rest_framework.decorators", Name: "action"})
	for _, lib := range slices.Sorted(maps.Keys(made)) {
		for _, c := range made[lib] {
			in.Calls = append(in.Calls, entries.Func{Pkg: lib, Name: c})
		}
	}
	add(map[string][]string{"flask_restx": {"Api"}, "flask_restplus": {"Api"}}, "namespace")
	for _, name := range slices.Sorted(maps.Keys(hangers)) {
		for _, on := range hangers[name] {
			on.Name = name
			in.Calls = append(in.Calls, on)
		}
	}
	return in
}

// Detect finds routes.
func (Module) Detect(facts entries.Facts) ([]entries.Found, error) {
	d := &detector{at: newPrefixes(facts.Facts)}
	for _, f := range facts.Facts {
		if f.Kind == entries.FactCall && f.Call.Func.Name == "register" {
			d.register(f)
		}
	}
	for _, f := range facts.Facts {
		if f.Kind != entries.FactCall {
			continue
		}
		d.fact, d.prefixes = f.ID, nil
		switch c := f.Call; {
		case c.Func.Recv == "" && c.Func.Pkg != "" && slices.Contains(made[c.Func.Pkg], c.Func.Name), c.Func.Name == "namespace", hangers[c.Func.Name] != nil:
			continue // they say where routes are, see prefixes
		case strings.HasPrefix(c.Func.Pkg, "django."):
			d.prefixes = d.at.django(f)
		case c.Func.Name == "register", c.Func.Name == "action": // they have their paths from registered
		default:
			d.prefixes = d.at.of(c.On)
		}
		switch c := f.Call; {
		case strings.HasPrefix(c.Func.Pkg, "django."):
			d.django(c)
		case c.Func.Name == "register":
			d.router(f)
		case c.Func.Name == "action":
			d.action(f)
		case c.Func.Name == "add_url_rule":
			d.rule(c)
		case c.Func.Name == "add_resource":
			if len(c.Args) > 1 {
				d.resource(c.Args[0], c.Args[1:])
			}
		case f.Decorates == nil:
		case f.Decorates.Class || c.Func.Name == "resource":
			d.resource(*f.Decorates, c.Args)
		case len(c.Args) > 0:
			if route, ok := pathOf(c.Args[0]); ok {
				for _, m := range methods(c) {
					d.add(m, route, entries.Run{Value: f.Decorates.ID})
				}
			}
		}
	}
	return d.out, nil
}

type detector struct {
	at   *prefixes
	fact string
	// prefixes of the fact; what adds routes with paths of their own leaves them out.
	prefixes []string
	out      []entries.Found
	// under are the paths of the classes that routers know, by the names of the classes.
	under map[string][]string
}

func (d *detector) add(method, path string, run entries.Run) {
	if d.prefixes == nil {
		d.out = append(d.out, entries.Found{Fact: d.fact, Label: method + " " + path, Run: run})
		return
	}
	for _, p := range d.prefixes {
		full := join(p, path)
		if full == "" {
			full = "/"
		}
		d.out = append(d.out, entries.Found{Fact: d.fact, Label: method + " " + full, Run: run})
	}
}

// method adds one of a class, if the class has it.
func (d *detector) method(label, path string, class entries.Value, name, unless string) {
	d.add(label, path, entries.Run{Value: class.ID, Method: name, Unless: unless, Optional: true})
}

// resource is a class of Flask with a method per verb.
func (d *detector) resource(class entries.Value, paths []entries.Value) {
	for _, p := range paths {
		if route, ok := pathOf(p); ok {
			d.flask(class, route, nil)
		}
	}
}

// flask adds the methods of a class; only are those a route allows, nil for all.
func (d *detector) flask(class entries.Value, path string, only []string) {
	d.method("ANY", path, class, "dispatch_request", "")
	for _, v := range verbs[:5] {
		if only == nil || slices.Contains(only, strings.ToUpper(v)) {
			d.method(strings.ToUpper(v), path, class, v, "")
		}
	}
}

// rule is app.add_url_rule("/x", "name", view, methods=[…]).
func (d *detector) rule(c *entries.Call) {
	view, ok := c.Named["view_func"]
	if !ok && len(c.Args) > 2 {
		view, ok = c.Args[2], true
	}
	if !ok || len(c.Args) == 0 {
		return
	}
	path, known := pathOf(c.Args[0])
	if !known {
		return
	}
	class, function, _ := handler(view)
	if class == nil {
		for _, m := range methods(c) {
			d.add(m, path, entries.Run{Value: function.ID})
		}
		return
	}
	var only []string
	if len(c.Named["methods"].Items) > 0 {
		only = methods(c)
	}
	d.flask(*class, path, only)
}

// hook is a method of a class-based view that Django or its REST framework calls.
type hook struct{ verb, method, unless string }

var (
	// own names are used for nothing else.
	own = []hook{
		{"ANY", "dispatch", ""}, {"POST", "form_valid", ""}, {"POST", "form_invalid", ""},
		{"POST", "perform_create", ""}, {"PUT", "perform_update", ""}, {"DELETE", "perform_destroy", ""},
		{"GET", "get_queryset", ""}, {"GET", "get_object", ""}, {"GET", "get_context_data", ""},
	}
	// A view may have helpers with these names, which run only where it says so itself.
	generic = []hook{
		{"GET", "list", "get"}, {"GET", "retrieve", "get"}, {"POST", "create", "post"},
		{"PUT", "update", "put"}, {"PATCH", "partial_update", "patch"}, {"DELETE", "destroy", "delete"},
	}
	// actions are the routes of a router; one is for the path of a single record.
	actions = []struct {
		verb, method string
		one          bool
	}{{"GET", "list", false}, {"POST", "create", false}, {"GET", "retrieve", true}, {"PUT", "update", true}, {"PATCH", "partial_update", true}, {"DELETE", "destroy", true}}
)

// django is path("x/", view).
func (d *detector) django(c *entries.Call) {
	if len(c.Args) < 2 || c.Args[0].Const == nil {
		return
	}
	if _, ok := included(c); ok {
		return
	}
	prefixes := d.prefixes
	d.prefixes = nil
	for _, p := range prefixes {
		d.view(c, rooted(under(p, *c.Args[0].Const)))
	}
}

// rooted is a path of Django with the slash that it leaves out.
func rooted(path string) string {
	if strings.HasPrefix(path, unknown) {
		return path
	}
	return "/" + strings.TrimPrefix(path, "/")
}

func (d *detector) view(c *entries.Call, path string) {
	class, function, as := handler(c.Args[1])
	if class == nil {
		d.add("ANY", path, entries.Run{Value: function.ID})
		return
	}
	if len(as.Args) == 0 || as.Args[0].Fields == nil {
		for _, h := range own[:1] {
			d.method(h.verb, path, *class, h.method, h.unless)
		}
		for _, v := range verbs[:5] {
			d.method(strings.ToUpper(v), path, *class, v, "")
		}
		for _, h := range slices.Concat(own[1:], generic) {
			d.method(h.verb, path, *class, h.method, h.unless)
		}
		return
	}
	// Orders.as_view({"get": "list"})
	does := as.Args[0].Fields
	runs := map[string]bool{}
	for _, v := range verbs {
		if m, ok := does[v]; ok && m.Const != nil {
			d.method(strings.ToUpper(v), path, *class, *m.Const, "")
			runs[*m.Const] = true
		}
	}
	d.hooks(*class, path, path, func(m string) bool { return runs[m] })
}

// hooks adds what a set of views calls for the actions it has.
func (d *detector) hooks(class entries.Value, many, one string, has func(action string) bool) {
	d.method("ANY", many, class, "dispatch", "")
	for _, h := range []struct{ action, or, verb, path, method string }{
		{"create", "", "POST", many, "perform_create"}, {"update", "partial_update", "PUT", one, "perform_update"}, {"destroy", "", "DELETE", one, "perform_destroy"},
		{"list", "retrieve", "GET", many, "get_queryset"}, {"retrieve", "", "GET", one, "get_object"},
	} {
		if has(h.action) || h.or != "" && has(h.or) {
			d.method(h.verb, h.path, class, h.method, "")
		}
	}
}

// registered are the paths of router.register("orders", Orders), without that of a single
// record.
func (d *detector) registered(f entries.Fact) []string {
	c := f.Call
	if len(c.Args) < 2 {
		return nil
	}
	path, ok := pathOf(c.Args[0])
	if !ok {
		return nil
	}
	if path = strings.Trim(path, "/"); path != "" {
		path += "/"
	}
	var out []string
	for _, p := range d.at.router(f) {
		out = append(out, rooted(under(p, path)))
	}
	return out
}

func (d *detector) register(f entries.Fact) {
	for _, many := range d.registered(f) {
		if d.under == nil {
			d.under = map[string][]string{}
		}
		class := lastName(f.Call.Args[1].Text)
		if !slices.Contains(d.under[class], many) {
			d.under[class] = append(d.under[class], many)
		}
	}
}

func (d *detector) router(f entries.Fact) {
	for _, many := range d.registered(f) {
		one, class := many+"{pk}/", f.Call.Args[1]
		for _, a := range actions {
			path := many
			if a.one {
				path = one
			}
			d.method(a.verb, path, class, a.method, "")
		}
		d.hooks(class, many, one, func(string) bool { return true })
	}
}

// action is a method that @action makes a route of. Its class is registered elsewhere.
func (d *detector) action(f entries.Fact) {
	if f.Decorates == nil || f.In == "" {
		return
	}
	name := f.Decorates.Text
	if v := f.Call.Named["url_path"]; v.Const != nil {
		name = *v.Const
	}
	if f.Call.Named["detail"].Text == "True" {
		name = "{pk}/" + name
	}
	paths := d.under[f.In]
	if len(paths) == 0 {
		paths = []string{unknown + "/"}
	}
	for _, p := range paths {
		for _, m := range methods(f.Call) {
			d.add(m, p+name+"/", entries.Run{Value: f.Decorates.ID})
		}
	}
}

func lastName(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }

// handler is what a view is without the functions around it: a class with the call that
// makes a view of it, or a function.
func handler(v entries.Value) (class *entries.Value, function entries.Value, as *entries.Call) {
	for inner := v; ; {
		c := inner.Call
		switch {
		case c == nil:
			return nil, inner, nil
		case c.Func.Name == "as_view" && c.On != nil:
			return c.On, inner, c
		case len(c.Args) != 1 || c.Args[0].Const != nil:
			return nil, v, nil // what makes it is not known
		}
		inner = c.Args[0]
	}
}

// pathOf is a path as far as it is written there: that of scoped("/x") is "…/x".
func pathOf(v entries.Value) (string, bool) {
	if v.Const != nil {
		return *v.Const, true
	}
	if v.Call != nil && len(v.Call.Args) == 1 && v.Call.Args[0].Const != nil {
		return unknown + *v.Call.Args[0].Const, true
	}
	return "", false
}

// methods are those of a verb, or of methods=[…]; a route without them is for GET.
func methods(c *entries.Call) []string {
	switch c.Func.Name {
	case "route", "api_route", "add_url_rule", "action":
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
