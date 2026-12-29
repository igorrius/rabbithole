package pyhttpmod

import (
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Routes are registered on objects and in files that get an address of their own
// somewhere else: include("shop.urls") of Django, register_blueprint(bp, url_prefix="/x")
// of Flask, include_router(router, prefix="/x") of FastAPI. What is not known of such an
// address is shown as "…".

// made are the classes whose objects have a prefix or get one.
var made = map[string][]string{
	"fastapi": {"FastAPI", "APIRouter"}, "flask": {"Flask", "Blueprint"}, "flask_smorest": {"Blueprint"},
	"flask_restful": {"Api"}, "flask_restx": {"Api", "Namespace"}, "flask_restplus": {"Api", "Namespace"},
	"rest_framework_nested": {"NestedDefaultRouter", "NestedSimpleRouter"}, "rest_framework_nested.routers": {"NestedDefaultRouter", "NestedSimpleRouter"},
}

// hangers put an object under another one. Their names say enough when it is not known
// what they are called on, which is often a parameter.
var hangers = map[string][]entries.Func{
	"register_blueprint": {{Pkg: "flask", Recv: "Flask"}, {Pkg: "flask", Recv: "Blueprint"}, {Pkg: "flask_smorest", Recv: "Api"}, {Pkg: "flask_smorest", Recv: "Blueprint"}, {}},
	"include_router":     {{Pkg: "fastapi", Recv: "FastAPI"}, {Pkg: "fastapi", Recv: "APIRouter"}, {}},
	"add_namespace":      {{Pkg: "flask_restx", Recv: "Api"}, {Pkg: "flask_restplus", Recv: "Api"}, {}},
	"mount":              {{Pkg: "fastapi", Recv: "FastAPI"}, {Pkg: "fastapi", Recv: "APIRouter"}},
	"init_app":           {{Pkg: "flask_restful", Recv: "Api"}, {Pkg: "flask_restx", Recv: "Api"}, {Pkg: "flask_restplus", Recv: "Api"}},
}

// maxPlaces is how many addresses of one object are told apart.
const maxPlaces = 8

// place is where an object hangs: on another one, with a prefix.
type place struct {
	on     *entries.Value
	prefix *string // nil if it says nothing
}

// prefixes knows where objects and files of routes are found.
type prefixes struct {
	makers map[string]*entries.Call // by the origins of what they have made
	places map[string][]place       // of objects, by origin
	lost   map[string][]place       // by the kind of an object: places of those that are not known
	// includes of Django are the calls of path(…) by the origin of what they include.
	includes map[string][]entries.Fact
	visiting map[string]bool
	known    map[string][]string
}

func newPrefixes(facts []entries.Fact) *prefixes {
	p := &prefixes{makers: map[string]*entries.Call{}, places: map[string][]place{}, lost: map[string][]place{},
		includes: map[string][]entries.Fact{}, visiting: map[string]bool{}, known: map[string][]string{}}
	for _, f := range facts {
		if f.Kind != entries.FactCall {
			continue
		}
		c := f.Call
		switch name := c.Func.Name; {
		case strings.HasPrefix(c.Func.Pkg, "django."):
			if what, ok := included(c); ok && what != "" {
				p.includes[what] = append(p.includes[what], f)
			}
		case name == "init_app":
			if c.On != nil && len(c.Args) > 0 {
				p.hang(c.On.Origin, "", place{on: &c.Args[0]})
			}
		case name == "mount":
			if len(c.Args) > 1 {
				p.hang(c.Args[1].Origin, "", place{on: c.On, prefix: prefix(c.Args[0], true)})
			}
		case hangers[name] != nil:
			what, ok := argument(c, 0, map[string]string{"register_blueprint": "blueprint", "include_router": "router", "add_namespace": "ns"}[name])
			if !ok {
				continue
			}
			key := map[string]string{"register_blueprint": "url_prefix", "include_router": "prefix", "add_namespace": "path"}[name]
			v, given := c.Named[key]
			if !given && name == "add_namespace" && len(c.Args) > 1 {
				v, given = c.Args[1], true
			}
			p.hang(what.Origin, name, place{on: c.On, prefix: prefix(v, given)})
		case name == "namespace":
			p.makers[f.ID] = c
			p.hang(f.ID, "", place{on: c.On})
		case slices.Contains(made[c.Func.Pkg], name):
			p.makers[f.ID] = c
			if name == "Api" {
				if on, ok := argument(c, 0, "app"); ok && on.Text != "None" {
					p.hang(f.ID, "", place{on: &on})
				} else if on, ok := c.Named["blueprint"]; ok {
					p.hang(f.ID, "", place{on: &on})
				}
			}
		}
	}
	return p
}

func (p *prefixes) hang(origin, by string, at place) {
	if origin == "" {
		p.lost[by] = append(p.lost[by], at)
		return
	}
	p.places[origin] = append(p.places[origin], at)
}

// argument is one given by its place or by its name.
func argument(c *entries.Call, at int, name string) (entries.Value, bool) {
	if len(c.Args) > at {
		return c.Args[at], true
	}
	v, ok := c.Named[name]
	return v, ok
}

// prefix is what an argument says, nil if it is not given.
func prefix(v entries.Value, given bool) *string {
	if !given || v.Text == "None" {
		return nil
	}
	path, ok := pathOf(v)
	if !ok {
		path = unknown
	}
	return &path
}

// of returns the prefixes of what is registered on an object.
func (p *prefixes) of(on *entries.Value) []string {
	if on == nil {
		return []string{""}
	}
	if on.Origin == "" {
		// app of "def setup(app)" is what everything hangs on.
		if name := lastName(on.Text); strings.HasSuffix(strings.ToLower(name), "app") || name == "application" {
			return []string{""}
		}
		return []string{unknown}
	}
	return p.top(on.Origin, p.object)
}

// top returns all places of something. What is only found within itself has none that is
// known.
func (p *prefixes) top(origin string, all func(string) []string) []string {
	if list, ok := p.known[origin]; ok {
		return list
	}
	list := p.visit(origin, all)
	if len(p.visiting) > 0 {
		return list
	}
	if len(list) == 0 || len(list) > maxPlaces {
		list = []string{unknown}
	}
	p.known[origin] = list
	return list
}

func (p *prefixes) visit(origin string, all func(string) []string) []string {
	if p.visiting[origin] {
		return nil
	}
	p.visiting[origin] = true
	defer delete(p.visiting, origin)
	var out []string
	for _, s := range all(origin) {
		if !slices.Contains(out, s) && len(out) <= maxPlaces {
			out = append(out, s)
		}
	}
	return out
}

// object returns the prefixes of an object of Flask or FastAPI.
func (p *prefixes) object(origin string) []string {
	var own *string
	kind := ""
	if c := p.makers[origin]; c != nil {
		kind = c.Func.Name
		switch kind {
		case "Namespace", "namespace":
			v, given := c.Named["path"]
			if own = prefix(v, given); own == nil {
				if name, ok := argument(c, 0, "name"); ok {
					own = prefix(name, true)
					*own = "/" + strings.TrimPrefix(*own, "/")
				}
			}
		case "Blueprint":
			v, given := c.Named["url_prefix"]
			own = prefix(v, given)
		default:
			v, given := c.Named["prefix"]
			own = prefix(v, given)
		}
	}
	places := p.places[origin]
	if len(places) == 0 {
		// It may be one of those that are registered in a way that is not understood.
		by := map[string]string{"Blueprint": "register_blueprint", "APIRouter": "include_router", "Namespace": "add_namespace"}[kind]
		if by != "" && slices.ContainsFunc(p.lost[by], func(l place) bool {
			return l.prefix != nil || !slices.Equal(p.of(l.on), []string{""})
		}) {
			return []string{unknown}
		}
		places = []place{{}}
	}
	var out []string
	for _, at := range places {
		last := own
		switch {
		case at.prefix == nil:
		case own == nil || kind == "Blueprint" || kind == "Namespace": // instead of its own
			last = at.prefix
		default:
			both := join(*at.prefix, *own)
			last = &both
		}
		for _, up := range p.of(at.on) {
			if last != nil {
				up = join(up, *last)
			}
			out = append(out, up)
		}
	}
	return out
}

// join puts a path under a prefix, with one slash between them.
func join(prefix, path string) string {
	if path == "" || prefix == "" {
		return prefix + path
	}
	return strings.TrimRight(prefix, "/") + "/" + strings.TrimLeft(path, "/")
}

// included is what path("x/", include(…)) includes, "" if that is not known.
func included(c *entries.Call) (string, bool) {
	if len(c.Args) < 2 {
		return "", false
	}
	v := c.Args[1]
	if v.Call == nil || v.Call.Func.Name != "include" {
		return "", strings.HasPrefix(v.Text, "include(")
	}
	what, ok := argument(v.Call, 0, "arg")
	if !ok {
		return "", true
	}
	if what.Origin == "" && len(what.Items) > 0 { // include((patterns, "name"))
		what = what.Items[0]
	}
	return what.Origin, true
}

// django returns the prefixes of a place among the routes of Django: from what includes
// the list it is in, or its file, and from the include(…) it is written in.
func (p *prefixes) django(f entries.Fact) []string {
	return p.within(f, f.Part)
}

func (p *prefixes) within(f entries.Fact, origin string) []string {
	if len(p.includes[origin]) == 0 {
		origin = f.At.Path
	}
	up := []string{""}
	if len(p.includes[origin]) > 0 {
		up = p.top(origin, p.included)
	}
	inner := ""
	for _, c := range f.Within {
		if c.Func.Name == "i18n_patterns" { // the language, which the default one may not have
			inner = under(inner, unknown+"/")
		} else if _, ok := included(&c); ok && strings.HasPrefix(c.Func.Pkg, "django.") {
			inner = under(inner, includedAt(&c))
		}
	}
	var out []string
	for _, u := range up {
		if u == unknown {
			u += "/"
		}
		out = append(out, under(u, inner))
	}
	return out
}

func (p *prefixes) included(origin string) []string {
	var out []string
	for _, f := range p.includes[origin] {
		for _, up := range p.django(f) {
			out = append(out, under(up, includedAt(f.Call)))
		}
	}
	return out
}

func includedAt(c *entries.Call) string {
	if c.Args[0].Const != nil {
		return *c.Args[0].Const
	}
	return unknown + "/"
}

// under joins paths as Django does: as they are, without the "^" of the inner one.
func under(prefix, path string) string {
	if prefix == "" {
		return path
	}
	return prefix + strings.TrimPrefix(path, "^")
}

// router returns the prefixes of what is registered on a router of Django REST framework.
func (p *prefixes) router(f entries.Fact) []string {
	on := f.Call.On
	if on == nil {
		return p.django(f)
	}
	var out []string
	for _, up := range p.within(f, on.Origin) {
		out = append(out, under(up, p.nested(on.Origin, 0)))
	}
	return out
}

// nested is the path of the records that a nested router is for, as in
// NestedSimpleRouter(router, "orders", lookup="order").
func (p *prefixes) nested(origin string, depth int) string {
	c := p.makers[origin]
	if c == nil || !strings.HasPrefix(c.Func.Name, "Nested") || depth > maxPlaces {
		return ""
	}
	up, ok := argument(c, 0, "parent_router")
	path, known := argument(c, 1, "parent_prefix")
	if !ok || !known {
		return unknown + "/"
	}
	at, lookup := unknown, "nested_1"
	if path.Const != nil {
		at = strings.Trim(*path.Const, "/")
	}
	if v, given := c.Named["lookup"]; given {
		lookup = unknown
		if v.Const != nil {
			lookup = *v.Const
		}
	}
	return p.nested(up.Origin, depth+1) + at + "/{" + lookup + "_pk}/"
}
