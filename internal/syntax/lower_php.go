package syntax

import (
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/inputs"
)

func (l *lowerer) scanPHP(n *ts.Node) {
	switch l.kind(n) {
	case "class_declaration", "trait_declaration", "enum_declaration", "interface_declaration", "anonymous_class":
		was := l.class
		l.class = l.nameOf(n)
		parent := ""
		for _, c := range named(n) {
			if l.kind(c) == "base_clause" {
				parent = l.className(firstOf(named(c)))
			}
		}
		if l.class != "" {
			l.out.Parents[l.class] = parent
		}
		l.scan(n)
		l.class = was
		return
	case "const_element":
		if list := named(n); len(list) == 2 {
			name := l.text(list[0])
			if l.class != "" {
				name = l.class + "::" + name
			}
			l.out.Globals[name] = l.node(list[1])
		}
		return
	case "function_definition", "method_declaration", "anonymous_function", "arrow_function":
		l.out.Funcs = append(l.out.Funcs, l.functionPHP(n))
		return
	}
	l.scan(n)
}

// className is the last part of the name of a class, as it is imported.
func (l *lowerer) className(n *ts.Node) string {
	if n == nil {
		return ""
	}
	text := l.text(n)
	switch text {
	case "self", "static", "parent":
		return l.class
	}
	if f, ok := l.imported()[text]; ok && f.Name != "" {
		return f.Name
	}
	return text[strings.LastIndexByte(text, '\\')+1:]
}

func (l *lowerer) functionPHP(n *ts.Node) *inputs.Func {
	var params []inputs.Param
	for _, p := range named(l.field(n, "parameters")) {
		name := l.field(p, "name")
		if name == nil {
			continue
		}
		out := inputs.Param{Target: l.node(name), Rest: l.kind(p) == "variadic_parameter", Default: l.node(l.field(p, "default_value"))}
		if t := l.field(p, "type"); t != nil {
			for t != nil && l.kind(t) != "named_type" && l.kind(t) != "primitive_type" { // ?Order, Order|null
				t = firstOf(named(t))
			}
			if t != nil && l.kind(t) == "named_type" {
				out.Type = l.className(firstOf(named(t)))
			} else if t != nil {
				out.Type = l.text(t)
			}
		}
		params = append(params, out)
	}
	return l.function(n, l.nameOf(n), params)
}

func lowerPHP(l *lowerer, n *ts.Node) *inputs.Node {
	list := named(n)
	first := func() *inputs.Node {
		if len(list) == 0 {
			return l.at(n, inputs.Nothing)
		}
		return l.node(list[0])
	}
	switch kind := l.kind(n); kind {
	case "variable_name":
		return l.named(n, inputs.Var, strings.TrimLeft(l.text(n), "$"))
	case "string", "nowdoc", "nowdoc_string":
		return l.constant(n, unquote(l.text(n)))
	case "integer", "float":
		return l.constant(n, l.text(n))
	case "encapsed_string", "shell_command_expression":
		return l.interpolated(n, list)
	case "heredoc":
		return l.interpolated(n, named(l.field(n, "value")))
	case "member_access_expression", "nullsafe_member_access_expression":
		name := l.field(n, "name")
		on := l.node(l.field(n, "object"))
		if name != nil && l.kind(name) != "name" { // $o->$field
			out := l.at(n, inputs.Elem, on, l.node(name))
			out.Text = l.shown(n)
			return out
		}
		return l.named(n, inputs.Field, l.text(name), on)
	case "scoped_property_access_expression":
		return l.named(n, inputs.Var, l.className(l.field(n, "scope"))+"::"+l.text(l.field(n, "name")))
	case "class_constant_access_expression":
		if len(list) < 2 {
			break
		}
		class, name := l.className(list[0]), l.text(list[1])
		if name == "class" {
			return l.named(n, inputs.Class, class)
		}
		return l.named(n, inputs.Var, class+"::"+name)
	case "name", "qualified_name":
		return l.named(n, inputs.Var, l.text(n)) // a constant
	case "subscript_expression":
		var key *inputs.Node
		if len(list) > 1 {
			key = l.node(list[1])
			if l.kind(list[1]) == "name" { // "$a[key]" within a text
				key = l.constant(list[1], l.text(list[1]))
			}
		}
		out := l.at(n, inputs.Elem, first(), key)
		out.Text = l.shown(n)
		return out
	case "parenthesized_expression", "expression_statement", "error_suppression_expression", "by_ref", "reference_assignment_expression", "clone_expression", "yield_expression", "argument":
		if kind == "argument" && len(list) == 2 && l.field(n, "name") != nil {
			return l.named(n, inputs.Entry, l.text(list[0]), l.node(list[1]))
		}
		if kind == "reference_assignment_expression" && len(list) == 2 {
			return l.at(n, inputs.Assign, l.targetPHP(list[0]), l.node(list[1]))
		}
		return first()
	case "variadic_unpacking":
		return l.at(n, inputs.Spread, first())
	case "function_call_expression", "member_call_expression", "nullsafe_member_call_expression", "scoped_call_expression", "object_creation_expression":
		return l.callPHP(n, kind)
	case "array_creation_expression":
		out := l.at(n, inputs.Object)
		place := 0
		for _, c := range list {
			parts := named(c)
			switch {
			case len(parts) == 0:
			case l.kind(parts[0]) == "variadic_unpacking":
				out.X = append(out.X, l.node(parts[0]))
			case len(parts) == 1:
				out.X = append(out.X, l.named(c, inputs.Entry, element(place), l.node(parts[0])))
				place++
			default:
				e := l.at(c, inputs.Entry, l.node(parts[1]))
				e.Text = l.shown(c)
				if k := l.node(parts[0]); k.Op == inputs.Const {
					e.Name = k.Text
				}
				out.X = append(out.X, e)
			}
		}
		return out
	case "anonymous_function", "arrow_function":
		return l.functionNode(n)
	case "function_definition", "class_declaration", "const_declaration", "comment", "text", "php_tag", "break_statement", "global_declaration":
		return l.at(n, inputs.Nothing)
	case "assignment_expression":
		return l.at(n, inputs.Assign, l.targetPHP(l.field(n, "left")), l.node(l.field(n, "right")))
	case "augmented_assignment_expression":
		left, right := l.field(n, "left"), l.node(l.field(n, "right"))
		op := inputs.Math
		switch l.operator(n) {
		case ".=":
			op = inputs.Concat
		case "??=", "+=":
			op = inputs.Either
		}
		return l.at(n, inputs.Assign, l.targetPHP(left), l.at(n, op, l.node(left), right))
	case "binary_expression":
		left, right := l.field(n, "left"), l.field(n, "right")
		switch op := strings.ToLower(l.operator(n)); op {
		case ".":
			return l.at(n, inputs.Concat, l.node(left), l.node(right))
		case "+", "-", "*", "/", "%", "**", "|", "&", "^", "<<", ">>":
			return l.at(n, inputs.Math, l.node(left), l.node(right))
		case "??":
			return l.at(n, inputs.Either, l.node(left), l.node(right))
		case "&&", "||", "and", "or", "xor":
			return l.at(n, inputs.Nothing, l.condition(left), l.condition(right))
		case "===", "!==", "==", "!=", "<>", "<", ">", "<=", ">=", "<=>", "instanceof":
			return l.comparison(n, op)
		}
	case "unary_op_expression":
		arg := l.field(n, "argument")
		if l.operator(n) == "!" {
			return l.at(n, inputs.Nothing, l.condition(arg))
		}
		return l.convert(n, inputs.KindNumber, l.node(arg))
	case "cast_expression":
		value := l.node(l.field(n, "value"))
		switch strings.ToLower(strings.Trim(l.text(l.field(n, "type")), "() ")) {
		case "int", "integer", "float", "double":
			return l.convert(n, inputs.KindNumber, value)
		case "bool", "boolean":
			return l.convert(n, inputs.KindBool, value)
		}
		return value
	case "conditional_expression":
		cond := l.field(n, "condition")
		body := l.node(l.field(n, "body"))
		if body == nil { // $a ?: $b
			body = l.node(cond)
		}
		return l.at(n, inputs.Either, l.at(n, inputs.Nothing, l.condition(cond)), body, l.node(l.field(n, "alternative")))
	case "match_expression":
		return l.matchPHP(n)
	case "if_statement", "else_if_clause":
		return l.ifPHP(n)
	case "foreach_statement":
		if len(list) < 2 {
			break
		}
		target, key := list[1], (*inputs.Node)(nil)
		if pair := named(target); l.kind(target) == "pair" && len(pair) == 2 {
			key, target = l.targetPHP(pair[0]), pair[1]
		}
		return l.at(n, inputs.Loop, l.node(list[0]), l.targetPHP(target), l.node(l.field(n, "body")), key)
	case "for_statement", "while_statement", "do_statement":
		return l.at(n, inputs.Nothing, l.node(l.field(n, "initialize")), l.at(n, inputs.Loop, l.condition(l.field(n, "condition")), nil, l.node(l.field(n, "body"))))
	case "switch_statement":
		value := l.at(n, inputs.Compare, l.node(l.field(n, "condition")))
		value.Text = "switch " + l.shown(l.field(n, "condition"))
		var cases []*inputs.Node
		for _, c := range named(l.field(n, "body")) {
			body, what := named(c), l.field(c, "value")
			body = slices.DeleteFunc(body, func(x *ts.Node) bool { return what != nil && x.StartByte() == what.StartByte() })
			cases = append(cases, l.block(c, body))
		}
		return l.at(n, inputs.Block, value, l.oneOf(n, cases))
	case "try_statement":
		out := l.at(n, inputs.Block, l.at(n, inputs.If, nil, l.node(l.field(n, "body")), nil))
		for _, c := range list {
			switch l.kind(c) {
			case "catch_clause":
				out.X = append(out.X, l.at(c, inputs.If, nil, l.node(l.field(c, "body")), nil))
			case "finally_clause":
				out.X = append(out.X, l.node(l.field(c, "body")))
			}
		}
		return out
	case "return_statement":
		return l.at(n, inputs.Return, first())
	case "throw_expression", "continue_statement", "exit_statement":
		return l.at(n, inputs.Stop, l.nodes(list)...)
	case "compound_statement", "colon_block", "else_clause":
		return l.block(n, list)
	}
	return l.parts(n)
}

func (l *lowerer) interpolated(n *ts.Node, list []*ts.Node) *inputs.Node {
	out := l.at(n, inputs.Concat)
	for _, c := range list {
		switch l.kind(c) {
		case "string_content", "escape_sequence", "heredoc_start", "heredoc_end":
			out.X = append(out.X, l.constant(c, l.text(c)))
		default:
			out.X = append(out.X, l.node(c))
		}
	}
	return out
}

func (l *lowerer) targetPHP(n *ts.Node) *inputs.Node {
	if n == nil {
		return nil
	}
	if k := l.kind(n); k != "list_literal" && k != "array_creation_expression" {
		return l.node(n)
	}
	out := l.at(n, inputs.Pattern)
	place, key := 0, ""
	// "'a' => $a, $b" comes as three children with the signs between them.
	for _, c := range n.Children() {
		switch text := l.text(c); {
		case text == ",":
			place++
			key = ""
		case !c.IsNamed():
		case l.kind(c) == "string":
			key = unquote(text)
		case l.kind(c) == "array_element_initializer":
			parts := named(c)
			if len(parts) == 2 && l.kind(parts[0]) == "string" {
				out.X = append(out.X, l.named(c, inputs.Entry, unquote(l.text(parts[0])), l.targetPHP(parts[1])))
			} else if len(parts) == 1 {
				out.X = append(out.X, l.named(c, inputs.Entry, element(place), l.targetPHP(parts[0])))
			}
		default:
			name := key
			if name == "" {
				name = element(place)
			}
			out.X = append(out.X, l.named(c, inputs.Entry, name, l.targetPHP(c)))
		}
	}
	return out
}

func (l *lowerer) ifPHP(n *ts.Node) *inputs.Node {
	// The branches are given one after the other; an elseif is one more of them.
	var rest []*ts.Node
	for i, c := range n.Children() {
		if n.FieldNameForChild(i, l.lang) == "alternative" {
			rest = append(rest, c)
		}
	}
	var other *inputs.Node
	for i := len(rest) - 1; i >= 0; i-- {
		if l.kind(rest[i]) == "else_clause" {
			other = l.node(l.field(rest[i], "body"))
			continue
		}
		other = l.at(rest[i], inputs.If, l.condition(l.field(rest[i], "condition")), l.node(l.field(rest[i], "body")), other)
	}
	return l.at(n, inputs.If, l.condition(l.field(n, "condition")), l.node(l.field(n, "body")), other)
}

func (l *lowerer) matchPHP(n *ts.Node) *inputs.Node {
	what := l.field(n, "condition")
	value := l.at(n, inputs.Compare, l.node(what))
	value.Text = "match " + l.shown(what)
	out := l.at(n, inputs.Either, l.at(n, inputs.Nothing, value))
	for _, c := range named(l.field(n, "body")) {
		if conds := l.field(c, "conditional_expressions"); conds != nil {
			out.X = append(out.X, l.at(c, inputs.Nothing, l.nodes(named(conds))...))
		}
		if v := l.field(c, "return_expression"); v != nil {
			out.X = append(out.X, l.node(v))
		}
	}
	return out
}

func (l *lowerer) callPHP(n *ts.Node, kind string) *inputs.Node {
	out := l.at(n, inputs.Call)
	out.Text = l.shown(n)
	callee := l.field(n, l.g.calls[kind])
	args := l.field(n, "arguments")
	var on *inputs.Node
	switch kind {
	case "object_creation_expression":
		out.Op = inputs.Make
		for _, c := range named(n) {
			switch l.kind(c) {
			case "arguments":
				args = c
			case "name", "qualified_name", "relative_scope":
				callee = c
				out.Name = l.className(c)
			}
		}
	case "scoped_call_expression":
		scope := l.field(n, "scope")
		switch {
		case scope == nil:
		case slices.Contains([]string{"self", "static", "parent"}, l.text(scope)):
			on = l.named(scope, inputs.Var, "this")
		case l.kind(scope) == "name" || l.kind(scope) == "qualified_name":
			on = l.named(scope, inputs.Class, l.className(scope))
		default:
			on = l.node(scope)
		}
	case "function_call_expression":
		if callee != nil && l.kind(callee) != "name" && l.kind(callee) != "qualified_name" { // $f(…)
			on, callee = l.node(callee), nil
		}
	default:
		on = l.node(l.field(n, "object"))
	}
	if name := l.calledName(callee); name != nil {
		p := name.StartPoint()
		out.Line, out.Col = int(p.Row)+1, int(p.Column)+1
		if out.Op != inputs.Make && l.kind(name) == "name" {
			out.Name = l.text(name)
		}
	}
	out.X = append([]*inputs.Node{on}, l.nodes(named(args))...)
	return out
}
