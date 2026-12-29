package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/inputs"
)

var (
	pyFlask    = regexp.MustCompile(`^(flask|quart|bottle|flask_restful|flask_restx|flask_login)(\.|$)`)
	pyList     = regexp.MustCompile(`^(list|List|Sequence|set|Set|tuple|Tuple|Iterable|Collection|frozenset|FrozenSet|MutableSequence|conlist)$`)
	pyMap      = regexp.MustCompile(`^(dict|Dict|Mapping|MutableMapping|OrderedDict|defaultdict)$`)
	pyThrough  = regexp.MustCompile(`^(Optional|Annotated|Mapped|Final|ClassVar|Required|NotRequired|Awaitable|Union)$`)
	pyConst    = regexp.MustCompile(`^(constr|conint|confloat|condecimal)$`)
	pyEnums    = regexp.MustCompile(`^(Enum|StrEnum|IntEnum|TextChoices|IntegerChoices)$`)
	pyCheckers = regexp.MustCompile(`^(field_validator|validator)$`)
)

func (l *lowerer) scanPY(n *ts.Node) {
	switch l.kind(n) {
	case "import_from_statement":
		l.importedPY(n)
		return
	case "class_definition":
		was := l.class
		l.class = l.nameOf(n)
		if l.class == "Meta" && was != "" {
			// What Django reads there belongs to the class around it.
			for _, c := range named(l.field(n, "body")) {
				for _, a := range append(named(c), c) {
					if name, value := l.field(a, "left"), l.field(a, "right"); l.kind(a) == "assignment" && name != nil && value != nil {
						l.out.Globals[was+"::Meta."+l.text(name)] = l.node(value)
					}
				}
			}
		}
		l.classPY(n)
		l.scan(l.field(n, "body"))
		l.class = was
		return
	case "function_definition":
		l.out.Funcs = append(l.out.Funcs, l.functionPY(n))
		return // those within belong to it
	case "assignment":
		if name, value := l.field(n, "left"), l.field(n, "right"); name != nil && value != nil && l.kind(name) == "identifier" {
			key := l.text(name)
			if l.class != "" {
				key = l.class + "::" + key
			}
			l.out.Globals[key] = l.node(value)
		}
	case "call":
		l.rulePY(n)
	}
	l.scan(n)
}

// rulePY adds rules.add_argument(…) at the top of a file or a class to what "rules" is, as
// if it were called on that right away. It returns the parser itself.
func (l *lowerer) rulePY(n *ts.Node) {
	fn := l.field(n, "function")
	if l.kind(fn) != "attribute" || l.text(l.field(fn, "attribute")) != "add_argument" {
		return
	}
	on := l.field(fn, "object")
	if l.kind(on) != "identifier" {
		return
	}
	key := l.text(on)
	if l.class != "" {
		key = l.class + "::" + key
	}
	if was := l.out.Globals[key]; was != nil {
		add := l.node(n)
		add.X[0] = was
		l.out.Globals[key] = add
	}
}

// importedPY keeps what stands for something else than its name: the request of Flask,
// and classes with another name.
func (l *lowerer) importedPY(n *ts.Node) {
	for local, f := range l.imported() {
		switch {
		case f.Name == "request" && pyFlask.MatchString(f.Pkg):
			l.out.Globals[local] = l.named(n, inputs.Var, inputs.PythonRequest)
		case f.Name != local && f.Name != "*" && inputs.IsClass(f.Name):
			l.out.Globals[local] = l.named(n, inputs.Class, f.Name)
		}
	}
}

// classPY reads the fields of a class that have a type.
func (l *lowerer) classPY(n *ts.Node) {
	out := &inputs.Type{Path: l.out.Path, Name: l.class}
	for _, b := range named(l.field(n, "superclasses")) {
		if l.kind(b) == "keyword_argument" || isComment(l.kind(b)) {
			continue
		}
		name, _ := l.typePY(b)
		if name == "" {
			continue
		}
		out.Bases = append(out.Bases, name)
		out.Enum = out.Enum || pyEnums.MatchString(name)
		l.out.Parents[l.class] = name // the last one, as those before it only add something
	}
	l.out.Types[l.class] = out
	var checks []*inputs.Node
	for _, c := range named(l.field(n, "body")) {
		switch l.kind(c) {
		case "assignment":
			name, typ := l.field(c, "left"), l.field(c, "type")
			if name == nil || typ == nil || l.kind(name) != "identifier" {
				continue
			}
			a := inputs.Attr{Name: l.text(name), Path: l.out.Path, Text: l.shown(c), Open: true}
			a.Type, a.Marks = l.typePY(typ)
			if v := l.field(c, "right"); v != nil {
				a.Default = l.node(v)
				if l.kind(v) == "call" {
					a.Marks = append(a.Marks, a.Default)
				}
			}
			for _, m := range a.Marks {
				m.Text = a.Text
			}
			out.Fields = append(out.Fields, a)
		case "function_definition":
			out.Built = out.Built || l.nameOf(c) == "__init__"
		case "decorated_definition":
			for _, d := range named(c) {
				if l.kind(d) == "decorator" {
					if m := l.markPY(d); m != nil && pyCheckers.MatchString(m.Name) {
						m.Text = l.shown(d)
						checks = append(checks, m)
					}
				}
			}
		}
	}
	for i := range out.Fields {
		for _, m := range checks {
			if slices.ContainsFunc(m.X, func(x *inputs.Node) bool {
				return x != nil && x.Op == inputs.Const && (x.Text == out.Fields[i].Name || x.Text == "*")
			}) {
				out.Fields[i].Marks = append(out.Fields[i].Marks, m)
			}
		}
	}
}

// markPY is a decorator as a call.
func (l *lowerer) markPY(n *ts.Node) *inputs.Node {
	what := firstOf(named(n))
	if what == nil {
		return nil
	}
	if l.kind(what) == "call" {
		return l.node(what)
	}
	if name := l.calledName(what); name != nil {
		out := l.named(n, inputs.Call, l.text(name))
		out.Text = l.shown(n)
		return out
	}
	return nil
}

// typePY is a type without what is around it, and what is said with it.
func (l *lowerer) typePY(n *ts.Node) (string, []*inputs.Node) {
	if n == nil {
		return "", nil
	}
	switch l.kind(n) {
	case "type", "parenthesized_expression":
		return l.typePY(firstOf(named(n)))
	case "identifier":
		if f, ok := l.imported()[l.text(n)]; ok && f.Name != "" && f.Name != "*" {
			return f.Name, nil
		}
		return l.text(n), nil
	case "attribute":
		return l.text(l.field(n, "attribute")), nil
	case "string":
		s, _ := l.pyString(n)
		s = strings.TrimSpace(strings.TrimSuffix(strings.ReplaceAll(s, " ", ""), "|None"))
		return s[strings.LastIndexByte(s, '.')+1:], nil
	case "binary_operator", "union_type":
		for _, c := range named(n) {
			if s, marks := l.typePY(c); s != "" && s != "None" {
				return s, marks
			}
		}
		return "", nil
	case "call": // constr(max_length=10)
		m := l.node(n)
		if name := l.calledName(l.field(n, "function")); name != nil && pyConst.MatchString(l.text(name)) {
			return map[string]string{"constr": "str", "conint": "int", "confloat": "float", "condecimal": "Decimal"}[l.text(name)], []*inputs.Node{m}
		}
		return m.Name, nil
	case "generic_type", "subscript":
		list := named(n)
		if len(list) < 2 {
			return "", nil
		}
		name, _ := l.typePY(list[0])
		args := list[1:]
		if l.kind(args[0]) == "type_parameter" {
			args = named(args[0])
		}
		switch {
		case len(args) == 0:
		case pyList.MatchString(name):
			s, marks := l.typePY(args[0])
			return "[]" + strings.TrimPrefix(s, "[]"), marks
		case pyMap.MatchString(name):
			return "map", nil
		case pyThrough.MatchString(name):
			var s string
			var marks []*inputs.Node
			for _, a := range args {
				t, m := l.typePY(a)
				if (s == "" || s == "None") && t != "" {
					s = t
				}
				marks = append(marks, m...)
				for l.kind(a) == "type" && len(named(a)) > 0 {
					a = named(a)[0]
				}
				if name == "Annotated" && l.kind(a) == "call" {
					marks = append(marks, l.node(a))
				}
			}
			return s, marks
		}
		return name, nil
	}
	return "", nil
}

func (l *lowerer) functionPY(n *ts.Node) *inputs.Func {
	list := named(l.field(n, "parameters"))
	if l.class != "" && l.kind(n) == "function_definition" && len(list) > 0 {
		if s := l.text(list[0]); s == "self" || s == "cls" {
			list = list[1:]
		}
	}
	var params []inputs.Param
	for _, p := range list {
		out := inputs.Param{}
		name := l.field(p, "name")
		switch l.kind(p) {
		case "identifier":
			name = p
		case "typed_parameter", "list_splat_pattern", "dictionary_splat_pattern":
			what := p
			if l.kind(p) == "typed_parameter" {
				what = firstOf(named(p))
			}
			name = what
			if k := l.kind(what); k == "list_splat_pattern" || k == "dictionary_splat_pattern" {
				out.Rest, out.Keys = k == "list_splat_pattern", k == "dictionary_splat_pattern"
				name = firstOf(named(what))
			}
		case "default_parameter", "typed_default_parameter":
			out.Default = l.node(l.field(p, "value"))
		default:
			continue
		}
		if name == nil {
			continue
		}
		out.Target = l.targetPY(name)
		if !out.Rest && !out.Keys {
			out.Type, out.Marks = l.typePY(l.field(p, "type"))
		}
		if v := l.field(p, "value"); v != nil && l.kind(v) == "call" {
			out.Marks = append(out.Marks, out.Default)
			out.Default = firstArgument(out.Default)
		}
		params = append(params, out)
	}
	fn := l.function(n, l.nameOf(n), params)
	if p := n.Parent(); p != nil && l.kind(p) == "decorated_definition" {
		for _, d := range named(p) {
			if l.kind(d) == "decorator" {
				if m := l.markPY(d); m != nil {
					fn.Marks = append(fn.Marks, m)
				}
			}
		}
	}
	return fn
}

// firstArgument is the default within Query("id"), if there is any.
func firstArgument(n *inputs.Node) *inputs.Node {
	if n != nil && len(n.X) > 1 && n.X[1] != nil && n.X[1].Op == inputs.Const {
		return n.X[1]
	}
	return nil
}

func (l *lowerer) targetPY(n *ts.Node) *inputs.Node {
	if n == nil {
		return nil
	}
	switch l.kind(n) {
	case "pattern_list", "tuple_pattern", "list_pattern", "as_pattern_target":
		list := named(n)
		if l.kind(n) == "as_pattern_target" {
			if len(list) == 0 {
				return l.named(n, inputs.Var, l.text(n))
			}
			return l.targetPY(list[0])
		}
		out := l.at(n, inputs.Pattern)
		for i, c := range list {
			name := element(i)
			if l.kind(c) == "list_splat_pattern" {
				name, c = "...", firstOf(named(c))
			}
			if c != nil {
				out.X = append(out.X, l.named(c, inputs.Entry, name, l.targetPY(c)))
			}
		}
		return out
	}
	return l.node(n)
}

func lowerPY(l *lowerer, n *ts.Node) *inputs.Node {
	list := named(n)
	first := func() *inputs.Node {
		if len(list) == 0 {
			return l.at(n, inputs.Nothing)
		}
		return l.node(list[0])
	}
	switch kind := l.kind(n); kind {
	case "identifier":
		switch name := l.text(n); name {
		case "self", "cls":
			out := l.named(n, inputs.Var, "this")
			if name == "cls" {
				out.Kind = "class"
			}
			return out
		default:
			return l.named(n, inputs.Var, name)
		}
	case "string":
		return l.stringPY(n, list)
	case "concatenated_string":
		return l.at(n, inputs.Concat, l.nodes(list)...)
	case "integer", "float", "true", "false":
		return l.constant(n, l.text(n))
	case "attribute":
		return l.named(n, inputs.Field, l.text(l.field(n, "attribute")), l.node(l.field(n, "object")))
	case "subscript":
		if len(list) < 2 || l.kind(list[1]) == "slice" {
			return first()
		}
		out := l.at(n, inputs.Elem, first(), l.node(list[1]))
		out.Text = l.shown(n)
		return out
	case "parenthesized_expression", "expression_statement", "await", "yield", "keyword_argument":
		if kind == "keyword_argument" {
			return l.named(n, inputs.Entry, l.text(l.field(n, "name")), l.node(l.field(n, "value")))
		}
		return first()
	case "list_splat":
		return l.at(n, inputs.Spread, first())
	case "dictionary_splat":
		return l.named(n, inputs.Spread, "**", first())
	case "call":
		return l.callPY(n)
	case "list", "tuple", "set", "expression_list":
		return l.at(n, inputs.List, l.nodes(list)...)
	case "dictionary":
		out := l.at(n, inputs.Object)
		for _, c := range list {
			switch l.kind(c) {
			case "pair":
				e := l.at(c, inputs.Entry, l.node(l.field(c, "value")))
				e.Text = l.shown(c)
				if k := l.node(l.field(c, "key")); k != nil && k.Op == inputs.Const {
					e.Name = k.Text
				}
				out.X = append(out.X, e)
			case "dictionary_splat":
				out.X = append(out.X, l.at(c, inputs.Spread, l.node(firstOf(named(c)))))
			}
		}
		return out
	case "list_comprehension", "set_comprehension", "dictionary_comprehension", "generator_expression":
		return l.eachPY(n, list)
	case "lambda":
		return l.functionNode(n)
	case "function_definition":
		return l.at(n, inputs.Assign, l.named(n, inputs.Var, l.nameOf(n)), l.functionNode(n))
	case "decorated_definition":
		return l.node(l.field(n, "definition"))
	case "class_definition", "import_statement", "import_from_statement", "global_statement", "nonlocal_statement", "pass_statement", "break_statement", "delete_statement", "none", "ellipsis", "type_alias_statement":
		return l.at(n, inputs.Nothing)
	case "assignment":
		right := l.field(n, "right")
		if right == nil {
			return l.at(n, inputs.Nothing)
		}
		return l.at(n, inputs.Assign, l.targetPY(l.field(n, "left")), l.node(right))
	case "named_expression":
		return l.at(n, inputs.Assign, l.node(l.field(n, "name")), l.node(l.field(n, "value")))
	case "augmented_assignment":
		left, right := l.field(n, "left"), l.node(l.field(n, "right"))
		op := inputs.Math
		switch l.operator(n) {
		case "+=":
			op = inputs.Concat
		case "|=", "&=":
			op = inputs.Either
		}
		return l.at(n, inputs.Assign, l.node(left), l.at(n, op, l.node(left), right))
	case "binary_operator":
		return l.binaryPY(n)
	case "boolean_operator":
		left, right := l.field(n, "left"), l.field(n, "right")
		if l.operator(n) == "or" {
			return l.at(n, inputs.Either, l.node(left), l.node(right))
		}
		return l.at(n, inputs.Either, l.conditionPY(left), l.node(right))
	case "comparison_operator":
		weak := false
		for i, c := range list {
			weak = weak || l.nothing(c, "==") || l.kind(c) == "none" || i > 0 && l.text(c) == "1" && len(list) == 2 && strings.Contains(l.text(n), "<")
		}
		if strings.Contains(l.shown(n), " in ") {
			weak = false
		}
		return l.compare(n, weak, l.nodes(list)...)
	case "not_operator":
		return l.at(n, inputs.Nothing, l.conditionPY(l.field(n, "argument")))
	case "unary_operator":
		arg := l.node(l.field(n, "argument"))
		if l.operator(n) == "~" { // ~Q(…)
			return arg
		}
		return l.convert(n, inputs.KindNumber, arg)
	case "conditional_expression":
		if len(list) < 3 {
			break
		}
		return l.at(n, inputs.Either, l.at(n, inputs.Nothing, l.conditionPY(list[1])), l.node(list[0]), l.node(list[2]))
	case "if_statement":
		return l.ifPY(n)
	case "for_statement":
		loop := l.at(n, inputs.Loop, l.node(l.field(n, "right")), l.targetPY(l.field(n, "left")), l.node(l.field(n, "body")))
		return l.andPY(n, loop)
	case "while_statement":
		return l.andPY(n, l.at(n, inputs.Loop, l.conditionPY(l.field(n, "condition")), nil, l.node(l.field(n, "body"))))
	case "with_statement":
		out := l.at(n, inputs.Block)
		for _, c := range list {
			if l.kind(c) == "with_clause" {
				out.X = append(out.X, l.nodes(named(c))...)
			}
		}
		out.X = append(out.X, l.node(l.field(n, "body")))
		return out
	case "with_item":
		return l.node(l.field(n, "value"))
	case "as_pattern":
		if alias := l.field(n, "alias"); alias != nil && len(list) > 1 {
			return l.at(n, inputs.Assign, l.targetPY(alias), l.node(list[0]))
		}
		return first()
	case "try_statement":
		out := l.at(n, inputs.Block, l.at(n, inputs.If, nil, l.node(l.field(n, "body")), nil))
		for _, c := range list {
			body := named(c)
			switch l.kind(c) {
			case "except_clause", "except_group_clause":
				out.X = append(out.X, l.at(c, inputs.If, nil, l.node(body[len(body)-1]), nil))
			case "finally_clause", "else_clause":
				if len(body) > 0 {
					out.X = append(out.X, l.node(body[len(body)-1]))
				}
			}
		}
		return out
	case "match_statement":
		value := l.at(n, inputs.Compare, l.node(l.field(n, "subject")))
		value.Text = "match " + l.shown(l.field(n, "subject"))
		var cases []*inputs.Node
		for _, c := range named(l.field(n, "body")) {
			if b := l.field(c, "consequence"); b != nil {
				cases = append(cases, l.node(b))
			}
		}
		return l.at(n, inputs.Block, value, l.oneOf(n, cases))
	case "assert_statement":
		if len(list) > 0 {
			return l.at(n, inputs.Nothing, l.conditionPY(list[0]))
		}
	case "return_statement":
		return l.at(n, inputs.Return, first())
	case "raise_statement", "continue_statement":
		return l.at(n, inputs.Stop, l.nodes(list)...)
	case "block", "module", "else_clause":
		return l.block(n, list)
	}
	return l.parts(n)
}

func (l *lowerer) stringPY(n *ts.Node, list []*ts.Node) *inputs.Node {
	out := l.at(n, inputs.Concat)
	var text strings.Builder
	for _, c := range list {
		switch l.kind(c) {
		case "string_start", "string_end":
		case "interpolation":
			x := l.node(firstOf(named(c)))
			if f := l.field(c, "format_specifier"); f != nil && strings.HasSuffix(l.text(f), "d") {
				x = l.convert(c, inputs.KindNumber, x)
			}
			out.X = append(out.X, x)
		default:
			out.X = append(out.X, l.constant(c, l.text(c)))
			text.WriteString(l.text(c))
		}
	}
	if !slices.ContainsFunc(out.X, func(x *inputs.Node) bool { return x.Op != inputs.Const }) {
		return l.constant(n, text.String())
	}
	return out
}

func (l *lowerer) binaryPY(n *ts.Node) *inputs.Node {
	left, right := l.field(n, "left"), l.field(n, "right")
	a, b := l.node(left), l.node(right)
	switch l.operator(n) {
	case "+":
		return l.at(n, inputs.Concat, a, b)
	case "|", "&": // of dictionaries, sets and conditions
		return l.at(n, inputs.Either, a, b)
	case "%":
		if b.Op == inputs.Const && a.Op != inputs.Const && a.Op != inputs.Concat {
			break // a number
		}
		out := l.named(n, inputs.Call, inputs.PythonFormat, a, b)
		out.Text = l.shown(n)
		if op := l.field(n, "operator"); op != nil {
			p := op.StartPoint()
			out.Line, out.Col = int(p.Row)+1, int(p.Column)+1
		}
		return out
	case "*": // ["?"] * n
		for _, x := range []*inputs.Node{a, b} {
			if x.Op == inputs.List || x.Op == inputs.Const && l.kind(left) == "string" {
				return x
			}
		}
	}
	return l.at(n, inputs.Math, a, b)
}

func (l *lowerer) conditionPY(n *ts.Node) *inputs.Node {
	for n != nil && l.kind(n) == "parenthesized_expression" {
		n = firstOf(named(n))
	}
	if n == nil {
		return nil
	}
	switch l.kind(n) {
	case "boolean_operator":
		return l.at(n, inputs.Nothing, l.conditionPY(l.field(n, "left")), l.conditionPY(l.field(n, "right")))
	case "not_operator":
		return l.conditionPY(l.field(n, "argument"))
	case "identifier", "attribute", "subscript":
		return l.compare(n, true, l.node(n))
	}
	return l.node(n)
}

func (l *lowerer) ifPY(n *ts.Node) *inputs.Node {
	var rest []*ts.Node
	for _, c := range named(n) {
		if k := l.kind(c); k == "elif_clause" || k == "else_clause" {
			rest = append(rest, c)
		}
	}
	var other *inputs.Node
	for i := len(rest) - 1; i >= 0; i-- {
		if l.kind(rest[i]) == "else_clause" {
			other = l.node(l.field(rest[i], "body"))
			continue
		}
		other = l.at(rest[i], inputs.If, l.conditionPY(l.field(rest[i], "condition")), l.node(l.field(rest[i], "consequence")), other)
	}
	return l.at(n, inputs.If, l.conditionPY(l.field(n, "condition")), l.node(l.field(n, "consequence")), other)
}

// andPY adds the else of a loop.
func (l *lowerer) andPY(n *ts.Node, loop *inputs.Node) *inputs.Node {
	if alt := l.field(n, "alternative"); alt != nil {
		return l.at(n, inputs.Block, loop, l.node(l.field(alt, "body")))
	}
	return loop
}

// eachPY is [body for target in list if condition].
func (l *lowerer) eachPY(n *ts.Node, list []*ts.Node) *inputs.Node {
	body := l.field(n, "body")
	if body == nil {
		return l.parts(n)
	}
	inner := body
	if l.kind(body) == "pair" {
		inner = l.field(body, "value")
	}
	out := l.node(inner)
	var conds []*inputs.Node
	for i := len(list) - 1; i >= 0; i-- {
		switch c := list[i]; l.kind(c) {
		case "if_clause":
			conds = append(conds, l.conditionPY(firstOf(named(c))))
		case "for_in_clause":
			out = l.at(n, inputs.Each, l.node(l.field(c, "right")), l.targetPY(l.field(c, "left")), l.at(c, inputs.Nothing, conds...), out)
			conds = nil
		}
	}
	return out
}

func (l *lowerer) callPY(n *ts.Node) *inputs.Node {
	out := l.at(n, inputs.Call)
	out.Text = l.shown(n)
	callee := l.field(n, "function")
	args := l.field(n, "arguments")
	var on *inputs.Node
	name := l.calledName(callee)
	switch {
	case callee == nil:
	case l.kind(callee) == "attribute":
		on = l.node(l.field(callee, "object"))
	case l.kind(callee) == "identifier":
		if l.text(callee) == "super" {
			return l.named(n, inputs.Var, "this")
		}
		if f, ok := l.imported()[l.text(callee)]; ok {
			out.Kind = f.Pkg
		}
	default:
		on, name = l.node(callee), nil
	}
	if name != nil {
		p := name.StartPoint()
		out.Name, out.Line, out.Col = l.text(name), int(p.Row)+1, int(p.Column)+1
		if on == nil {
			if f, ok := l.imported()[out.Name]; ok && f.Name != "*" {
				out.Name = f.Name
			}
		}
		if out.Name == "cls" && l.class != "" {
			out.Op, out.Name = inputs.Make, l.class
		}
		if inputs.IsClass(out.Name) {
			out.Op, on = inputs.Make, nil
		}
	}
	if args != nil && l.kind(args) == "generator_expression" {
		out.X = []*inputs.Node{on, l.node(args)}
		return out
	}
	out.X = append([]*inputs.Node{on}, l.nodes(named(args))...)
	return out
}
