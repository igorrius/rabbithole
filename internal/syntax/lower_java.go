package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/inputs"
)

var (
	javaList    = regexp.MustCompile(`^(List|Set|Collection|Iterable|Stream|Flux|Page|Slice|ArrayList|LinkedList|HashSet|SortedSet|Queue|Deque|Iterator)$`)
	javaMap     = regexp.MustCompile(`^(\w*Map|JSONObject|ObjectNode)$`)
	javaThrough = regexp.MustCompile(`^(Optional|Mono|ResponseEntity|HttpEntity|RequestEntity|CompletableFuture|CompletionStage|Future|Uni|JsonNullable|Supplier)$`)
)

func (l *lowerer) scanJava(n *ts.Node) {
	switch kind := l.kind(n); kind {
	case "class_declaration", "record_declaration", "interface_declaration", "enum_declaration":
		was := l.class
		l.class = l.nameOf(n)
		l.classJava(n)
		l.scan(l.field(n, "body"))
		l.class = was
		return
	case "method_declaration", "constructor_declaration", "compact_constructor_declaration":
		l.out.Funcs = append(l.out.Funcs, l.functionJava(n))
		return
	}
	l.scan(n)
}

// classJava reads the fields of a class.
func (l *lowerer) classJava(n *ts.Node) {
	out := &inputs.Type{Path: l.out.Path, Name: l.class, Enum: l.kind(n) == "enum_declaration", Marks: l.marksBraces(n)}
	for _, c := range named(n) {
		switch l.kind(c) {
		case "superclass", "super_interfaces", "extends_interfaces":
			list := named(c)
			if len(list) == 1 && l.kind(list[0]) == "type_list" {
				list = named(list[0])
			}
			for _, t := range list {
				out.Bases = append(out.Bases, strings.Join(strings.Fields(l.text(t)), ""))
			}
			if len(list) > 0 && l.kind(c) != "super_interfaces" {
				l.out.Parents[l.class] = lastName(l.madeOf(list[0]))
			}
		case "formal_parameters":
			for _, p := range l.paramsJava(c) {
				out.Fields = append(out.Fields, inputs.Attr{Name: p.Target.Name, Type: p.Type, Marks: p.Marks, Path: l.out.Path, Text: l.shown(c), Open: true})
			}
		}
	}
	for _, c := range named(l.field(n, "body")) {
		switch l.kind(c) {
		case "constructor_declaration":
			out.Built = true
		case "field_declaration":
			static := l.modified(c, "static")
			for _, d := range named(c) {
				if l.kind(d) != "variable_declarator" {
					continue
				}
				name, value := l.variable(d)
				if static {
					if value != nil {
						l.out.Globals[l.class+"::"+l.text(name)] = l.node(value)
					}
					continue
				}
				out.Fields = append(out.Fields, inputs.Attr{Name: l.text(name), Type: l.typeJava(l.field(c, "type")), Marks: l.marksBraces(c), Path: l.out.Path, Text: l.shown(c), Open: true})
			}
		}
	}
	l.out.Types[l.class] = out
}

// marksBraces are the annotations or attributes of a declaration, as calls.
func (l *lowerer) marksBraces(n *ts.Node) []*inputs.Node {
	var out []*inputs.Node
	for _, a := range l.annotations(n) {
		m := l.named(a.node, inputs.Call, a.name, nil)
		m.Text = l.shown(a.node)
		args, names := l.arguments(a.node)
		for _, x := range args {
			if !slices.ContainsFunc(sorted(names), func(k string) bool { return names[k] == x }) {
				m.X = append(m.X, l.node(x))
			}
		}
		for _, k := range sorted(names) {
			m.X = append(m.X, l.named(names[k], inputs.Entry, k, l.node(names[k])))
		}
		out = append(out, m)
	}
	return out
}

func sorted(names map[string]*ts.Node) []string {
	out := make([]string, 0, len(names))
	for k := range names {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// typeJava is a type without what is around it.
func (l *lowerer) typeJava(n *ts.Node) string {
	if n == nil {
		return ""
	}
	list := named(n)
	switch l.kind(n) {
	case "generic_type":
		if len(list) < 2 {
			return l.typeJava(firstOf(list))
		}
		name := l.typeJava(list[0])
		arg := l.typeJava(firstOf(named(list[1])))
		switch {
		case javaList.MatchString(name):
			return "[]" + strings.TrimPrefix(arg, "[]")
		case javaMap.MatchString(name):
			return "map"
		case javaThrough.MatchString(name) && arg != "":
			return arg
		}
		return name
	case "array_type":
		t := l.typeJava(l.field(n, "element"))
		if t == "byte" {
			return "bytes"
		}
		return "[]" + t
	case "annotated_type":
		if len(list) > 0 {
			return l.typeJava(list[len(list)-1])
		}
	case "wildcard":
		return ""
	}
	name := lastName(l.text(n))
	switch {
	case name == "var":
		return ""
	case javaMap.MatchString(name):
		return "map"
	}
	return name
}

func (l *lowerer) paramsJava(n *ts.Node) []inputs.Param {
	var out []inputs.Param
	for _, p := range named(n) {
		switch l.kind(p) {
		case "identifier": // of a lambda
			out = append(out, inputs.Param{Target: l.local(p, "")})
		case "formal_parameter":
			if name := l.field(p, "name"); name != nil {
				t := l.typeJava(l.field(p, "type"))
				out = append(out, inputs.Param{Target: l.local(name, t), Type: t, Marks: l.marksBraces(p)})
			}
		case "spread_parameter":
			for _, c := range named(p) {
				if name := l.field(c, "name"); l.kind(c) == "variable_declarator" && name != nil {
					out = append(out, inputs.Param{Target: l.local(name, ""), Rest: true})
				}
			}
		}
	}
	return out
}

// local is a variable where it is declared.
func (l *lowerer) local(n *ts.Node, typ string) *inputs.Node {
	out := l.named(n, inputs.Var, l.text(n))
	out.New, out.Text = true, typ
	return out
}

func (l *lowerer) functionJava(n *ts.Node) *inputs.Func {
	params := l.field(n, "parameters")
	var list []inputs.Param
	if params != nil && l.kind(params) == "identifier" {
		list = []inputs.Param{{Target: l.local(params, "")}}
	} else {
		list = l.paramsJava(params)
	}
	compact := l.kind(n) == "compact_constructor_declaration"
	if t := l.out.Types[l.class]; compact && t != nil {
		for _, f := range t.Fields {
			v := l.named(n, inputs.Var, f.Name)
			v.New, v.Text = true, f.Type
			list = append(list, inputs.Param{Target: v, Type: f.Type})
		}
	}
	fn := l.function(n, l.nameOf(n), list)
	fn.Marks, fn.Returns = l.marksBraces(n), l.typeJava(l.field(n, "type"))
	if compact {
		body := l.at(n, inputs.Block, fn.Body)
		for _, p := range list {
			body.X = append(body.X, l.at(n, inputs.Assign, l.named(n, inputs.Field, p.Target.Name, l.named(n, inputs.Var, "this")), l.named(n, inputs.Var, p.Target.Name)))
		}
		fn.Body = body
	}
	return fn
}

func lowerJava(l *lowerer, n *ts.Node) *inputs.Node {
	list := named(n)
	first := func() *inputs.Node {
		if len(list) == 0 {
			return l.at(n, inputs.Nothing)
		}
		return l.node(list[0])
	}
	switch kind := l.kind(n); kind {
	case "identifier", "type_identifier":
		return l.named(n, inputs.Var, l.text(n))
	case "this", "super":
		return l.named(n, inputs.Var, "this")
	case "string_literal", "template_expression":
		s, _ := l.written(n)
		return l.constant(n, s)
	case "character_literal":
		return l.constant(n, unquote(l.text(n)))
	case "decimal_integer_literal", "decimal_floating_point_literal", "true", "false":
		return l.constant(n, l.text(n))
	case "class_literal":
		return l.named(n, inputs.Class, l.typeJava(firstOf(list)))
	case "field_access":
		f := l.field(n, "field")
		if f == nil || l.kind(f) == "this" {
			return l.named(n, inputs.Var, "this")
		}
		return l.named(n, inputs.Field, l.text(f), l.node(l.field(n, "object")))
	case "array_access":
		out := l.at(n, inputs.Elem, l.node(l.field(n, "array")), l.node(l.field(n, "index")))
		out.Text = l.shown(n)
		return out
	case "parenthesized_expression", "expression_statement", "labeled_statement":
		if kind == "labeled_statement" && len(list) > 1 {
			return l.node(list[1])
		}
		return first()
	case "method_invocation":
		return l.callJava(n)
	case "object_creation_expression":
		return l.callJava(n)
	case "array_creation_expression":
		if v := l.field(n, "value"); v != nil {
			return l.node(v)
		}
		return l.at(n, inputs.Nothing)
	case "array_initializer", "element_value_array_initializer":
		return l.at(n, inputs.List, l.nodes(list)...)
	case "lambda_expression":
		return l.functionNode(n)
	case "method_reference":
		return l.referenceJava(n, list)
	case "class_declaration", "record_declaration", "interface_declaration", "enum_declaration", "null_literal", "break_statement", "update_expression", "class_body":
		return l.at(n, inputs.Nothing)
	case "local_variable_declaration":
		return l.localsBraces(n, list, l.typeJava(l.field(n, "type")))
	case "assignment_expression":
		return l.assignBraces(n)
	case "binary_expression":
		return l.binaryBraces(n)
	case "instanceof_expression":
		left := l.node(l.field(n, "left"))
		out := l.compare(n, true, left)
		if name := l.field(n, "name"); name != nil {
			return l.at(n, inputs.Nothing, out, l.at(n, inputs.Assign, l.local(name, l.typeJava(l.field(n, "right"))), left))
		}
		return out
	case "unary_expression":
		arg := l.field(n, "operand")
		if l.operator(n) == "!" {
			return l.at(n, inputs.Nothing, l.conditionBraces(arg))
		}
		return l.convert(n, inputs.KindNumber, l.node(arg))
	case "cast_expression":
		return l.castBraces(n, l.typeJava(l.field(n, "type")), l.node(l.field(n, "value")))
	case "ternary_expression":
		return l.at(n, inputs.Either, l.at(n, inputs.Nothing, l.conditionBraces(l.field(n, "condition"))), l.node(l.field(n, "consequence")), l.node(l.field(n, "alternative")))
	case "if_statement":
		return l.at(n, inputs.If, l.conditionBraces(l.field(n, "condition")), l.node(l.field(n, "consequence")), l.node(l.field(n, "alternative")))
	case "enhanced_for_statement":
		return l.at(n, inputs.Loop, l.node(l.field(n, "value")), l.local(l.field(n, "name"), l.typeJava(l.field(n, "type"))), l.node(l.field(n, "body")))
	case "for_statement", "while_statement", "do_statement":
		return l.at(n, inputs.Nothing, l.node(l.field(n, "init")), l.at(n, inputs.Loop, l.conditionBraces(l.field(n, "condition")), nil, l.node(l.field(n, "body"))))
	case "switch_expression":
		return l.switchBraces(n, l.field(n, "condition"), named(l.field(n, "body")))
	case "try_statement", "try_with_resources_statement":
		out := l.at(n, inputs.Block)
		for _, r := range named(l.field(n, "resources")) {
			if name := l.field(r, "name"); name != nil {
				out.X = append(out.X, l.at(r, inputs.Assign, l.local(name, l.typeJava(l.field(r, "type"))), l.node(l.field(r, "value"))))
			}
		}
		return l.tryBraces(n, out)
	case "synchronized_statement":
		return l.node(l.field(n, "body"))
	case "return_statement":
		return l.at(n, inputs.Return, first())
	case "throw_statement", "continue_statement":
		return l.at(n, inputs.Stop, l.nodes(list)...)
	case "block", "constructor_body":
		return l.block(n, list)
	}
	return l.parts(n)
}

func (l *lowerer) callJava(n *ts.Node) *inputs.Node {
	made := l.kind(n) == "object_creation_expression"
	out := l.at(n, inputs.Call)
	out.Text = l.shown(n)
	what := l.field(n, "name")
	var on *inputs.Node
	if made {
		out.Op, what = inputs.Make, l.field(n, "type")
	} else if o := l.field(n, "object"); o != nil {
		on = l.node(o)
	}
	if name := l.calledName(what); name != nil {
		p := name.StartPoint()
		out.Name, out.Line, out.Col = l.text(name), int(p.Row)+1, int(p.Column)+1
	}
	out.X = append([]*inputs.Node{on}, l.nodes(named(l.field(n, "arguments")))...)
	return out
}

// referenceJava is Order::getName or this::save as a function. Whether the first one is
// called on what it is given or with it is left open.
func (l *lowerer) referenceJava(n *ts.Node, list []*ts.Node) *inputs.Node {
	x := l.named(n, inputs.Var, "it")
	declared := l.named(n, inputs.Var, "it")
	declared.New = true
	if len(list) == 0 {
		return l.at(n, inputs.Nothing)
	}
	call := l.at(n, inputs.Call)
	call.Text = l.shown(n)
	switch on := l.node(list[0]); {
	case len(list) == 1: // Order::new
		call.Op, call.Name = inputs.Make, l.typeJava(list[0])
		call.X = []*inputs.Node{nil, x}
	default:
		name := list[len(list)-1]
		p := name.StartPoint()
		call.Name, call.Line, call.Col = l.text(name), int(p.Row)+1, int(p.Column)+1
		if on.Op == inputs.Var && inputs.IsClass(on.Name) {
			on = x
		}
		call.X = []*inputs.Node{on, x}
	}
	out := l.at(n, inputs.Function)
	out.Fn = &inputs.Func{Path: l.out.Path, Class: l.class, Params: []inputs.Param{{Target: declared}}, Body: call, Start: int(n.StartByte()), End: int(n.EndByte())}
	return out
}

// What follows is the same for Java and C#.

// localsBraces are variables with their type.
func (l *lowerer) localsBraces(n *ts.Node, list []*ts.Node, typ string) *inputs.Node {
	out := l.at(n, inputs.Nothing)
	for _, c := range list {
		if l.kind(c) != "variable_declarator" {
			continue
		}
		name, value := l.variable(c)
		v := l.at(c, inputs.Nothing)
		if value != nil {
			v = made(l.node(value), typ)
		}
		if name == nil || l.kind(name) == "tuple_pattern" { // var (a, b) = f()
			if p := firstOf(named(c)); l.kind(p) == "tuple_pattern" {
				out.X = append(out.X, l.at(c, inputs.Assign, l.targetBraces(p), v))
			}
			continue
		}
		out.X = append(out.X, l.at(c, inputs.Assign, l.local(name, typ), v))
	}
	return out
}

func (l *lowerer) assignBraces(n *ts.Node) *inputs.Node {
	left, right := l.field(n, "left"), l.node(l.field(n, "right"))
	op := inputs.Math
	switch l.text(l.field(n, "operator")) {
	case "=":
		return l.at(n, inputs.Assign, l.targetBraces(left), right)
	case "+=":
		op = inputs.Concat
	case "??=", "|=", "&=":
		op = inputs.Either
	}
	return l.at(n, inputs.Assign, l.targetBraces(left), l.at(n, op, l.node(left), right))
}

// targetBraces is what gets a value; "(a, b) = f()" of C# gives several.
func (l *lowerer) targetBraces(n *ts.Node) *inputs.Node {
	if n == nil {
		return nil
	}
	if k := l.kind(n); k != "tuple_expression" && k != "tuple_pattern" {
		return l.node(n)
	}
	out := l.at(n, inputs.Pattern)
	for i, c := range named(n) {
		var to *inputs.Node
		switch l.kind(c) {
		case "identifier":
			to = l.local(c, "")
		case "argument":
			c = firstOf(named(c))
			to = l.targetBraces(c)
			if d := l.field(c, "name"); l.kind(c) == "declaration_expression" && d != nil {
				to = l.local(d, "")
			}
		default:
			to = l.targetBraces(c)
		}
		out.X = append(out.X, l.named(n, inputs.Entry, element(i), to))
	}
	return out
}

func (l *lowerer) binaryBraces(n *ts.Node) *inputs.Node {
	left, right := l.field(n, "left"), l.field(n, "right")
	switch op := l.text(l.field(n, "operator")); op {
	case "+":
		return l.at(n, inputs.Concat, l.node(left), l.node(right))
	case "??":
		return l.at(n, inputs.Either, l.node(left), l.node(right))
	case "&&", "||":
		return l.at(n, inputs.Nothing, l.conditionBraces(left), l.conditionBraces(right))
	case "==", "!=", "<", ">", "<=", ">=":
		return l.comparison(n, op)
	}
	return l.at(n, inputs.Math, l.node(left), l.node(right))
}

func (l *lowerer) conditionBraces(n *ts.Node) *inputs.Node {
	for n != nil && l.kind(n) == "parenthesized_expression" {
		n = firstOf(named(n))
	}
	if n == nil {
		return nil
	}
	switch l.kind(n) {
	case "identifier", "field_access", "member_access_expression", "array_access", "element_access_expression":
		return l.compare(n, true, l.node(n))
	}
	return l.node(n)
}

func (l *lowerer) castBraces(n *ts.Node, typ string, v *inputs.Node) *inputs.Node {
	switch typ {
	case "int", "long", "short", "byte", "double", "float", "decimal", "Integer", "Long", "Double", "BigDecimal", "uint", "ulong":
		return l.convert(n, inputs.KindNumber, v)
	case "bool", "boolean", "Boolean":
		return l.convert(n, inputs.KindBool, v)
	}
	return v
}

func (l *lowerer) tryBraces(n *ts.Node, out *inputs.Node) *inputs.Node {
	out.X = append(out.X, l.at(n, inputs.If, nil, l.node(l.field(n, "body")), nil))
	for _, c := range named(n) {
		switch l.kind(c) {
		case "catch_clause":
			body := l.block(c, l.steps(l.field(c, "body")))
			if _, name := l.caughtIn(c); name != "" {
				v := l.named(c, inputs.Var, name)
				v.New = true
				body.X = append([]*inputs.Node{l.at(c, inputs.Assign, v, l.at(c, inputs.Nothing))}, body.X...)
			}
			out.X = append(out.X, l.at(c, inputs.If, nil, body, nil))
		case "finally_clause":
			out.X = append(out.X, l.block(c, l.steps(c)))
		}
	}
	return out
}

// switchBraces is a statement, or an expression whose value is one of those of its arms.
func (l *lowerer) switchBraces(n, what *ts.Node, arms []*ts.Node) *inputs.Node {
	value := l.at(n, inputs.Compare, l.node(what))
	value.Text = "switch " + strings.Trim(l.shown(what), "()")
	statement := l.kind(n) == "switch_statement"
	if p := n.Parent(); p != nil && l.kind(n) == "switch_expression" && (l.kind(p) == "block" || l.kind(p) == "expression_statement") {
		statement = true
	}
	var cases []*inputs.Node
	for _, a := range arms {
		var body []*ts.Node
		if all := named(a); l.kind(a) == "switch_expression_arm" && len(all) > 0 {
			cases = append(cases, l.node(all[len(all)-1]))
			continue
		}
		for _, c := range named(a) {
			if k := l.kind(c); k != "switch_label" && !strings.HasSuffix(k, "_pattern") && k != "discard" && k != "when_clause" && !isComment(k) {
				body = append(body, c)
			}
		}
		if statement {
			cases = append(cases, l.block(a, body))
			continue
		}
		for _, c := range body {
			if l.kind(c) == "block" {
				cases = append(cases, l.yields(c)...)
			} else {
				cases = append(cases, l.node(c))
			}
		}
	}
	if statement {
		return l.at(n, inputs.Block, value, l.oneOf(n, cases))
	}
	return l.at(n, inputs.Either, append([]*inputs.Node{l.at(n, inputs.Nothing, value)}, cases...)...)
}

func (l *lowerer) yields(n *ts.Node) []*inputs.Node {
	var out []*inputs.Node
	for _, c := range named(n) {
		if l.kind(c) == "yield_statement" {
			out = append(out, l.node(firstOf(named(c))))
			continue
		}
		out = append(out, l.yields(c)...)
	}
	return out
}
