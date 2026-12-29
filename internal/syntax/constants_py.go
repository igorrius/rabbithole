package syntax

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"
)

// Texts that Python code gives a name once: PREFIX = "/api". Such a name stands for its
// text, also in f"{PREFIX}/orders" and in files that import it. A name that anything else
// in the file binds too, such as a parameter or a loop, stands for nothing here.

// maxConstants is how deep names of texts may be made of one another.
const maxConstants = 6

// constants counts what binds the names of a file and finds the texts of its module.
func (f *facter) constants() {
	f.bound, f.texts = map[string]int{}, map[string]*ts.Node{}
	for _, n := range named(f.root) {
		if f.kind(n) == "expression_statement" {
			n = firstOf(named(n))
		}
		if f.kind(n) == "assignment" && f.kind(f.field(n, "left")) == "identifier" {
			f.texts[f.text(f.field(n, "left"))] = f.field(n, "right")
		}
	}
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch kind := f.kind(n); kind {
		case "assignment", "augmented_assignment", "for_statement", "for_in_clause":
			f.bind(f.field(n, "left"))
		case "named_expression", "function_definition", "class_definition":
			f.bind(f.field(n, "name"))
		case "parameters", "lambda_parameters":
			for _, p := range named(n) {
				switch f.kind(p) {
				case "default_parameter", "typed_default_parameter":
					f.bind(f.field(p, "name"))
				case "typed_parameter":
					f.bind(firstOf(named(p)))
				default:
					f.bind(p)
				}
			}
		case "as_pattern_target", "global_statement", "delete_statement", "case_pattern":
			f.bind(n)
		case "import_statement", "import_from_statement":
			module := f.field(n, "module_name")
			for _, c := range named(n) {
				if c == module {
					continue
				}
				if f.kind(c) == "aliased_import" {
					f.bind(f.field(c, "alias"))
				} else if name, _, _ := strings.Cut(f.text(c), "."); name != "" {
					f.bound[name]++
				}
			}
			return
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(f.root)
	for name := range f.texts {
		if _, ok := f.values[name]; ok {
			continue
		}
		if s := f.named(name, 0); s != nil {
			f.values[name] = Made{Const: s}
		}
	}
}

// bind counts the names in a target: a, (b, *c).
func (f *facter) bind(n *ts.Node) {
	switch f.kind(n) {
	case "identifier":
		f.bound[f.text(n)]++
	case "attribute", "subscript", "":
	default:
		for _, c := range named(n) {
			f.bind(c)
		}
	}
}

// named is the text that a name of the module stands for, nil if that is not certain.
func (f *facter) named(name string, depth int) *string {
	if f.bound[name] != 1 || depth > maxConstants {
		return nil
	}
	if _, ok := f.imports[name]; ok {
		m, _ := f.elsewhere(name)
		return m.Const
	}
	return f.constant(f.texts[name], depth+1)
}

// constant is the text an expression has, nil if that is not certain.
func (f *facter) constant(n *ts.Node, depth int) *string {
	switch f.kind(n) {
	case "identifier":
		return f.named(f.text(n), depth)
	case "attribute": // paths.PREFIX
		root, _, _ := strings.Cut(f.text(n), ".")
		if _, ok := f.imports[root]; ok && f.bound[root] == 1 {
			m, _ := f.object(n)
			return m.Const
		}
	case "parenthesized_expression":
		return f.constant(firstOf(named(n)), depth)
	case "binary_operator":
		if f.text(f.field(n, "operator")) != "+" {
			return nil
		}
		left, right := f.constant(f.field(n, "left"), depth), f.constant(f.field(n, "right"), depth)
		if left == nil || right == nil {
			return nil
		}
		both := *left + *right
		return &both
	case "string":
		return f.string(n, depth)
	}
	return nil
}

// string is the text of a string; the names in an f-string must be known.
func (f *facter) string(n *ts.Node, depth int) *string {
	var out strings.Builder
	formatted := false
	for _, c := range named(n) {
		if f.kind(c) != "interpolation" {
			continue
		}
		formatted = true
	}
	if !formatted {
		s := strings.TrimLeft(f.text(n), "rRbBuUfF")
		s = strings.Trim(s, "\"'")
		return &s
	}
	for _, c := range named(n) {
		switch f.kind(c) {
		case "string_start", "string_end":
		case "string_content":
			if strings.ContainsAny(f.text(c), "{}\\") {
				return nil
			}
			out.WriteString(f.text(c))
		case "interpolation":
			list := named(c)
			if len(list) != 1 { // {x!r}, {x:>3}
				return nil
			}
			s := f.constant(list[0], depth)
			if s == nil {
				return nil
			}
			out.WriteString(*s)
		default:
			return nil
		}
	}
	s := out.String()
	return &s
}
