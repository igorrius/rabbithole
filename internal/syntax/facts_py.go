package syntax

import (
	"maps"
	"regexp"
	"slices"
	"strings"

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
	// At is where it was made, see entries.Value.Origin; "" for a class. It is all that is
	// known of a list or a module of the repository.
	At string
	// Const is the text of a name that stands for one, see constants.
	Const *string
}

func (m Made) method(name string) entries.Func {
	if to := m.Passes[name]; to != "" {
		name = to
	}
	return entries.Func{Pkg: m.Func.Pkg, Recv: m.Func.Name, Name: name}
}

// Elsewhere tells what a name is that a file imports, if it is something made. The module
// is written as in the file: "shop.ext", ".ext". Without a name the module itself is meant.
type Elsewhere func(module, name string) (Made, bool)

// Exports are what others can import from a file.
type Exports struct {
	Names   map[string]Made
	Imports map[string]entries.Func // by their names in the file
	Stars   []string                // modules of which all is imported
	Bases   map[string][]string     // of the classes, as written: "views.Base"
}

// Made reads what a file of Python has made, and the functions and texts of one of Rust.
func (g *Grammar) Made(path string, src []byte, from Elsewhere) (Exports, error) {
	var out Exports
	err := g.parse(path, src, func(v *view) {
		if g.id == "rs" {
			f := &facter{view: v, path: path}
			out = f.rustExports(f.rustNames())
			return
		}
		f := v.facter(path, from)
		out = Exports{Names: f.values, Imports: v.imports(), Bases: map[string][]string{}}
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
		if m, ok := f.elsewhere(f.text(n)); ok && m.Func.Name != "" {
			return m, true
		}
		if m, ok := f.values[f.text(n)]; ok && m.Func.Name != "" {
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
	out.On = f.on(n)
	return out
}

// on is what a method is called on.
func (f *facter) on(call *ts.Node) *entries.Value {
	fn := f.field(call, "function")
	if f.kind(fn) != "attribute" {
		return nil
	}
	on := f.value(f.field(fn, "object"))
	return &on
}

// asked tells which of the functions a module asks for is called: one of a library, a
// class of the repository made from one of a library, or a method of what is not known.
func (f *facter) asked(callee *ts.Node, calls map[entries.Func]bool) (entries.Func, bool) {
	fn, ok := f.imported(callee)
	if ok && calls[fn] {
		return fn, true
	}
	if f.g.id != "py" {
		return fn, false
	}
	switch f.kind(callee) {
	case "identifier":
		if m, ok := f.maker(callee); ok && m.At == "" && calls[m.Func] {
			return m.Func, true
		}
	case "attribute":
		// Of a name of a library it is known that it is another function.
		if m, known := f.object(f.field(callee, "object")); !known || m.Func.Name == "" {
			fn = entries.Func{Name: f.text(f.field(callee, "attribute"))}
			return fn, calls[fn]
		}
	}
	return fn, false
}

// importsWithin adds what functions import: applications of Flask are often put together
// in one. A name that functions import from different places is not known.
func (f *facter) importsWithin() {
	inner, unclear := map[string]entries.Func{}, map[string]bool{}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		for _, c := range named(n) {
			switch f.kind(c) {
			case "import_statement", "import_from_statement":
				one := map[string]entries.Func{}
				f.pythonImport(c, one)
				for name, fn := range one {
					if was, twice := inner[name]; twice && was != fn {
						unclear[name] = true
					}
					inner[name] = fn
				}
			default:
				walk(c)
			}
		}
	}
	for _, c := range named(f.root) {
		walk(c)
	}
	for name, fn := range inner {
		if _, ok := f.imports[name]; !ok && !unclear[name] {
			f.imports[name] = fn
		}
	}
}

// list remembers where a list was made that a name is given, the first time.
func (f *facter) list(name, value *ts.Node) {
	if f.g.id != "py" || f.kind(name) != "identifier" {
		return
	}
	is := func(n *ts.Node) bool { return f.kind(n) == "list" || f.kind(n) == "tuple" }
	if !is(value) && (f.kind(value) != "binary_operator" || !slices.ContainsFunc(named(value), is)) {
		return
	}
	if _, ok := f.values[f.text(name)]; !ok {
		f.values[f.text(name)] = Made{At: f.id(value)}
	}
}

// listAround is the list with a name that a place is in, or is added to with "+=".
func (f *facter) listAround(n *ts.Node) string {
	for n = n.Parent(); n != nil; n = n.Parent() {
		switch f.kind(n) {
		case "assignment", "augmented_assignment":
			if left := f.field(n, "left"); f.kind(left) == "identifier" {
				if m := f.values[f.text(left)]; m.Func.Name == "" {
					return m.At
				}
			}
			return ""
		case "function_definition", "class_definition":
			return ""
		}
	}
	return ""
}

// object is what a name, or a name in a module of the repository, stands for.
func (f *facter) object(n *ts.Node) (Made, bool) {
	switch f.kind(n) {
	case "identifier":
		name := f.text(n)
		if fn, ok := f.imports[name]; ok {
			if fn.Name == "*" {
				return f.module(fn.Pkg)
			}
			return f.elsewhere(name)
		}
		m, ok := f.values[name]
		return m, ok
	case "attribute":
		on, name := f.field(n, "object"), f.text(f.field(n, "attribute"))
		module := f.text(on)
		root := module
		if i := strings.IndexByte(module, '.'); i >= 0 {
			root = module[:i]
		}
		fn, ok := f.imports[root]
		if !ok || f.from == nil {
			return Made{}, false
		}
		switch {
		case fn.Name != "*": // from shop import ext
			if root != module {
				return Made{}, false
			}
			module = Submodule(fn.Pkg, fn.Name)
		case root == module && !strings.HasPrefix(fn.Pkg, root+"."): // import shop.ext as e
			module = fn.Pkg
		}
		if m, ok := f.from(module, name); ok {
			return m, true
		}
		return f.module(Submodule(module, name))
	}
	return Made{}, false
}

func (f *facter) module(name string) (Made, bool) {
	if f.from == nil {
		return Made{}, false
	}
	return f.from(name, "")
}

// Submodule is the name of a module in a package, which may be written as "." or "..x".
func Submodule(pkg, name string) string {
	if strings.HasSuffix(pkg, ".") {
		return pkg + name
	}
	return pkg + "." + name
}

var moduleName = regexp.MustCompile(`^[A-Za-z_]\w*(\.[A-Za-z_]\w*)+$`)

// origin is where that was made what a value stands for, see entries.Value.
func (f *facter) origin(n *ts.Node) string {
	switch f.kind(n) {
	case "string":
		if name := strings.Trim(f.text(n), "\"'"); f.from != nil && moduleName.MatchString(name) {
			m, _ := f.module(name)
			return m.At
		}
	case "identifier":
		m, _ := f.object(n)
		return m.At
	case "attribute":
		if m, ok := f.object(n); ok {
			return m.At
		}
		if m, _ := f.object(f.field(n, "object")); m.Func.Name != "" {
			return m.At
		}
	}
	return ""
}
