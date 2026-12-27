package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
)

// Java and C# write most things alike, and their grammars have different names for them.
// Here are the names; the rules for both are in marks_braces.go and protection_braces.go.

var (
	bracesFunctions = of("method_declaration", "constructor_declaration", "compact_constructor_declaration", "destructor_declaration", "local_function_statement",
		"lambda_expression", "anonymous_method_expression", "accessor_declaration", "property_declaration")
	bracesTypes = of("class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "struct_declaration", "annotation_type_declaration")
	bracesCalls = of("method_invocation", "object_creation_expression", "implicit_object_creation_expression", "invocation_expression")
	typeArgs    = regexp.MustCompile(`<[^<>()]*>`)
)

// madeOf is the code of an expression in one line, without arguments of types.
func (v *view) madeOf(n *ts.Node) string {
	if n == nil {
		return ""
	}
	switch v.kind(n) {
	case "method_invocation":
		return v.called(n) + "()"
	case "invocation_expression":
		return v.called(n) + "()"
	case "member_access_expression":
		if o := v.field(n, "expression"); o != nil {
			return v.madeOf(o) + "." + v.madeOf(v.field(n, "name"))
		}
		return "this." + v.madeOf(v.field(n, "name"))
	case "field_access":
		return v.madeOf(v.field(n, "object")) + "." + v.madeOf(v.field(n, "field"))
	case "conditional_access_expression":
		if list := named(n); len(list) == 2 {
			return v.madeOf(list[0]) + v.madeOf(list[1])
		}
	case "generic_name", "generic_type", "postfix_unary_expression", "parenthesized_expression", "await_expression":
		if list := named(n); len(list) > 0 {
			return v.madeOf(list[0])
		}
	}
	s := v.short(n)
	for typeArgs.MatchString(s) {
		s = typeArgs.ReplaceAllString(s, "")
	}
	return s
}

// called is what a call calls: "orders.save", "new Order". The arguments of calls it
// begins with are left out: "Files.lines().map".
func (v *view) called(n *ts.Node) string {
	switch v.kind(n) {
	case "method_invocation":
		name := v.madeOf(v.field(n, "name"))
		if o := v.field(n, "object"); o != nil {
			return v.madeOf(o) + "." + name
		}
		return name
	case "invocation_expression":
		return v.madeOf(v.field(n, "function"))
	case "object_creation_expression":
		return "new " + v.madeOf(v.field(n, "type"))
	case "implicit_object_creation_expression":
		return "new"
	}
	return ""
}

// arguments are the arguments of a call, or of an annotation. Those with a name are in names, too.
func (v *view) arguments(n *ts.Node) (args []*ts.Node, names map[string]*ts.Node) {
	names = map[string]*ts.Node{}
	list := v.field(n, "arguments")
	if list == nil {
		for _, c := range named(n) {
			if k := v.kind(c); k == "argument_list" || k == "attribute_argument_list" {
				list = c
			}
		}
	}
	for _, a := range named(list) {
		switch kind := v.kind(a); {
		case isComment(kind):
			continue
		case kind == "element_value_pair":
			names[v.text(v.field(a, "key"))] = v.field(a, "value")
		case kind == "argument" || kind == "attribute_argument":
			inner := named(a)
			if len(inner) == 0 {
				continue
			}
			if name := v.field(a, "name"); name != nil {
				names[v.text(name)] = inner[len(inner)-1]
			}
			a = inner[len(inner)-1]
		}
		args = append(args, a)
	}
	return args, names
}

// receiver is what a method is called on, or nil.
func (v *view) receiver(n *ts.Node) *ts.Node {
	switch v.kind(n) {
	case "method_invocation":
		return v.field(n, "object")
	case "invocation_expression":
		fn := v.field(n, "function")
		if v.kind(fn) == "conditional_access_expression" {
			return named(fn)[0]
		}
		return v.field(fn, "expression")
	}
	return nil
}

// firstName is the variable an expression begins with. That of this.orders is "orders",
// as "this" is there in any case.
func (v *view) firstName(n *ts.Node) string {
	for n != nil {
		switch v.kind(n) {
		case "identifier", "type_identifier":
			return v.text(n)
		case "field_access":
			if o := v.field(n, "object"); o == nil || v.kind(o) == "this" {
				return v.text(v.field(n, "field"))
			}
			n = v.field(n, "object")
		case "member_access_expression":
			if v.field(n, "expression") == nil || v.text(v.field(n, "expression")) == "this" {
				return v.madeOf(v.field(n, "name"))
			}
			n = v.field(n, "expression")
		case "method_invocation":
			if o := v.field(n, "object"); o == nil || v.kind(o) == "this" {
				return v.text(v.field(n, "name"))
			}
			n = v.field(n, "object")
		case "invocation_expression":
			n = v.field(n, "function")
		case "array_access":
			n = v.field(n, "array")
		case "element_access_expression":
			n = v.field(n, "expression")
		case "cast_expression":
			n = v.field(n, "value")
		case "conditional_access_expression", "generic_name", "parenthesized_expression", "await_expression", "postfix_unary_expression", "prefix_unary_expression", "unary_expression", "is_pattern_expression", "instanceof_expression":
			list := named(n)
			if len(list) == 0 {
				return ""
			}
			n = list[0]
		default:
			return ""
		}
	}
	return ""
}

// steps are the statements of a block, or the only one without it. Comments are left out.
func (v *view) steps(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	switch v.kind(n) {
	case "block", "constructor_body", "switch_block_statement_group", "switch_section", "compilation_unit":
	case "finally_clause":
		for _, c := range named(n) {
			if v.kind(c) == "block" {
				return v.steps(c)
			}
		}
		return nil
	default:
		return []*ts.Node{n}
	}
	return slices.DeleteFunc(named(n), func(c *ts.Node) bool { return isComment(v.kind(c)) })
}

// around is the function a node is in, or nil.
func (v *view) around(n *ts.Node) *ts.Node {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch kind := v.kind(p); {
		case bracesFunctions[kind]:
			return p
		case kind == "class_body" || kind == "declaration_list":
			return nil
		}
	}
	return nil
}

// callsIn lists the calls in some code.
func (v *view) callsIn(nodes ...*ts.Node) []*ts.Node {
	var out []*ts.Node
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if bracesCalls[v.kind(n)] {
			out = append(out, n)
		}
		out = append(out, v.callsIn(named(n)...)...)
	}
	return out
}

// contains reports whether code has a node of a kind that runs with it.
func (v *view) contains(n *ts.Node, kinds ...string) bool {
	return n != nil && slices.ContainsFunc(named(n), func(c *ts.Node) bool {
		kind := v.kind(c)
		return slices.Contains(kinds, kind) || !bracesFunctions[kind] && kind != "class_body" && v.contains(c, kinds...)
	})
}

// annotation is one of Java, or an attribute of C#, by its last name.
type annotation struct {
	name string
	node *ts.Node
}

func (v *view) annotations(n *ts.Node) (out []annotation) {
	for _, m := range named(n) {
		if kind := v.kind(m); kind != "modifiers" && kind != "attribute_list" {
			continue
		}
		for _, a := range named(m) {
			if name := v.field(a, "name"); name != nil {
				out = append(out, annotation{strings.TrimSuffix(lastName(v.madeOf(name)), "Attribute"), a})
			}
		}
	}
	return out
}

// modified reports whether a declaration has a modifier such as "static".
func (v *view) modified(n *ts.Node, word string) bool {
	for _, m := range named(n) {
		switch v.kind(m) {
		case "modifier":
			if v.text(m) == word {
				return true
			}
		case "modifiers":
			for _, c := range m.Children() {
				if !c.IsNamed() && v.text(c) == word {
					return true
				}
			}
		}
	}
	return false
}

// variable is the name and the value of a variable or a field; the value may be nil.
func (v *view) variable(n *ts.Node) (name, value *ts.Node) {
	name, value = v.field(n, "name"), v.field(n, "value")
	if list := named(n); value == nil && v.kind(n) == "variable_declarator" && len(list) > 1 {
		if last := list[len(list)-1]; !isComment(v.kind(last)) && v.kind(last) != "dimensions" && v.kind(last) != "bracketed_argument_list" {
			value = last
		}
	}
	return name, value
}

// written is the text of a string up to its first value; whole: it has none.
func (v *view) written(n *ts.Node) (s string, whole bool) {
	if n == nil {
		return "", false
	}
	switch v.kind(n) {
	case "string_literal", "raw_string_literal", "interpolated_string_expression":
		for _, c := range named(n) {
			switch v.kind(c) {
			case "string_fragment", "multiline_string_fragment", "string_literal_content", "raw_string_content", "string_content", "escape_sequence":
				s += v.text(c)
			case "interpolation", "string_interpolation":
				return s, false
			}
		}
		return s, true
	case "verbatim_string_literal":
		return strings.Trim(strings.TrimPrefix(v.text(n), "@"), `"`), true
	case "parenthesized_expression":
		if list := named(n); len(list) == 1 {
			return v.written(list[0])
		}
	case "binary_expression":
		if v.operator(n) != "+" {
			return "", false
		}
		s, whole = v.written(v.field(n, "left"))
		if !whole {
			return s, false
		}
		more, all := v.written(v.field(n, "right"))
		return s + more, all
	}
	return "", false
}

// caughtIn tells what a catch clause is about: the types, none for all of them, and the
// name of the error, if it has one.
func (v *view) caughtIn(n *ts.Node) (types []string, name string) {
	for _, c := range named(n) {
		switch v.kind(c) {
		case "catch_formal_parameter":
			for _, t := range named(c) {
				if v.kind(t) == "catch_type" {
					for _, x := range named(t) {
						types = append(types, lastName(v.text(x)))
					}
				}
			}
		case "catch_declaration":
			if t := v.field(c, "type"); t != nil {
				types = append(types, lastName(v.text(t)))
			}
		default:
			continue
		}
		if id := v.field(c, "name"); id != nil {
			name = v.text(id)
		}
	}
	return types, name
}

// mentions reports whether code names something.
func (v *view) mentions(n *ts.Node, name string) bool {
	if n == nil || name == "" {
		return false
	}
	if v.kind(n) == "identifier" && v.text(n) == name {
		return true
	}
	return slices.ContainsFunc(named(n), func(c *ts.Node) bool { return v.mentions(c, name) })
}
