package syntax

import (
	"slices"
	"strconv"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// Facts for entry point modules, from the syntax alone: which module a name is
// imported from is written in the file. So far for TypeScript and JavaScript (ES
// modules, JSX), Python (imports, decorators), PHP, and Rust, Java and C# in files of their own.

// Facts returns the calls and elements of a file that the interests ask for, in the
// order of the code. IDs of values are "path:offset" of their name.
func (g *Grammar) Facts(path string, src []byte, in entries.Interests) ([]entries.Fact, error) {
	calls := map[entries.Func]bool{}
	for _, f := range in.Calls {
		calls[f] = true
	}
	elements := map[entries.Func]bool{}
	for _, f := range in.Elements {
		elements[f] = true
	}
	var out []entries.Fact
	err := g.parse(path, src, func(v *view) {
		switch f := (&facter{view: v, path: path}); g.id {
		case "rs":
			out = f.rustFacts(calls)
			return
		case "java":
			out = f.javaFacts(calls)
			return
		case "cs":
			out = f.csharpFacts(calls)
			return
		}
		f := &facter{view: v, path: path, imports: v.imports()}
		f.values = f.made()
		var walk func(n *ts.Node, parent string)
		walk = func(n *ts.Node, parent string) {
			kind := v.kind(n)
			if isComment(kind) {
				return
			}
			if field, ok := v.g.calls[kind]; ok {
				if fn, ok := f.imported(v.field(n, field)); ok && calls[fn] {
					fact := entries.Fact{ID: f.id(n), Kind: entries.FactCall, At: f.place(n), Call: f.call(fn, n)}
					if kind := v.kind(n.Parent()); kind == "decorator" {
						if def := v.field(n.Parent().Parent(), "definition"); def != nil {
							if name := v.field(def, "name"); name != nil {
								fact.Decorates = &entries.Value{ID: f.id(name), Text: v.text(name)}
							}
						}
					}
					out = append(out, fact)
				}
			}
			switch kind {
			case "scoped_call_expression": // Route::get(…) of PHP
				if class, ok := f.imports[f.text(v.field(n, "scope"))]; ok && class.Name != "*" {
					fn := entries.Func{Pkg: class.Pkg, Recv: class.Name, Name: f.text(v.field(n, "name"))}
					if calls[fn] {
						out = append(out, entries.Fact{ID: f.id(n), Kind: entries.FactCall, At: f.place(n), Call: f.call(fn, n)})
					}
				}
			case "attribute": // #[Route('/x')] of PHP stands above a method
				if fn, ok := f.imports[f.text(v.field(n, "name"))]; ok && calls[fn] {
					fact := entries.Fact{ID: f.id(n), Kind: entries.FactCall, At: f.place(n), Call: f.call(fn, n)}
					if p := n.Parent(); p != nil && p.Parent() != nil && p.Parent().Parent() != nil {
						if name := v.field(p.Parent().Parent(), "name"); name != nil {
							fact.Decorates = &entries.Value{ID: f.id(name), Text: v.text(name)}
						}
					}
					out = append(out, fact)
				}
			case "jsx_element", "jsx_self_closing_element":
				tag := n
				if kind == "jsx_element" {
					tag = v.field(n, "open_tag")
				}
				if fn, ok := f.imported(v.field(tag, "name")); ok && elements[fn] {
					fact := entries.Fact{ID: f.id(n), Kind: entries.FactElement, At: f.place(n), Type: fn.Pkg + "." + fn.Name, Fields: f.attributes(tag), Parent: parent}
					out = append(out, fact)
					parent = fact.ID
				}
			}
			for _, c := range named(n) {
				walk(c, parent)
			}
		}
		walk(v.root, "")
	})
	return out, err
}

type facter struct {
	*view
	path    string
	imports map[string]entries.Func // local name to the module and the name there; "*" for all of it
	values  map[string]entries.Func // variables of the file made by a function of a module
}

// made finds variables made by an imported function: app = express() gives app the
// function "default" of "express".
func (f *facter) made() map[string]entries.Func {
	out := map[string]entries.Func{}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if kind := f.kind(n); kind == "variable_declarator" || kind == "assignment" {
			name, value := f.field(n, "name"), f.field(n, "value")
			if kind == "assignment" {
				name, value = f.field(n, "left"), f.field(n, "right")
			}
			for value != nil && f.kind(value) == "await_expression" {
				list := named(value)
				if len(list) == 0 {
					break
				}
				value = list[0]
			}
			if field, call := f.g.calls[f.kind(value)]; name != nil && value != nil && f.kind(name) == "identifier" && call {
				if fn, ok := f.imported(f.field(value, field)); ok {
					out[f.text(name)] = fn
				}
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(f.root)
	return out
}

// phpImports reads "use A\\B\\C as D;": D, or C, stands for class C of namespace A\\B.
func (v *view) phpImports(out map[string]entries.Func) {
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		for _, c := range named(n) {
			switch v.kind(c) {
			case "namespace_use_clause":
				list := named(c)
				if len(list) == 0 {
					continue
				}
				full := strings.TrimPrefix(v.text(list[0]), "\\")
				i := strings.LastIndexByte(full, '\\')
				local := full[i+1:]
				if len(list) > 1 {
					local = v.text(list[len(list)-1])
				}
				out[local] = entries.Func{Pkg: full[:max(i, 0)], Name: full[i+1:]}
			case "namespace_use_declaration", "namespace_definition", "compound_statement", "namespace_use_group":
				walk(c)
			}
		}
	}
	walk(v.root)
}

// pythonImports reads "import a.b as c" and "from a.b import c as d".
func (v *view) pythonImports(out map[string]entries.Func) {
	for _, st := range named(v.root) {
		switch v.kind(st) {
		case "import_statement":
			for _, c := range named(st) {
				switch v.kind(c) {
				case "dotted_name":
					module := v.text(c)
					out[module[:strings.IndexByte(module+".", '.')]] = entries.Func{Pkg: module, Name: "*"}
				case "aliased_import":
					if name, alias := v.field(c, "name"), v.field(c, "alias"); name != nil && alias != nil {
						out[v.text(alias)] = entries.Func{Pkg: v.text(name), Name: "*"}
					}
				}
			}
		case "import_from_statement":
			module := v.field(st, "module_name")
			if module == nil {
				continue
			}
			for _, c := range named(st) {
				if c == module {
					continue
				}
				switch v.kind(c) {
				case "dotted_name":
					out[v.text(c)] = entries.Func{Pkg: v.text(module), Name: v.text(c)}
				case "aliased_import":
					if name, alias := v.field(c, "name"), v.field(c, "alias"); name != nil && alias != nil {
						out[v.text(alias)] = entries.Func{Pkg: v.text(module), Name: v.text(name)}
					}
				}
			}
		}
	}
}

// call describes a call: arguments given by name apart from the others.
func (f *facter) call(fn entries.Func, n *ts.Node) *entries.Call {
	out := &entries.Call{Func: fn}
	args := f.field(n, "arguments")
	if args == nil {
		args = f.field(n, "argument_list")
	}
	if args == nil && f.kind(n) == "attribute" {
		for _, c := range named(n) {
			if f.kind(c) == "arguments" {
				args = c
			}
		}
	}
	for _, a := range named(args) {
		if f.kind(a) == "argument" { // PHP: a value, or a name and a value
			list := named(a)
			if len(list) == 2 && f.kind(list[0]) == "name" {
				if out.Named == nil {
					out.Named = map[string]entries.Value{}
				}
				out.Named[f.text(list[0])] = f.value(list[1])
				continue
			}
			if len(list) == 1 {
				a = list[0]
			}
		}
		if f.kind(a) == "keyword_argument" {
			if out.Named == nil {
				out.Named = map[string]entries.Value{}
			}
			out.Named[f.text(f.field(a, "name"))] = f.value(f.field(a, "value"))
			continue
		}
		out.Args = append(out.Args, f.value(a))
	}
	return out
}

// imports reads the imports of a file.
func (v *view) imports() map[string]entries.Func {
	out := map[string]entries.Func{}
	v.pythonImports(out)
	v.phpImports(out)
	for _, st := range named(v.root) {
		if v.kind(st) != "import_statement" {
			continue
		}
		src := v.field(st, "source")
		if src == nil {
			continue
		}
		module := strings.Trim(v.text(src), "\"'`")
		for _, c := range named(st) {
			if v.kind(c) != "import_clause" {
				continue
			}
			for _, part := range named(c) {
				switch v.kind(part) {
				case "identifier": // default
					out[v.text(part)] = entries.Func{Pkg: module, Name: "default"}
				case "namespace_import":
					for _, id := range named(part) {
						out[v.text(id)] = entries.Func{Pkg: module, Name: "*"}
					}
				case "named_imports":
					for _, spec := range named(part) {
						name, alias := v.field(spec, "name"), v.field(spec, "alias")
						if name == nil {
							continue
						}
						local := name
						if alias != nil {
							local = alias
						}
						out[v.text(local)] = entries.Func{Pkg: module, Name: v.text(name)}
					}
				}
			}
		}
	}
	return out
}

// imported tells which imported function a name or "ns.name" is.
func (f *facter) imported(n *ts.Node) (entries.Func, bool) {
	if n == nil {
		return entries.Func{}, false
	}
	switch f.kind(n) {
	case "identifier", "type_identifier":
		fn, ok := f.imports[f.text(n)]
		return fn, ok && fn.Name != "*"
	case "member_expression", "nested_identifier", "attribute":
		list := named(n)
		if len(list) == 2 && f.kind(list[0]) == "identifier" {
			object, name := f.text(list[0]), f.text(list[1])
			if ns, ok := f.imports[object]; ok && ns.Name == "*" {
				return entries.Func{Pkg: ns.Pkg, Name: name}, true
			}
			if fn, ok := f.imports[object]; ok { // express.Router()
				return entries.Func{Pkg: fn.Pkg, Recv: fn.Name, Name: name}, true
			}
			if fn, ok := f.values[object]; ok { // app.get(…)
				return entries.Func{Pkg: fn.Pkg, Recv: fn.Name, Name: name}, true
			}
		}
	}
	return entries.Func{}, false
}

func (f *facter) id(n *ts.Node) string { return f.path + ":" + strconv.Itoa(int(n.StartByte())) }

func (f *facter) place(n *ts.Node) entries.Place {
	p := n.StartPoint()
	return entries.Place{Path: f.path, Line: int(p.Row) + 1, Col: int(p.Column) + 1}
}

// attributes of an element as values; one without a value is true.
func (f *facter) attributes(tag *ts.Node) map[string]entries.Value {
	out := map[string]entries.Value{}
	for _, a := range named(tag) {
		if f.kind(a) != "jsx_attribute" {
			continue
		}
		list := named(a)
		if len(list) == 0 {
			continue
		}
		name := f.text(list[0])
		if len(list) == 1 {
			yes := "true"
			out[name] = entries.Value{Text: "true", Const: &yes}
			continue
		}
		out[name] = f.value(list[1])
	}
	return out
}

// value describes an expression: constants, objects, arrays and elements as far as
// they go; the name of an element or function is where its ID points.
func (f *facter) value(n *ts.Node) entries.Value {
	kind := f.kind(n)
	text := f.text(n)
	if len(text) > maxValueText {
		text = text[:maxValueText] + "…"
	}
	out := entries.Value{ID: f.id(n), Text: text}
	switch kind {
	case "jsx_expression", "parenthesized_expression", "as_expression", "satisfies_expression":
		if list := named(n); len(list) > 0 {
			return f.value(list[0])
		}
	case "encapsed_string":
		if !slices.ContainsFunc(named(n), func(c *ts.Node) bool { return f.kind(c) != "string_content" && f.kind(c) != "escape_sequence" }) {
			s := strings.Trim(text, "\"")
			out.Const = &s
		}
	case "array_creation_expression": // PHP: [a, b] or ['k' => v]
		for _, c := range named(n) {
			list := named(c)
			switch len(list) {
			case 1:
				out.Items = append(out.Items, f.value(list[0]))
			case 2:
				if out.Fields == nil {
					out.Fields = map[string]entries.Value{}
				}
				out.Fields[strings.Trim(f.text(list[0]), "\"'")] = f.value(list[1])
			}
		}
	case "class_constant_access_expression": // Controller::class leads to the class
		if list := named(n); len(list) > 0 {
			out.ID = f.id(list[0])
		}
	case "string":
		// An f-string of Python has interpolations in it.
		interpolated := slices.ContainsFunc(named(n), func(c *ts.Node) bool { return f.kind(c) == "interpolation" })
		if !interpolated {
			s := strings.TrimLeft(f.text(n), "rRbBuUfF")
			s = strings.Trim(s, "\"'")
			out.Const = &s
		}
	case "template_string":
		if len(named(n)) <= 1 && !strings.Contains(text, "${") {
			s := strings.Trim(text, "`")
			out.Const = &s
		}
	case "true", "false", "number":
		s := text
		out.Const = &s
	case "object", "dictionary":
		out.Fields = map[string]entries.Value{}
		for _, p := range named(n) {
			switch f.kind(p) {
			case "pair":
				if k := f.field(p, "key"); k != nil {
					out.Fields[strings.Trim(f.text(k), "\"'")] = f.value(f.field(p, "value"))
				}
			case "shorthand_property_identifier":
				out.Fields[f.text(p)] = entries.Value{ID: f.id(p), Text: f.text(p)}
			}
		}
	case "array", "list", "tuple":
		for _, c := range named(n) {
			out.Items = append(out.Items, f.value(c))
		}
	case "jsx_self_closing_element", "jsx_element":
		tag := n
		if kind == "jsx_element" {
			tag = f.field(n, "open_tag")
		}
		if name := f.field(tag, "name"); name != nil {
			if last := f.calledName(name); last != nil {
				out.ID = f.id(last)
			}
			out.Type = f.text(name)
			out.Fields = f.attributes(tag)
		}
	case "identifier", "member_expression", "attribute":
		if last := f.calledName(n); last != nil {
			out.ID = f.id(last)
		}
	}
	return out
}

const maxValueText = 300
