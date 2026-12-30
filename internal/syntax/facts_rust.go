package syntax

import (
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// rustFacts finds HTTP routes in Rust. They are registered in two ways: by an
// attribute above a function, #[get("/x")], and by a path with a chain of calls,
// .route("/x", get(list).post(create)). For the second each link of the chain is a
// fact: a call of the function the chain begins with, such as post of axum::routing,
// with the path as its Key. One that is mounted at several places is a fact for each.
func (f *facter) rustFacts(wanted map[entries.Func]bool, mounts bool) []entries.Fact {
	names := f.rustNames()
	routes := f.rustRoutes(names)
	var out []entries.Fact
	var places []rustPlace // of the route that is being read
	add := func(at *ts.Node, fn entries.Func, path, run *ts.Node) {
		if !wanted[fn] || run == nil {
			return
		}
		text := routes.path(path, 0)
		if strings.Contains(text, rustUnknown) {
			return
		}
		key := entries.Value{ID: f.id(path), Text: f.text(path), Const: &text}
		for _, p := range places {
			out = append(out, entries.Fact{ID: f.id(at), Kind: entries.FactCall, At: f.place(at), Key: &key, Call: &entries.Call{Func: fn, Args: []entries.Value{f.rustValue(run)}}, Within: p.within, Part: p.in})
		}
	}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		children := f.withoutTests(n)
		for i, c := range children {
			switch f.kind(c) {
			case "attribute_item":
				fn, path := f.rustAttribute(c, names, wanted)
				if def := after(f.view, children[i+1:]); path != nil && def != nil {
					text, _ := f.rustString(path)
					name := f.field(def, "name")
					key := entries.Value{ID: f.id(path), Text: f.text(path), Const: &text}
					out = append(out, entries.Fact{ID: f.id(c), Kind: entries.FactCall, At: f.place(c), Key: &key, Call: &entries.Call{Func: fn},
						Decorates: &entries.Value{ID: f.id(name), Text: f.text(name)}})
				}
			case "call_expression":
				links := f.rustChain(c)
				last := links[len(links)-1]
				var path *ts.Node
				var chain []rustLink
				switch {
				case last.method == "route" && len(last.args) == 2:
					path, chain = last.args[0], f.rustChain(last.args[1])
				case last.method == "route" && len(last.args) == 1 && len(links[0].args) == 1 && names.resolve(links[0].path, map[entries.Func]bool{rustResource: true}) == rustResource:
					path, chain = links[0].args[0], f.rustChain(last.args[0])
				}
				if len(chain) == 0 {
					break
				}
				first := names.resolve(chain[0].path, wanted)
				if places = routes.up(c, routes.scope(c), true); len(places) == 0 {
					places = []rustPlace{{}}
				}
				if len(chain[0].args) == 1 {
					add(chain[0].at, first, path, chain[0].args[0])
				}
				for _, l := range chain[1:] {
					switch {
					case len(l.args) != 1:
					case l.method == "to": // web::get().to(list)
						add(l.at, first, path, l.args[0])
					default: // get(list).post(create)
						add(l.at, entries.Func{Pkg: first.Pkg, Name: l.method}, path, l.args[0])
					}
				}
			}
			walk(c)
		}
	}
	walk(f.root)
	if mounts && rustRouting.Match(f.src) {
		out = append(out, routes.mounts()...)
	}
	return out
}

// after returns the function that attributes stand above.
func after(v *view, rest []*ts.Node) *ts.Node {
	for _, n := range rest {
		switch kind := v.kind(n); {
		case kind == "function_item":
			return n
		case kind != "attribute_item" && !isComment(kind):
			return nil
		}
	}
	return nil
}

func (f *facter) rustAttribute(n *ts.Node, names rustNames, wanted map[entries.Func]bool) (entries.Func, *ts.Node) {
	for _, a := range named(n) {
		parts := named(a)
		if f.kind(a) != "attribute" || len(parts) != 2 || f.kind(parts[1]) != "token_tree" {
			continue
		}
		fn := names.resolve(f.text(parts[0]), wanted)
		if fn.Pkg == "" && f.from != nil {
			for w := range wanted {
				if w.Name != fn.Name {
					continue
				}
				if _, ok := f.from("crate::"+w.Pkg, rustAllMacros); ok {
					fn = w
					break
				}
			}
		}
		args := named(parts[1])
		if !wanted[fn] || len(args) == 0 {
			continue
		}
		if _, ok := f.rustString(args[0]); ok {
			return fn, args[0]
		}
	}
	return entries.Func{}, nil
}

// rustLink is one call of a chain: the first has a path, the others a method.
type rustLink struct {
	path, method string
	at           *ts.Node // its name
	args         []*ts.Node
}

// rustChain takes a(x).b(y).c(z) apart, in the order of the code; there is always one.
func (f *facter) rustChain(n *ts.Node) []rustLink {
	var out []rustLink
	for n != nil && f.kind(n) == "call_expression" {
		callee := f.field(n, "function")
		args := slices.DeleteFunc(named(f.field(n, "arguments")), func(a *ts.Node) bool { return isComment(f.kind(a)) })
		if callee == nil {
			break
		}
		if f.kind(callee) != "field_expression" {
			out = append(out, rustLink{path: f.text(callee), at: callee, args: args})
			n = nil
			break
		}
		name := f.field(callee, "field")
		if name == nil {
			break
		}
		out = append(out, rustLink{method: f.text(name), at: name, args: args})
		n = f.field(callee, "value")
	}
	if n != nil || len(out) == 0 { // it begins with a value, such as a router in a variable
		out = append(out, rustLink{})
	}
	slices.Reverse(out)
	return out
}

func (f *facter) rustString(n *ts.Node) (string, bool) {
	if n == nil || f.kind(n) != "string_literal" && f.kind(n) != "raw_string_literal" {
		return "", false
	}
	return strings.Trim(strings.TrimLeft(f.text(n), "r#"), `"#`), true
}

// rustValue is a handler: a closure, or a function whose name the ID points to.
func (f *facter) rustValue(n *ts.Node) entries.Value {
	text := f.text(n)
	if len(text) > maxValueText {
		text = text[:maxValueText] + "…"
	}
	if name := f.calledName(n); name != nil {
		return entries.Value{ID: f.id(name), Text: text}
	}
	return entries.Value{ID: f.id(n), Text: text}
}

// rustNames are the names a file has made its own.
type rustNames struct {
	names map[string]string // to full paths
	globs []string          // modules of which all names are used
}

func (f *facter) rustNames() rustNames {
	out := rustNames{names: map[string]string{}}
	join := func(a, b string) string {
		if a == "" {
			return b
		}
		return a + "::" + b
	}
	last := func(p string) string { return p[strings.LastIndexByte(p, ':')+1:] }
	var use func(n *ts.Node, prefix string)
	use = func(n *ts.Node, prefix string) {
		text := f.text(n)
		switch f.kind(n) {
		case "identifier", "scoped_identifier":
			out.names[last(text)] = join(prefix, text)
		case "self": // use axum::routing::{self, get}
			out.names[last(prefix)] = prefix
		case "use_as_clause":
			if path, alias := f.field(n, "path"), f.field(n, "alias"); path != nil && alias != nil {
				out.names[f.text(alias)] = join(prefix, f.text(path))
			}
		case "use_wildcard":
			if list := named(n); len(list) > 0 {
				out.globs = append(out.globs, join(prefix, f.text(list[0])))
			} else if prefix != "" {
				out.globs = append(out.globs, prefix)
			}
		case "scoped_use_list":
			if path := f.field(n, "path"); path != nil {
				prefix = join(prefix, f.text(path))
			}
			use(f.field(n, "list"), prefix)
		case "use_list":
			for _, c := range named(n) {
				use(c, prefix)
			}
		}
	}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		for _, c := range named(n) {
			switch f.kind(c) {
			case "use_declaration":
				if arg := f.field(c, "argument"); arg != nil {
					use(arg, "")
				}
			case "extern_crate_declaration": // #[macro_use] extern crate rocket;
				if name := f.field(c, "name"); name != nil {
					out.globs = append(out.globs, f.text(name))
				}
			default:
				walk(c)
			}
		}
	}
	walk(f.root)
	return out
}

// resolve gives a path in the code its full name. One that may come from a module of
// which all names are used is taken from there if it is wanted.
func (r rustNames) resolve(path string, wanted map[entries.Func]bool) entries.Func {
	first, rest, more := strings.Cut(strings.TrimPrefix(path, "::"), "::")
	if full, ok := r.names[first]; ok {
		if more {
			full += "::" + rest
		}
		return splitRust(full)
	}
	for _, g := range r.globs {
		if fn := splitRust(g + "::" + path); wanted[fn] {
			return fn
		}
	}
	return splitRust(path)
}
