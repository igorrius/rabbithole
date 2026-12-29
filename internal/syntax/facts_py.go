package syntax

import (
	"maps"
	"slices"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// In Python the object that routes are registered on is often made in another file, by a
// class of the repository that only adds something to the one of the library.

// Made is a value that a function or a class of a library has made, or a class of the
// repository that is made from such a class.
type Made struct {
	Func entries.Func
	// Passes are methods of a class of the repository that hand their parameters on, in the
	// same order, to one of the library: "add_org_resource" to "add_resource".
	Passes map[string]string
}

func (m Made) method(name string) entries.Func {
	if to := m.Passes[name]; to != "" {
		name = to
	}
	return entries.Func{Pkg: m.Func.Pkg, Recv: m.Func.Name, Name: name}
}

// Elsewhere tells what a name is that a file imports, if it is something made. The module
// is written as in the file: "shop.ext", ".ext".
type Elsewhere func(module, name string) (Made, bool)

// Exports are what others can import from a file.
type Exports struct {
	Names   map[string]Made
	Imports map[string]entries.Func // by their names in the file
	Stars   []string                // modules of which all is imported
	Bases   map[string][]string     // of the classes, as written: "views.Base"
}

// Made reads what a file of Python has made.
func (g *Grammar) Made(path string, src []byte, from Elsewhere) (Exports, error) {
	var out Exports
	err := g.parse(path, src, func(v *view) {
		f := v.facter(path, from)
		out = Exports{Names: f.values, Imports: f.imports, Bases: map[string][]string{}}
		for _, n := range named(v.root) {
			switch v.kind(n) {
			case "import_from_statement":
				if slices.ContainsFunc(named(n), func(c *ts.Node) bool { return v.kind(c) == "wildcard_import" }) {
					out.Stars = append(out.Stars, v.text(v.field(n, "module_name")))
				}
			case "decorated_definition":
				n = v.field(n, "definition")
			}
			if v.kind(n) != "class_definition" {
				continue
			}
			name := v.text(v.field(n, "name"))
			for _, b := range named(v.field(n, "superclasses")) {
				if k := v.kind(b); k == "subscript" { // Base[Order]
					b = firstOf(named(b))
				}
				if k := v.kind(b); k == "identifier" || k == "attribute" {
					out.Bases[name] = append(out.Bases[name], v.text(b))
				}
			}
		}
	})
	return out, err
}

// elsewhere is what an imported name is in the file it comes from.
func (f *facter) elsewhere(name string) (Made, bool) {
	fn, ok := f.imports[name]
	if !ok || f.from == nil || f.g.id != "py" || fn.Name == "*" {
		return Made{}, false
	}
	return f.from(fn.Pkg, fn.Name)
}

// maker is a function or a class whose result is of interest.
func (f *facter) maker(n *ts.Node) (Made, bool) {
	if f.g.id == "py" && f.kind(n) == "identifier" {
		if m, ok := f.elsewhere(f.text(n)); ok {
			return m, true
		}
		if m, ok := f.values[f.text(n)]; ok {
			return m, true
		}
	}
	fn, ok := f.imported(n)
	return Made{Func: fn}, ok
}

// give remembers the call whose result a name was given. One given twice may be either.
func (f *facter) give(name string, call *ts.Node) {
	if f.g.id != "py" {
		return
	}
	if f.given == nil {
		f.given = map[string]*ts.Node{}
	}
	if _, twice := f.given[name]; twice {
		call = nil
	}
	f.given[name] = call
}

// pythonClasses finds the classes made from those of a library.
func (f *facter) pythonClasses() {
	for _, n := range named(f.root) {
		if f.kind(n) == "decorated_definition" {
			n = f.field(n, "definition")
		}
		if f.kind(n) != "class_definition" {
			continue
		}
		for _, b := range named(f.field(n, "superclasses")) {
			if k := f.kind(b); k != "identifier" && k != "attribute" {
				continue
			}
			up, ok := f.maker(b)
			if !ok {
				continue
			}
			m := Made{Func: up.Func, Passes: maps.Clone(up.Passes)}
			if m.Passes == nil {
				m.Passes = map[string]string{}
			}
			f.passes(n, m.Passes)
			f.values[f.text(f.field(n, "name"))] = m
			break
		}
	}
}

// passes finds the methods of a class that hand on what they are given.
func (f *facter) passes(class *ts.Node, into map[string]string) {
	for _, d := range named(f.field(class, "body")) {
		if f.kind(d) == "decorated_definition" {
			d = f.field(d, "definition")
		}
		if f.kind(d) != "function_definition" {
			continue
		}
		var params []string
		for i, p := range named(f.field(d, "parameters")) {
			if k := f.kind(p); i > 0 && (k == "identifier" || k == "list_splat_pattern") {
				params = append(params, f.text(p))
			}
		}
		if len(params) == 0 {
			continue
		}
		own := f.text(f.field(d, "name"))
		var walk func(n *ts.Node)
		walk = func(n *ts.Node) {
			if f.kind(n) == "call" {
				if to := f.handsOn(n, params); to != "" && to != own {
					if up := into[to]; up != "" {
						to = up
					}
					into[own] = to
				}
			}
			for _, c := range named(n) {
				walk(c)
			}
		}
		walk(f.field(d, "body"))
	}
}

// handsOn is the method of the object itself that a call gives all parameters to.
func (f *facter) handsOn(call *ts.Node, params []string) string {
	fn := f.field(call, "function")
	if f.kind(fn) != "attribute" {
		return ""
	}
	if on := f.text(f.field(fn, "object")); on != "self" && on != "super()" {
		return ""
	}
	args := named(f.field(call, "arguments"))
	if len(args) < len(params) {
		return ""
	}
	for i, p := range params {
		if f.text(args[i]) != p {
			return ""
		}
	}
	return f.text(f.field(fn, "attribute"))
}

// classAround is the name of the class a node is in, "" if it is in a function.
func (f *facter) classAround(n *ts.Node) string {
	for n = n.Parent(); n != nil; n = n.Parent() {
		switch f.kind(n) {
		case "class_definition":
			return f.text(f.field(n, "name"))
		case "function_definition":
			return ""
		}
	}
	return ""
}

// pythonCall describes a call that is a value, or the one whose result a name was given.
func (f *facter) pythonCall(n *ts.Node) *entries.Call {
	switch f.kind(n) {
	case "identifier":
		n = f.given[f.text(n)]
		if n == nil || f.deep {
			return nil
		}
		f.deep = true
		defer func() { f.deep = false }()
	case "call":
	default:
		return nil
	}
	fn := f.field(n, "function")
	what, known := f.imported(fn)
	if !known {
		what = entries.Func{}
		if name := f.calledName(fn); name != nil && f.kind(fn) != "call" {
			what.Name = f.text(name)
		}
	}
	out := f.call(what, n)
	if f.kind(fn) == "attribute" {
		on := f.value(f.field(fn, "object"))
		out.On = &on
	}
	return out
}
