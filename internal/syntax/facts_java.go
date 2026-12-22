package syntax

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// javaFacts finds annotations above methods: @GetMapping("/x"). Those of the classes
// around them are in Within, the outermost first. Methods without a body are left out:
// in an interface the same annotations describe a client.
func (f *facter) javaFacts(wanted map[entries.Func]bool) []entries.Fact {
	names, globs := f.javaImports()
	resolve := func(name string) (entries.Func, bool) {
		full := func(p string) entries.Func {
			i := strings.LastIndexByte(p, '.')
			return entries.Func{Pkg: p[:max(i, 0)], Name: p[i+1:]}
		}
		if strings.Contains(name, ".") {
			return full(name), wanted[full(name)]
		}
		if p, ok := names[name]; ok {
			return full(p), wanted[full(p)]
		}
		for _, g := range globs {
			if fn := (entries.Func{Pkg: g, Name: name}); wanted[fn] {
				return fn, true
			}
		}
		return entries.Func{}, false
	}
	type annotation struct {
		at   *ts.Node
		call entries.Call
	}
	annotations := func(n *ts.Node) (out []annotation) {
		for _, m := range named(n) {
			if f.kind(m) != "modifiers" {
				continue
			}
			for _, a := range named(m) {
				name := f.field(a, "name")
				if name == nil {
					continue
				}
				if fn, ok := resolve(f.text(name)); ok {
					out = append(out, annotation{at: a, call: f.javaCall(fn, a)})
				}
			}
		}
		return out
	}
	var out []entries.Fact
	var walk func(n *ts.Node, within []entries.Call)
	walk = func(n *ts.Node, within []entries.Call) {
		switch f.kind(n) {
		case "class_declaration", "record_declaration", "enum_declaration":
			within = within[:len(within):len(within)]
			for _, a := range annotations(n) {
				within = append(within, a.call)
			}
		case "method_declaration":
			name := f.field(n, "name")
			if name == nil || f.field(n, "body") == nil {
				break
			}
			for _, a := range annotations(n) {
				out = append(out, entries.Fact{ID: f.id(a.at), Kind: entries.FactCall, At: f.place(a.at), Call: &a.call, Within: within,
					Decorates: &entries.Value{ID: f.id(name), Text: f.text(name)}})
			}
		}
		for _, c := range named(n) {
			walk(c, within)
		}
	}
	walk(f.root, nil)
	return out
}

func (f *facter) javaCall(fn entries.Func, n *ts.Node) entries.Call {
	out := entries.Call{Func: fn}
	for _, a := range named(f.field(n, "arguments")) {
		switch kind := f.kind(a); {
		case kind == "element_value_pair":
			if key, value := f.field(a, "key"), f.field(a, "value"); key != nil && value != nil {
				if out.Named == nil {
					out.Named = map[string]entries.Value{}
				}
				out.Named[f.text(key)] = f.javaValue(value)
			}
		case !isComment(kind):
			out.Args = append(out.Args, f.javaValue(a))
		}
	}
	return out
}

func (f *facter) javaValue(n *ts.Node) entries.Value {
	text := f.text(n)
	if len(text) > maxValueText {
		text = text[:maxValueText] + "…"
	}
	out := entries.Value{ID: f.id(n), Text: text}
	switch f.kind(n) {
	case "string_literal":
		if s := f.text(n); !strings.HasPrefix(s, `"""`) {
			s = strings.ReplaceAll(strings.Trim(s, `"`), `\\`, `\`)
			out.Const = &s
		}
	case "element_value_array_initializer":
		for _, c := range named(n) {
			if !isComment(f.kind(c)) {
				out.Items = append(out.Items, f.javaValue(c))
			}
		}
	}
	return out
}

// javaImports returns the full names of imported types, and packages of which all are.
func (f *facter) javaImports() (names map[string]string, globs []string) {
	names = map[string]string{}
	for _, st := range named(f.root) {
		if f.kind(st) != "import_declaration" {
			continue
		}
		list := named(st)
		if len(list) == 0 {
			continue
		}
		full := f.text(list[0])
		if f.kind(list[len(list)-1]) == "asterisk" {
			globs = append(globs, full)
			continue
		}
		names[full[strings.LastIndexByte(full, '.')+1:]] = full
	}
	return names, globs
}
