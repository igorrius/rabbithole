package syntax

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// The namespaces of ASP.NET. Projects import them for all files at once, so that a
// file does not say where its names are from: they are told by their names alone.
const (
	aspMvc     = "Microsoft.AspNetCore.Mvc"
	aspBuilder = "Microsoft.AspNetCore.Builder"
)

// csharpFacts finds attributes above methods, [HttpGet("x")], and calls that map a
// path to a function, app.MapGet("/x", List). Within are the attributes of the classes
// around a method, or the groups a path is mapped in; In is "Class.Method".
func (f *facter) csharpFacts(wanted map[entries.Func]bool) []entries.Fact {
	attributes := func(n *ts.Node) (calls []entries.Call, at []*ts.Node) {
		for _, list := range named(n) {
			if f.kind(list) != "attribute_list" {
				continue
			}
			for _, a := range named(list) {
				name := f.calledName(f.field(a, "name"))
				if f.kind(a) != "attribute" || name == nil {
					continue
				}
				if fn := (entries.Func{Pkg: aspMvc, Name: strings.TrimSuffix(f.text(name), "Attribute")}); wanted[fn] {
					calls, at = append(calls, f.csharpCall(fn, a)), append(at, a)
				}
			}
		}
		return calls, at
	}
	groups := f.csharpGroups()
	var out []entries.Fact
	var walk func(n *ts.Node, within []entries.Call, class string)
	walk = func(n *ts.Node, within []entries.Call, class string) {
		switch f.kind(n) {
		case "class_declaration", "record_declaration":
			own, _ := attributes(n)
			within = append(within[:len(within):len(within)], own...)
			if name := f.field(n, "name"); name != nil {
				class = f.text(name)
			}
		case "method_declaration":
			name := f.field(n, "name")
			if name == nil || f.body(n) == nil {
				break
			}
			calls, at := attributes(n)
			for i := range calls {
				out = append(out, entries.Fact{ID: f.id(at[i]), Kind: entries.FactCall, At: f.place(at[i]), Call: &calls[i], Within: within,
					In: class + "." + f.text(name), Decorates: &entries.Value{ID: f.id(name), Text: f.text(name)}})
			}
		case "invocation_expression":
			target := f.field(n, "function")
			if f.kind(target) != "member_access_expression" {
				break
			}
			name := f.calledName(target)
			if name == nil {
				break
			}
			if fn := (entries.Func{Pkg: aspBuilder, Name: f.text(name)}); wanted[fn] {
				if call := f.csharpCall(fn, n); len(call.Args) >= 2 {
					out = append(out, entries.Fact{ID: f.id(name), Kind: entries.FactCall, At: f.place(name), Call: &call, Within: f.csharpWithin(f.field(target, "expression"), groups)})
				}
			}
		}
		for _, c := range named(n) {
			walk(c, within, class)
		}
	}
	walk(f.root, nil, "")
	return out
}

// csharpGroups finds variables that hold a group of paths: var api = app.MapGroup("/api").
func (f *facter) csharpGroups() map[string]*ts.Node {
	out := map[string]*ts.Node{}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if f.kind(n) == "variable_declarator" {
			if list := named(n); len(list) == 2 && f.kind(list[1]) == "invocation_expression" {
				out[f.text(list[0])] = list[1]
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(f.root)
	return out
}

// csharpWithin returns the groups of what a path is mapped on, the outermost first.
func (f *facter) csharpWithin(n *ts.Node, groups map[string]*ts.Node) []entries.Call {
	var out []entries.Call
	for range 50 { // a variable may be made of itself
		if n == nil {
			break
		}
		if f.kind(n) == "identifier" {
			n = groups[f.text(n)]
			continue
		}
		if f.kind(n) != "invocation_expression" {
			break
		}
		target := f.field(n, "function")
		if name := f.calledName(target); name != nil && f.text(name) == "MapGroup" {
			out = append([]entries.Call{f.csharpCall(entries.Func{Pkg: aspBuilder, Name: "MapGroup"}, n)}, out...)
		}
		n = f.field(target, "expression")
	}
	return out
}

func (f *facter) csharpCall(fn entries.Func, n *ts.Node) entries.Call {
	out := entries.Call{Func: fn}
	for _, list := range named(n) {
		if k := f.kind(list); k != "argument_list" && k != "attribute_argument_list" {
			continue
		}
		for _, a := range named(list) {
			parts := named(a)
			switch {
			case isComment(f.kind(a)) || len(parts) == 0:
			case len(parts) == 2 && f.kind(parts[0]) == "identifier": // Name = "x", pattern: "x"
				if out.Named == nil {
					out.Named = map[string]entries.Value{}
				}
				out.Named[f.text(parts[0])] = f.csharpValue(parts[1])
			default:
				out.Args = append(out.Args, f.csharpValue(parts[len(parts)-1]))
			}
		}
	}
	return out
}

func (f *facter) csharpValue(n *ts.Node) entries.Value {
	text := f.text(n)
	if len(text) > maxValueText {
		text = text[:maxValueText] + "…"
	}
	out := entries.Value{ID: f.id(n), Text: text}
	switch f.kind(n) {
	case "string_literal", "verbatim_string_literal":
		s := strings.Trim(strings.TrimPrefix(f.text(n), "@"), `"`)
		out.Const = &s
	case "identifier", "member_access_expression":
		if name := f.calledName(n); name != nil {
			out.ID = f.id(name)
		}
	}
	return out
}
