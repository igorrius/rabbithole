package syntax

import (
	"cmp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/inputs"
)

// scan finds the functions, constants and classes of a file.
func (l *lowerer) scan(n *ts.Node) {
	for _, c := range named(n) {
		if l.g.id == "php" {
			l.scanPHP(c)
		} else {
			l.scanTS(c)
		}
	}
}

func (l *lowerer) scanTS(n *ts.Node) {
	switch l.kind(n) {
	case "class_declaration", "abstract_class_declaration", "class":
		was := l.class
		l.class = l.nameOf(n)
		l.scan(l.field(n, "body"))
		l.class = was
		return
	case "function_declaration", "generator_function_declaration", "method_definition", "arrow_function", "function_expression", "generator_function":
		l.out.Funcs = append(l.out.Funcs, l.functionTS(n))
		return // those within belong to it
	case "variable_declarator":
		if p := n.Parent(); p != nil && p.Parent() != nil && (p.Parent() == l.root || l.kind(p.Parent()) == "export_statement") {
			if name, value := l.field(n, "name"), l.field(n, "value"); value != nil && l.kind(name) == "identifier" && l.view.function(value) == nil {
				l.out.Globals[l.text(name)] = l.node(value)
			}
		}
	}
	l.scan(n)
}

func (l *lowerer) nameOf(n *ts.Node) string {
	if name := l.field(n, "name"); name != nil {
		return l.text(name)
	}
	return ""
}

func (l *lowerer) functionTS(n *ts.Node) *inputs.Func {
	var params []inputs.Param
	if p := l.field(n, "parameter"); p != nil { // x => …
		params = append(params, inputs.Param{Target: l.target(p)})
	}
	for _, p := range named(l.field(n, "parameters")) {
		pattern := l.field(p, "pattern")
		if pattern == nil {
			if isComment(l.kind(p)) {
				continue
			}
			pattern = p
		}
		if l.kind(pattern) == "this" {
			continue // only a type
		}
		out := inputs.Param{Rest: l.kind(pattern) == "rest_pattern", Default: l.node(l.field(p, "value"))}
		if t := l.field(p, "type"); t != nil {
			out.Type = strings.TrimSpace(strings.TrimLeft(l.text(t), ": "))
		}
		if list := named(pattern); out.Rest && len(list) > 0 {
			pattern = list[0]
		}
		out.Target = l.target(pattern)
		params = append(params, out)
	}
	return l.function(n, l.nameOf(n), params)
}

// target is what a value is put into.
func (l *lowerer) target(n *ts.Node) *inputs.Node {
	switch l.kind(n) {
	case "identifier", "shorthand_property_identifier_pattern":
		return l.named(n, inputs.Var, l.text(n))
	case "object_pattern":
		out := l.at(n, inputs.Pattern)
		for _, c := range named(n) {
			switch l.kind(c) {
			case "shorthand_property_identifier_pattern":
				out.X = append(out.X, l.named(c, inputs.Entry, l.text(c), l.target(c)))
			case "object_assignment_pattern":
				if left := l.field(c, "left"); left != nil {
					out.X = append(out.X, l.named(c, inputs.Entry, l.text(left), l.target(left), l.node(l.field(c, "right"))))
				}
			case "pair_pattern":
				if e := l.entryTarget(c, l.field(c, "value")); e != nil {
					if k := l.field(c, "key"); k != nil {
						e.Name = strings.Trim(l.text(k), "\"'")
					}
					out.X = append(out.X, e)
				}
			case "rest_pattern":
				if list := named(c); len(list) > 0 {
					out.X = append(out.X, l.named(c, inputs.Entry, "...", l.target(list[0])))
				}
			}
		}
		return out
	case "array_pattern":
		out := l.at(n, inputs.Pattern)
		i := 0
		for _, c := range n.Children() {
			switch {
			case l.text(c) == ",":
				i++
			case !c.IsNamed():
			case l.kind(c) == "rest_pattern":
				if list := named(c); len(list) > 0 {
					out.X = append(out.X, l.named(c, inputs.Entry, "...", l.target(list[0])))
				}
			default:
				if e := l.entryTarget(c, c); e != nil {
					e.Name = element(i)
					out.X = append(out.X, e)
				}
			}
		}
		return out
	case "assignment_pattern":
		return l.target(l.field(n, "left"))
	case "non_null_expression", "as_expression", "parenthesized_expression", "satisfies_expression":
		if list := named(n); len(list) > 0 {
			return l.target(list[0])
		}
	}
	return l.node(n)
}

// entryTarget is a part of a pattern, with its default.
func (l *lowerer) entryTarget(at, n *ts.Node) *inputs.Node {
	if n == nil {
		return nil
	}
	if l.kind(n) == "assignment_pattern" {
		return l.at(at, inputs.Entry, l.target(l.field(n, "left")), l.node(l.field(n, "right")))
	}
	return l.at(at, inputs.Entry, l.target(n))
}

func (l *lowerer) templateTS(n *ts.Node) (text string, x []*inputs.Node) {
	var b strings.Builder
	for _, c := range named(n) {
		if l.kind(c) == "template_substitution" {
			b.WriteString("%s")
			if list := named(c); len(list) > 0 {
				x = append(x, l.node(list[0]))
			}
			continue
		}
		b.WriteString(l.text(c))
	}
	return b.String(), x
}

func lowerTS(l *lowerer, n *ts.Node) *inputs.Node {
	list := named(n)
	first := func() *inputs.Node {
		if len(list) == 0 {
			return l.at(n, inputs.Nothing)
		}
		return l.node(list[0])
	}
	switch kind := l.kind(n); kind {
	case "identifier", "shorthand_property_identifier":
		if l.text(n) == "undefined" {
			return l.at(n, inputs.Nothing)
		}
		return l.named(n, inputs.Var, l.text(n))
	case "this", "super":
		return l.named(n, inputs.Var, "this")
	case "string":
		return l.constant(n, unquote(l.text(n)))
	case "number":
		return l.constant(n, l.text(n))
	case "regex":
		out := l.constant(n, l.text(n))
		out.Kind = "regex"
		return out
	case "template_string":
		out := l.at(n, inputs.Concat)
		for _, c := range list {
			if l.kind(c) == "template_substitution" {
				out.X = append(out.X, l.node(firstOf(named(c))))
				continue
			}
			out.X = append(out.X, l.constant(c, l.text(c)))
		}
		return out
	case "member_expression":
		return l.named(n, inputs.Field, l.text(l.field(n, "property")), l.node(l.field(n, "object")))
	case "subscript_expression":
		out := l.at(n, inputs.Elem, l.node(l.field(n, "object")), l.node(l.field(n, "index")))
		out.Text = l.shown(n)
		return out
	case "parenthesized_expression", "non_null_expression", "as_expression", "satisfies_expression", "await_expression", "expression_statement", "instantiation_expression":
		return first()
	case "sequence_expression":
		if len(list) == 0 {
			return first()
		}
		return l.at(n, inputs.Either, l.nodes(list)...)
	case "type_assertion":
		if len(list) > 0 {
			return l.node(list[len(list)-1])
		}
	case "call_expression", "new_expression":
		return l.callTS(n, kind == "new_expression")
	case "object":
		out := l.at(n, inputs.Object)
		for _, c := range list {
			switch l.kind(c) {
			case "shorthand_property_identifier":
				out.X = append(out.X, l.named(c, inputs.Entry, l.text(c), l.node(c)))
			case "pair":
				key := l.field(c, "key")
				e := l.at(c, inputs.Entry, l.node(l.field(c, "value")))
				e.Text = l.shown(c)
				if l.kind(key) != "computed_property_name" {
					e.Name = strings.Trim(l.text(key), "\"'")
				}
				out.X = append(out.X, e)
			case "spread_element":
				out.X = append(out.X, l.at(c, inputs.Spread, l.node(firstOf(named(c)))))
			case "method_definition":
				out.X = append(out.X, l.named(c, inputs.Entry, l.nameOf(c), l.functionNode(c)))
			}
		}
		return out
	case "array":
		return l.at(n, inputs.List, l.nodes(list)...)
	case "spread_element":
		return l.at(n, inputs.Spread, first())
	case "arrow_function", "function_expression", "generator_function":
		return l.functionNode(n)
	case "function_declaration", "generator_function_declaration":
		return l.at(n, inputs.Assign, l.named(n, inputs.Var, l.nameOf(n)), l.functionNode(n))
	case "class_declaration", "class", "abstract_class_declaration", "interface_declaration", "type_alias_declaration", "enum_declaration", "import_statement":
		return l.at(n, inputs.Nothing)
	case "lexical_declaration", "variable_declaration":
		out := l.at(n, inputs.Nothing)
		for _, c := range list {
			if name, value := l.field(c, "name"), l.field(c, "value"); name != nil {
				v := l.node(value)
				if v == nil {
					v = l.at(c, inputs.Nothing)
				}
				out.X = append(out.X, l.at(c, inputs.Assign, l.target(name), v))
			}
		}
		return out
	case "assignment_expression":
		return l.at(n, inputs.Assign, l.target(l.field(n, "left")), l.node(l.field(n, "right")))
	case "augmented_assignment_expression":
		left, right := l.field(n, "left"), l.node(l.field(n, "right"))
		op := inputs.Math
		switch l.operator(n) {
		case "+=":
			op = inputs.Concat
		case "??=", "||=", "&&=":
			op = inputs.Either
		}
		return l.at(n, inputs.Assign, l.target(left), l.at(n, op, l.node(left), right))
	case "binary_expression":
		left, right := l.field(n, "left"), l.field(n, "right")
		switch op := l.operator(n); op {
		case "+":
			return l.at(n, inputs.Concat, l.node(left), l.node(right))
		case "-", "*", "/", "%", "**", "|", "&", "^", "<<", ">>", ">>>":
			return l.at(n, inputs.Math, l.node(left), l.node(right))
		case "??", "||":
			return l.at(n, inputs.Either, l.node(left), l.node(right))
		case "&&":
			return l.at(n, inputs.Either, l.condition(left), l.node(right))
		case "in":
			return l.compare(n, false, l.node(left), l.node(right))
		case "===", "!==", "==", "!=", "<", ">", "<=", ">=", "instanceof":
			return l.comparison(n, op)
		}
	case "unary_expression":
		arg := l.field(n, "argument")
		switch l.operator(n) {
		case "!":
			return l.at(n, inputs.Nothing, l.condition(arg))
		case "+", "-", "~":
			return l.convert(n, inputs.KindNumber, l.node(arg))
		case "typeof":
			return l.node(arg)
		}
	case "update_expression":
		return l.at(n, inputs.Nothing)
	case "ternary_expression":
		return l.at(n, inputs.Either, l.at(n, inputs.Nothing, l.condition(l.field(n, "condition"))), l.node(l.field(n, "consequence")), l.node(l.field(n, "alternative")))
	case "if_statement":
		var other *inputs.Node
		if alt := l.field(n, "alternative"); alt != nil {
			other = l.block(alt, named(alt))
		}
		return l.at(n, inputs.If, l.condition(l.field(n, "condition")), l.node(l.field(n, "consequence")), other)
	case "for_in_statement":
		over := l.node(l.field(n, "right"))
		target := l.target(l.field(n, "left"))
		if slices.ContainsFunc(n.Children(), func(c *ts.Node) bool { return !c.IsNamed() && l.text(c) == "in" }) { // the names
			return l.at(n, inputs.Loop, over, nil, l.node(l.field(n, "body")), target)
		}
		return l.at(n, inputs.Loop, over, target, l.node(l.field(n, "body")))
	case "for_statement", "while_statement", "do_statement":
		init := l.field(n, "initializer")
		loop := l.at(n, inputs.Loop, l.condition(l.field(n, "condition")), nil, l.node(l.field(n, "body")))
		if init == nil {
			return loop
		}
		return l.at(n, inputs.Nothing, l.node(init), loop)
	case "switch_statement":
		return l.switchTS(n)
	case "try_statement":
		out := l.at(n, inputs.Block, l.at(n, inputs.If, nil, l.node(l.field(n, "body")), nil))
		if h := l.field(n, "handler"); h != nil {
			out.X = append(out.X, l.at(h, inputs.If, nil, l.node(l.field(h, "body")), nil))
		}
		if f := l.field(n, "finalizer"); f != nil {
			out.X = append(out.X, l.node(l.field(f, "body")))
		}
		return out
	case "return_statement":
		return l.at(n, inputs.Return, first())
	case "throw_statement", "continue_statement":
		return l.at(n, inputs.Stop, l.nodes(list)...)
	case "statement_block", "else_clause", "program":
		// Functions are there before the code around them runs.
		slices.SortStableFunc(list, func(a, b *ts.Node) int { return cmp.Compare(l.later(a), l.later(b)) })
		return l.block(n, list)
	case "string_fragment", "type_annotation", "type_arguments", "predefined_type", "break_statement":
		return l.at(n, inputs.Nothing)
	}
	return l.parts(n)
}

func (l *lowerer) later(n *ts.Node) int {
	if l.kind(n) == "function_declaration" {
		return 0
	}
	return 1
}

func firstOf(list []*ts.Node) *ts.Node {
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

func (l *lowerer) functionNode(n *ts.Node) *inputs.Node {
	out := l.at(n, inputs.Function)
	if l.g.id == "php" {
		out.Fn = l.functionPHP(n)
	} else {
		out.Fn = l.functionTS(n)
	}
	return out
}

func (l *lowerer) switchTS(n *ts.Node) *inputs.Node {
	value := l.at(n, inputs.Compare, l.node(l.field(n, "value")))
	value.Text = "switch " + l.shown(l.field(n, "value"))
	var cases []*inputs.Node
	for _, c := range named(l.field(n, "body")) {
		what := l.field(c, "value")
		var body []*ts.Node
		for _, x := range named(c) {
			if what == nil || x.StartByte() != what.StartByte() {
				body = append(body, x)
			}
		}
		cases = append(cases, l.block(c, body))
	}
	return l.at(n, inputs.Block, value, l.oneOf(n, cases))
}

// oneOf runs one of the blocks. Without a last one that always holds none may run, which
// changes little.
func (l *lowerer) oneOf(n *ts.Node, cases []*inputs.Node) *inputs.Node {
	if len(cases) == 0 {
		return l.at(n, inputs.Nothing)
	}
	out := cases[len(cases)-1]
	for i := len(cases) - 2; i >= 0; i-- {
		out = l.at(n, inputs.If, nil, cases[i], out)
	}
	return out
}

func (l *lowerer) callTS(n *ts.Node, made bool) *inputs.Node {
	field, op := "function", inputs.Call
	if made {
		field, op = "constructor", inputs.Make
	}
	callee := l.field(n, field)
	for callee != nil {
		k := l.kind(callee)
		if k != "parenthesized_expression" && k != "non_null_expression" && k != "await_expression" && k != "instantiation_expression" {
			break
		}
		callee = firstOf(named(callee))
	}
	args := l.field(n, "arguments")
	name := l.calledName(callee)
	if args != nil && l.kind(args) == "template_string" {
		out := l.at(n, inputs.Template)
		if name != nil {
			out.Name = l.text(name)
		}
		out.Text, out.X = l.templateTS(args)
		return out
	}
	out := l.at(n, op)
	out.Text = l.shown(n)
	var on *inputs.Node
	switch {
	case callee == nil:
	case l.kind(callee) == "member_expression":
		on = l.node(l.field(callee, "object"))
	case name == nil: // (…)(…)
		on = l.node(callee)
	}
	if name != nil {
		p := name.StartPoint()
		out.Name, out.Line, out.Col = l.text(name), int(p.Row)+1, int(p.Column)+1
	}
	out.X = append([]*inputs.Node{on}, l.nodes(named(args))...)
	return out
}

// unquote returns the text of a string, with the usual escapes read.
func unquote(s string) string {
	if len(s) >= 2 {
		s = s[1 : len(s)-1]
	}
	return strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\"`, `"`, `\'`, `'`).Replace(s)
}
