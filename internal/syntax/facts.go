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
// modules, JSX), Python (imports, decorators), and PHP, Rust, Java and C# in files of their own.

// Facts returns the calls and elements of a file that the interests ask for, in the
// order of the code. IDs of values are "path:offset" of their name.
func (g *Grammar) Facts(path string, src []byte, in entries.Interests) ([]entries.Fact, error) {
	return g.FactsFrom(path, src, in, nil)
}

// FactsFrom does the same and asks for what other files of the repository have made, such
// as the application of Flask that routes are registered on.
func (g *Grammar) FactsFrom(path string, src []byte, in entries.Interests, from Elsewhere) ([]entries.Fact, error) {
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
		switch f := (&facter{view: v, path: path, from: from}); g.id {
		case "rs":
			out = f.rustFacts(calls, in.Mounts)
			return
		case "java":
			out = f.javaFacts(calls)
			return
		case "cs":
			out = f.csharpFacts(calls)
			return
		}
		f := v.facter(path, from)
		if g.id == "php" {
			out = f.phpFacts(calls)
			return
		}
		var within []entries.Call // only for Python
		var walk func(n *ts.Node, parent string)
		walk = func(n *ts.Node, parent string) {
			kind := v.kind(n)
			if isComment(kind) {
				return
			}
			if field, ok := v.g.calls[kind]; ok {
				if fn, ok := f.asked(v.field(n, field), calls); ok {
					fact := entries.Fact{ID: f.id(n), Kind: entries.FactCall, At: f.place(n), Call: f.call(fn, n)}
					if kind := v.kind(n.Parent()); kind == "decorator" {
						if def := v.field(n.Parent().Parent(), "definition"); def != nil {
							if name := v.field(def, "name"); name != nil {
								fact.Decorates = &entries.Value{ID: f.id(name), Text: v.text(name), Class: v.kind(def) == "class_definition"}
							}
						}
						fact.In = f.classAround(n)
					}
					if g.id == "py" {
						fact.Call.On, fact.Part, fact.Within = f.on(n), f.listAround(n), slices.Clone(within)
						within = append(within, *fact.Call)
						defer func() { within = within[:len(within)-1] }()
					}
					out = append(out, fact)
				}
			}
			switch kind {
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
	values  map[string]Made         // variables of the file made by a function of a module
	// Of Python: calls whose results names were given, and what other files have made.
	given map[string]*ts.Node
	from  Elsewhere
	deep  bool                // the value of a name is being read
	bound map[string]int      // how often names are bound
	texts map[string]*ts.Node // what names of the module are given
}

func (v *view) facter(path string, from Elsewhere) *facter {
	f := &facter{view: v, path: path, imports: v.imports(), values: map[string]Made{}, from: from}
	if v.g.id == "py" {
		f.importsWithin()
		f.pythonClasses()
	}
	f.made()
	if v.g.id == "py" {
		f.constants()
	}
	return f
}

// made finds variables made by an imported function: app = express() gives app the
// function "default" of "express".
func (f *facter) made() {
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
				f.give(f.text(name), value)
				if fn, ok := f.maker(f.field(value, field)); ok {
					fn.At = f.id(value)
					f.values[f.text(name)] = fn
				}
			}
			f.list(name, value)
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(f.root)
}

// pythonImports reads "import a.b as c" and "from a.b import c as d" of the file itself.
func (v *view) pythonImports(out map[string]entries.Func) {
	for _, st := range named(v.root) {
		v.pythonImport(st, out)
	}
}

func (v *view) pythonImport(st *ts.Node, out map[string]entries.Func) {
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
			return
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
			if fn, ok := f.elsewhere(object); ok && fn.Func.Name != "" {
				return fn.method(name), true
			}
			if fn, ok := f.imports[object]; ok { // express.Router()
				return entries.Func{Pkg: fn.Pkg, Recv: fn.Name, Name: name}, true
			}
			if fn, ok := f.values[object]; ok && fn.Func.Name != "" { // app.get(…)
				return fn.method(name), true
			}
		}
		if len(list) == 2 && f.g.id == "py" && f.kind(list[0]) == "attribute" { // ext.app.get(…)
			if fn, ok := f.object(list[0]); ok && fn.Func.Name != "" {
				return fn.method(f.text(list[1])), true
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
	if f.g.id == "py" {
		out.Call, out.Origin, out.Const = f.pythonCall(n), f.origin(n), f.constant(n, 0)
	}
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
		if f.g.id == "py" { // see constant
			break
		}
		s := strings.TrimLeft(f.text(n), "rRbBuUfF")
		s = strings.Trim(s, "\"'")
		out.Const = &s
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
