package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Where routes of Rust are mounted. Routers and scopes are values: they are put into each
// other with a prefix, given names, returned by functions and handed to them. Here such a
// value is followed within its function, up to what the function returns or registers on
// its parameter. How functions hang together is left to the module, as they are in
// different files.

// rustPlace is where a value with routes ends up.
type rustPlace struct {
	within []entries.Call // the prefixes on the way, the outermost first
	in     string         // the function that returns it or registers it on a parameter
}

// rustVar is a name from where it is given a value to where that ends. A name given
// another value is another one.
type rustVar struct {
	name     string
	from, to uint32
	value    *ts.Node // nil for a parameter
	of       *ts.Node // of which function or closure it is a parameter
}

type rustRoutes struct {
	*facter
	names rustNames
	own   Exports
	vars  map[string][]*rustVar // by name, in the order of the code
	given map[uint32]*rustVar   // by where their values start
	used  map[string][]*ts.Node // identifiers by name
	flows map[*rustVar][]rustPlace
}

func (f *facter) rustRoutes(names rustNames) *rustRoutes {
	r := &rustRoutes{facter: f, names: names, own: f.rustExports(names), vars: map[string][]*rustVar{}, given: map[uint32]*rustVar{}, used: map[string][]*ts.Node{}, flows: map[*rustVar][]rustPlace{}}
	if rustRouting.Match(f.src) {
		r.collect(f.root)
	}
	return r
}

func (r *rustRoutes) add(v *rustVar) {
	r.vars[v.name] = append(r.vars[v.name], v)
	if v.value != nil {
		r.given[v.value.StartByte()] = v
	}
}

// collect notes all names that are given values, in the order of the code.
func (r *rustRoutes) collect(n *ts.Node) {
	for _, c := range named(n) {
		switch r.kind(c) {
		case "identifier":
			if k := r.kind(n); k != "scoped_identifier" && k != "macro_invocation" { // orders::routes and routes![…] are no variables
				r.used[r.text(c)] = append(r.used[r.text(c)], c)
			}
		case "function_item", "closure_expression":
			for _, p := range named(r.field(c, "parameters")) {
				if r.kind(p) == "parameter" {
					p = r.field(p, "pattern")
				}
				if name := r.plainName(p); name != "" {
					r.add(&rustVar{name: name, from: p.EndByte(), to: c.EndByte(), of: c})
				}
			}
		}
		r.collect(c)
		switch r.kind(c) {
		case "let_declaration":
			if name, value := r.plainName(r.field(c, "pattern")), r.field(c, "value"); name != "" {
				r.add(&rustVar{name: name, from: c.EndByte(), to: n.EndByte(), value: value})
			}
		case "assignment_expression":
			if left := r.field(c, "left"); r.kind(left) == "identifier" {
				if v := r.variable(left); v != nil {
					r.add(&rustVar{name: v.name, from: c.EndByte(), to: v.to, value: r.field(c, "right")})
				}
			}
		}
	}
}

// plainName is the name a pattern gives, "" if it gives several.
func (r *rustRoutes) plainName(n *ts.Node) string {
	if n != nil && r.kind(n) == "mut_pattern" {
		n = lastOf(named(n))
	}
	if n == nil || r.kind(n) != "identifier" {
		return ""
	}
	return r.text(n)
}

func lastOf(list []*ts.Node) *ts.Node {
	if len(list) == 0 {
		return nil
	}
	return list[len(list)-1]
}

// variable is what a name stands for at its place, nil for anything but a variable.
func (r *rustRoutes) variable(n *ts.Node) *rustVar {
	at := n.StartByte()
	var out *rustVar
	for _, v := range r.vars[r.text(n)] {
		if v.from <= at && at < v.to && (out == nil || v.from >= out.from) {
			out = v
		}
	}
	return out
}

// flow is where the value of a variable ends up.
func (r *rustRoutes) flow(v *rustVar) []rustPlace {
	if list, ok := r.flows[v]; ok {
		return list
	}
	r.flows[v] = nil // what is registered on it stays where it is
	var out []rustPlace
	for _, n := range r.used[v.name] {
		if r.variable(n) == v {
			out = append(out, r.up(n, nil, false)...)
		}
	}
	r.flows[v] = out
	return out
}

// rustHolds are the methods that put routes under or next to others.
var rustHolds = of("nest", "nest_service", "mount", "merge", "service", "configure", "append", "extend", "push", "attach")

// up follows a value. mounted says that something has held it for its routes: only then
// a way that ends without a function is one.
func (r *rustRoutes) up(n *ts.Node, within []entries.Call, mounted bool) []rustPlace {
	end := func() []rustPlace {
		if mounted {
			return []rustPlace{{within: within}}
		}
		return nil
	}
	hang := func(v *rustVar) []rustPlace {
		if v == nil {
			return end()
		}
		if v.of != nil && r.kind(v.of) == "closure_expression" {
			return r.up(v.of, within, mounted)
		}
		if v.of != nil {
			return []rustPlace{{within: within, in: r.id(r.field(v.of, "name"))}}
		}
		var out []rustPlace
		for _, p := range r.flow(v) {
			out = append(out, rustPlace{within: slices.Concat(p.within, within), in: p.in})
		}
		if out == nil {
			return end()
		}
		return out
	}
	for {
		p := n.Parent()
		if p == nil {
			return end()
		}
		switch r.kind(p) {
		case "arguments":
			call := p.Parent()
			links := r.rustChain(call)
			if last := links[len(links)-1]; last.method != "" {
				if (last.method == "nest" || last.method == "nest_service" || last.method == "mount") && len(last.args) == 2 && sameNode(last.args[1], n) {
					within = slices.Concat([]entries.Call{r.prefix(entries.Func{Name: last.method}, last.args[0])}, within)
				}
				mounted = mounted || rustHolds[last.method]
				within = slices.Concat(r.scope(call), within)
			}
			n = call
			continue
		case "let_declaration", "assignment_expression":
			value := r.field(p, "value")
			if value == nil {
				value = r.field(p, "right")
			}
			if value == nil || !sameNode(value, n) {
				return nil
			}
			return hang(r.given[n.StartByte()])
		case "expression_statement":
			if !strings.HasSuffix(r.text(p), ";") && r.isLast(p) { // if, match and the like
				break
			}
			root := r.start(n)
			switch r.kind(root) {
			case "identifier":
				return hang(r.variable(root))
			case "call_expression": // config(cfg) registers on what it is given
				var out []rustPlace
				for _, a := range named(r.field(root, "arguments")) {
					if a = r.start(a); r.kind(a) == "identifier" {
						if v := r.variable(a); v != nil {
							out = append(out, hang(v)...)
						}
					}
				}
				if len(out) > 0 {
					return out
				}
			}
			return end()
		case "block":
			if !r.isLast(n) {
				return end()
			}
		case "function_item":
			return []rustPlace{{within: within, in: r.id(r.field(p, "name"))}}
		case "return_expression":
			for p != nil && r.kind(p) != "function_item" && r.kind(p) != "closure_expression" && r.kind(p) != "async_block" {
				n, p = p, p.Parent()
			}
			if p == nil {
				return end()
			}
			if r.kind(p) != "function_item" {
				n = p
			}
			continue
		case "if_expression", "while_expression", "match_expression", "for_expression":
			for _, field := range []string{"condition", "value"} {
				if c := r.field(p, field); c != nil && sameNode(c, n) {
					return nil
				}
			}
		case "source_file", "const_item", "static_item", "declaration_list":
			return end()
		case "parameters", "parameter", "closure_parameters", "binary_expression", "let_condition", "unary_expression":
			return nil
		}
		n = p
	}
}

func sameNode(a, b *ts.Node) bool {
	return a.StartByte() == b.StartByte() && a.EndByte() == b.EndByte()
}

// isLast reports whether a node is the last one of its block, which is its value.
func (r *rustRoutes) isLast(n *ts.Node) bool {
	list := slices.DeleteFunc(named(n.Parent()), func(c *ts.Node) bool { return isComment(r.kind(c)) })
	return len(list) > 0 && sameNode(list[len(list)-1], n)
}

// start is what a chain of calls begins with: the call of a function, or a name.
func (r *rustRoutes) start(n *ts.Node) *ts.Node {
	for {
		next := n
		switch r.kind(n) {
		case "call_expression":
			if callee := r.field(n, "function"); callee != nil && r.kind(callee) == "field_expression" {
				next = r.field(callee, "value")
			}
		case "field_expression":
			next = r.field(n, "value")
		case "reference_expression":
			next = r.field(n, "value")
		case "try_expression", "await_expression", "parenthesized_expression":
			next = firstOf(named(n))
		}
		if next == nil || next == n {
			return n
		}
		n = next
	}
}

// made is the call a chain begins with, also if its value was given a name before.
func (r *rustRoutes) made(n *ts.Node) *ts.Node {
	for n = r.start(n); r.kind(n) == "identifier"; n = r.start(n) {
		v := r.variable(n)
		if v == nil || v.value == nil {
			break
		}
		n = v.value
	}
	return n
}

// scope is the prefix of what is registered in a chain that begins with scope("/x").
func (r *rustRoutes) scope(call *ts.Node) []entries.Call {
	root := r.made(call)
	if r.kind(root) != "call_expression" {
		return nil
	}
	callee, args := r.field(root, "function"), named(r.field(root, "arguments"))
	if callee == nil || len(args) != 1 {
		return nil
	}
	fn := r.names.resolve(r.text(callee), map[entries.Func]bool{rustScope: true})
	made := fn.Name == "new" && (fn.Pkg == "actix_web::Scope" || fn.Pkg == "actix_web::web::Scope")
	if fn != rustScope && !made {
		return nil
	}
	return []entries.Call{r.prefix(rustScope, args[0])}
}

var (
	rustScope    = entries.Func{Pkg: "actix_web::web", Name: "scope"}
	rustResource = entries.Func{Pkg: "actix_web::web", Name: "resource"}
)

func (r *rustRoutes) prefix(fn entries.Func, n *ts.Node) entries.Call {
	text := r.path(n, 0)
	return entries.Call{Func: fn, Args: []entries.Value{{ID: r.id(n), Text: r.text(n), Const: &text}}}
}

// rustUnknown stands for a part of a path that is only known when the program runs.
const rustUnknown = "…"

var rustHole = regexp.MustCompile(`\{\{|\}\}|\{[^{}]*\}`)

// path is the text of an expression, as far as it is known.
func (r *rustRoutes) path(n *ts.Node, depth int) string {
	if s, ok := r.rustString(n); ok {
		return s
	}
	if n == nil || depth > 6 {
		return rustUnknown
	}
	switch r.kind(n) {
	case "reference_expression":
		return r.path(r.field(n, "value"), depth+1)
	case "parenthesized_expression", "unary_expression":
		return r.path(firstOf(named(n)), depth+1)
	case "identifier", "scoped_identifier":
		if r.kind(n) == "identifier" {
			if v := r.variable(n); v != nil {
				return r.path(v.value, depth+1)
			}
		}
		if m, ok := r.item(r.text(n), n); ok && m.Const != nil {
			return *m.Const
		}
	case "call_expression":
		callee := r.field(n, "function")
		if callee == nil || r.kind(callee) != "field_expression" {
			break
		}
		value := r.field(callee, "value")
		switch r.text(r.field(callee, "field")) {
		case "to_string", "to_owned", "as_str", "as_ref", "into", "clone":
			return r.path(value, depth+1)
		case "concat":
			if r.kind(value) == "array_expression" {
				out := ""
				for _, part := range named(value) {
					out += r.path(part, depth+1)
				}
				return strings.ReplaceAll(out, rustUnknown+rustUnknown, rustUnknown)
			}
		}
	case "macro_invocation":
		if r.text(r.field(n, "macro")) == "format" {
			if format, ok := r.rustString(firstOf(named(lastOf(named(n))))); ok {
				return rustHole.ReplaceAllStringFunc(format, func(s string) string {
					switch s {
					case "{{", "}}":
						return s[:1]
					}
					return rustUnknown
				})
			}
		}
	}
	return rustUnknown
}

// item finds a function or a constant by its path, as it is written at a place.
func (r *rustRoutes) item(path string, at *ts.Node) (Made, bool) {
	inner, typ := r.around(at)
	path = strings.Join(strings.Fields(path), "")
	if i := strings.Index(path, "::<"); i >= 0 { // build::<S>
		path = path[:i]
	}
	if rest, ok := strings.CutPrefix(path, "Self::"); ok {
		if typ == "" {
			return Made{}, false
		}
		path = typ + "::" + rest
	}
	fn := r.names.resolve(path, nil)
	if fn.Pkg != "" {
		path = fn.Pkg + "::" + fn.Name
	} else {
		path = fn.Name
	}
	// Paths are seen from the module in the file they stand in.
	here, relative := strings.CutPrefix(path, "self::")
	for strings.HasPrefix(here, "super::") && len(inner) > 0 {
		here, inner, relative = here[len("super::"):], inner[:len(inner)-1], true
	}
	if !strings.HasPrefix(here, "super::") && !strings.HasPrefix(here, "crate::") {
		key := strings.Join(append(slices.Clone(inner), here), "::")
		if m, ok := r.own.Names[key]; ok {
			return m, true
		}
		if m, ok := r.own.Names[here]; ok && !relative { // use super::*
			return m, true
		}
		if relative {
			path = "self::" + key
		}
	}
	if r.from == nil {
		return Made{}, false
	}
	fn = splitRust(path)
	return r.from(fn.Pkg, fn.Name)
}

// around tells which modules of the file a node is in, and in the methods of which type.
func (r *rustRoutes) around(n *ts.Node) (inner []string, typ string) {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch r.kind(p) {
		case "mod_item":
			inner = append(inner, r.text(r.field(p, "name")))
		case "impl_item":
			if typ == "" {
				typ = r.implOf(p)
			}
		}
	}
	slices.Reverse(inner)
	return inner, typ
}

func (v *view) implOf(n *ts.Node) string {
	t := v.field(n, "type")
	if t == nil {
		return ""
	}
	name, _, _ := strings.Cut(rustTyped(v.text(t)), "<")
	return name
}

var (
	// rustRouting is found in every file that has to do with routes.
	rustRouting = regexp.MustCompile(`\b(Router|[Rr]outes?|Scope|Rocket|AdHoc|ServiceConfig|nest|mount|configure|service)\b`)
	// rustGives is the head of a function that may return routes or register them.
	rustGives  = regexp.MustCompile(`(Router|Route|Scope|Resource|Rocket|AdHoc|ServiceConfig|Service|App)\b|->\s*(_|impl\b)`)
	rustRemark = regexp.MustCompile(`//[^\n]*`)
	rustWord   = regexp.MustCompile(`^\w+(::\w+)*$`)
)

// mounts are the places where functions are mounted: those that return routes or
// register them, and handlers with an attribute.
func (r *rustRoutes) mounts() []entries.Fact {
	var out []entries.Fact
	heads := map[string]bool{} // by the ID of a function
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		mention := func(path string, at *ts.Node) {
			m, ok := r.item(path, at)
			if !ok || m.At == "" {
				return
			}
			for _, p := range r.up(at, nil, false) {
				if p.in != "" && len(p.within) == 0 && !heads[p.in] {
					continue // some other function calls it
				}
				out = append(out, entries.Fact{ID: r.id(at), Kind: entries.FactMount, At: r.place(at), Value: &entries.Value{ID: r.id(at), Text: path, Origin: m.At}, Within: p.within, Part: p.in})
			}
		}
		for _, c := range r.withoutTests(n) {
			switch r.kind(c) {
			case "function_item":
				if name, body := r.field(c, "name"), r.field(c, "body"); name != nil && body != nil {
					heads[r.id(name)] = rustGives.Match(r.src[c.StartByte():body.StartByte()])
				}
			case "call_expression":
				callee := r.field(c, "function")
				if callee == nil {
					break
				}
				if r.kind(callee) != "field_expression" {
					mention(r.text(callee), c)
				} else if name := r.text(r.field(callee, "field")); !rustHolds[name] {
					// self.orders(), Orders::new(db).router()
					root := r.made(r.field(callee, "value"))
					if r.kind(root) == "self" {
						mention("Self::"+name, c)
					} else if r.kind(root) == "call_expression" {
						if fn := splitRust(r.text(r.field(root, "function"))); fn.Pkg != "" {
							mention(fn.Pkg+"::"+name, c)
						}
					}
				}
				if links := r.rustChain(c); rustHolds[links[len(links)-1].method] {
					for _, a := range links[len(links)-1].args {
						if k := r.kind(a); k == "scoped_identifier" || k == "identifier" && r.variable(a) == nil {
							mention(r.text(a), a)
						}
					}
				}
			case "macro_invocation":
				name := lastName(r.text(r.field(c, "macro")))
				if name != "routes" && !strings.HasSuffix(name, "_routes") {
					break
				}
				list := blockComment.ReplaceAllString(rustRemark.ReplaceAllString(r.text(lastOf(named(c))), ""), "")
				for _, path := range strings.Split(strings.Trim(list, "[](){} \t\r\n"), ",") {
					if path = strings.Join(strings.Fields(path), ""); rustWord.MatchString(path) {
						mention(path, c)
					}
				}
			}
			walk(c)
		}
	}
	walk(r.root)
	return out
}

// withoutTests are the children of a node without the parts that are tests.
func (v *view) withoutTests(n *ts.Node) []*ts.Node {
	var out, lead []*ts.Node
	for _, c := range named(n) {
		switch kind := v.kind(c); {
		case kind == "attribute_item":
			lead = append(lead, c)
			out = append(out, c)
			continue
		case isComment(kind):
			continue
		case v.rustTested(lead):
			out = out[:len(out)-len(lead)]
		default:
			out = append(out, c)
		}
		lead = nil
	}
	return out
}

func splitRust(p string) entries.Func {
	i := strings.LastIndex(p, "::")
	if i < 0 {
		return entries.Func{Name: p}
	}
	return entries.Func{Pkg: p[:i], Name: p[i+2:]}
}

// rustAllMacros is the name for the macros of a library that #[macro_use] in the root of a
// crate gives to all of its files.
const rustAllMacros = "*!"

var rustMacroUse = regexp.MustCompile(`^#\[\s*macro_use\b`)

// rustExports are the functions and texts of a file by their paths in it, such as
// "Orders::router", and the names it uses.
func (f *facter) rustExports(names rustNames) Exports {
	out := Exports{Names: map[string]Made{}, Imports: map[string]entries.Func{}, Stars: names.globs}
	for name, full := range names.names {
		out.Imports[name] = splitRust(full)
	}
	var walk func(n *ts.Node, prefix string)
	walk = func(n *ts.Node, prefix string) {
		all := false
		for _, c := range named(n) {
			name := f.field(c, "name")
			switch f.kind(c) {
			case "attribute_item":
				all = all || rustMacroUse.MatchString(f.text(c))
				continue
			case "extern_crate_declaration":
				if all {
					out.Names[f.text(name)+"::"+rustAllMacros] = Made{}
				}
			case "function_item":
				out.Names[prefix+f.text(name)] = Made{At: f.id(name)}
			case "const_item", "static_item":
				if text, ok := f.rustString(f.field(c, "value")); ok {
					out.Names[prefix+f.text(name)] = Made{Const: &text}
				}
			case "mod_item":
				walk(f.field(c, "body"), prefix+f.text(name)+"::")
			case "impl_item":
				walk(f.field(c, "body"), prefix+f.implOf(c)+"::")
			}
			all = false
		}
	}
	walk(f.root, "")
	return out
}
