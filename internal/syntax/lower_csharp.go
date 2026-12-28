package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/inputs"
)

var (
	csList    = regexp.MustCompile(`^(I?List|I?Collection|IEnumerable|IReadOnlyList|IReadOnlyCollection|HashSet|I?Set|IAsyncEnumerable|ImmutableArray|ImmutableList|Queue|Stack|IGrouping|Span|ReadOnlySpan)$`)
	csMap     = regexp.MustCompile(`^(I?Dictionary|IReadOnlyDictionary|SortedDictionary|ConcurrentDictionary|ImmutableDictionary|NameValueCollection|Hashtable)$`)
	csThrough = regexp.MustCompile(`^(Task|ValueTask|ActionResult|Nullable|Lazy|Expression)$`)
	csFace    = regexp.MustCompile(`^I[A-Z]`)
)

func (l *lowerer) scanCS(n *ts.Node) {
	switch kind := l.kind(n); kind {
	case "class_declaration", "record_declaration", "struct_declaration", "interface_declaration", "enum_declaration":
		was := l.class
		l.class = l.nameOf(n)
		l.classCS(n)
		l.scan(l.field(n, "body"))
		l.class = was
		return
	case "method_declaration", "constructor_declaration", "local_function_statement", "lambda_expression", "anonymous_method_expression":
		l.out.Funcs = append(l.out.Funcs, l.functionCS(n))
		return
	case "property_declaration":
		if fn := l.computedCS(n); fn != nil {
			l.out.Funcs = append(l.out.Funcs, fn)
		}
		return
	}
	l.scan(n)
}

// computedCS is a property that is worked out each time, as a function; nil for others.
func (l *lowerer) computedCS(n *ts.Node) *inputs.Func {
	body := l.field(n, "value")
	if l.kind(body) != "arrow_expression_clause" {
		body = nil
		for _, a := range named(l.field(n, "accessors")) {
			if b := l.body(a); b != nil && strings.HasPrefix(l.accessor(a), "get") {
				body = b
			}
		}
	}
	if body == nil {
		return nil
	}
	return &inputs.Func{Path: l.out.Path, Class: l.class, Name: l.nameOf(n), Body: l.node(body), Returns: l.typeCS(l.field(n, "type")), Start: int(n.StartByte()), End: int(n.EndByte())}
}

// accessor is "get", "set" or "init", with what follows.
func (l *lowerer) accessor(n *ts.Node) string {
	if name := l.field(n, "name"); name != nil {
		return l.text(name)
	}
	return l.text(n)
}

// classCS reads the fields and properties of a class.
func (l *lowerer) classCS(n *ts.Node) {
	kind := l.kind(n)
	out := l.out.Types[l.class]
	if out == nil {
		out = &inputs.Type{Path: l.out.Path, Name: l.class}
		l.out.Types[l.class] = out
	}
	out.Enum = kind == "enum_declaration"
	out.Marks = append(out.Marks, l.marksBraces(n)...)
	for _, c := range named(n) {
		switch l.kind(c) {
		case "base_list":
			for _, t := range named(c) {
				if k := l.kind(t); k == "argument_list" || k == "predefined_type" {
					continue
				}
				base := strings.Join(strings.Fields(l.text(t)), "")
				if l.kind(t) == "primary_constructor_base_type" {
					base, _, _ = strings.Cut(base, "(")
				}
				out.Bases = append(out.Bases, base)
				name, _, _ := strings.Cut(base, "<")
				if name = lastName(name); l.out.Parents[l.class] == "" && !csFace.MatchString(name) {
					l.out.Parents[l.class] = name
				}
			}
		case "parameter_list":
			for _, p := range l.paramsCS(c) {
				out.Fields = append(out.Fields, inputs.Attr{Name: p.Target.Name, Type: p.Type, Marks: p.Marks, Path: l.out.Path, Text: l.shown(c), Open: kind == "record_declaration"})
			}
		}
	}
	for _, c := range named(l.field(n, "body")) {
		open := l.modified(c, "public")
		switch l.kind(c) {
		case "constructor_declaration":
			out.Built = true
		case "property_declaration":
			sets := false
			for _, a := range named(l.field(c, "accessors")) {
				if name := l.accessor(a); strings.HasPrefix(name, "set") || strings.HasPrefix(name, "init") {
					sets = !l.modified(a, "private") && !l.modified(a, "protected") && !l.modified(a, "internal")
				}
			}
			marks := l.marksBraces(c)
			hidden := slices.ContainsFunc(marks, func(m *inputs.Node) bool { return m.Name == "JsonIgnore" || m.Name == "BindNever" })
			out.Fields = append(out.Fields, inputs.Attr{Name: l.nameOf(c), Type: l.typeCS(l.field(c, "type")), Marks: marks, Path: l.out.Path, Text: l.shown(c), Open: open && sets && !hidden})
			if v := l.field(c, "value"); v != nil && l.modified(c, "static") {
				l.out.Globals[l.class+"::"+l.nameOf(c)] = l.node(v)
			}
		case "field_declaration":
			for _, v := range named(c) {
				if l.kind(v) != "variable_declaration" {
					continue
				}
				typ := l.typeCS(l.field(v, "type"))
				for _, d := range named(v) {
					if l.kind(d) != "variable_declarator" {
						continue
					}
					name, value := l.variable(d)
					if name == nil {
						continue
					}
					if l.modified(c, "const") || l.modified(c, "static") {
						if value != nil {
							l.out.Globals[l.class+"::"+l.text(name)] = made(l.node(value), typ)
						}
						continue
					}
					out.Fields = append(out.Fields, inputs.Attr{Name: l.text(name), Type: typ, Marks: l.marksBraces(c), Path: l.out.Path, Text: l.shown(c), Open: open && !l.modified(c, "readonly")})
				}
			}
		}
	}
}

// typeCS is a type without what is around it; that of a table or a repository keeps what
// it is for: "DbSet<Order>".
func (l *lowerer) typeCS(n *ts.Node) string {
	if n == nil {
		return ""
	}
	switch l.kind(n) {
	case "implicit_type":
		return ""
	case "nullable_type", "ref_type", "scoped_type":
		if t := l.field(n, "type"); t != nil {
			return l.typeCS(t)
		}
		return l.typeCS(firstOf(named(n)))
	case "array_type":
		if t := l.typeCS(l.field(n, "type")); t != "byte" {
			return "[]" + strings.TrimPrefix(t, "[]")
		}
		return "bytes"
	case "qualified_name", "alias_qualified_name":
		if name := l.field(n, "name"); name != nil {
			return l.typeCS(name)
		}
	case "generic_name":
		list := named(n)
		if len(list) < 2 {
			return l.typeCS(firstOf(list))
		}
		name, arg := l.text(list[0]), l.typeCS(firstOf(named(list[1])))
		switch {
		case csList.MatchString(name):
			return "[]" + strings.TrimPrefix(arg, "[]")
		case csMap.MatchString(name):
			return "map"
		case csThrough.MatchString(name):
			return arg
		}
		return name + "<" + arg + ">"
	case "tuple_type", "pointer_type", "function_pointer_type":
		return ""
	}
	name := lastName(l.text(n))
	if csMap.MatchString(name) {
		return "map"
	}
	return name
}

func (l *lowerer) paramsCS(n *ts.Node) []inputs.Param {
	if n == nil {
		return nil
	}
	if k := l.kind(n); k == "implicit_parameter" || k == "identifier" {
		return []inputs.Param{{Target: l.local(n, "")}}
	}
	var out []inputs.Param
	for _, p := range named(n) {
		switch l.kind(p) {
		case "implicit_parameter":
			out = append(out, inputs.Param{Target: l.local(p, "")})
		case "parameter":
			name := l.field(p, "name")
			if name == nil {
				continue
			}
			t := l.typeCS(l.field(p, "type"))
			x := inputs.Param{Target: l.local(name, t), Type: t, Marks: l.marksBraces(p)}
			if list := named(p); len(list) > 0 && list[len(list)-1].StartByte() > name.StartByte() {
				x.Default = l.node(list[len(list)-1])
			}
			out = append(out, x)
		}
	}
	if name := l.field(n, "name"); name != nil && l.kind(n) == "parameter_list" { // params
		out = append(out, inputs.Param{Target: l.local(name, ""), Rest: true})
	}
	return out
}

func (l *lowerer) functionCS(n *ts.Node) *inputs.Func {
	params := l.field(n, "parameters")
	if params == nil {
		for _, c := range named(n) {
			if k := l.kind(c); k == "parameter_list" || k == "implicit_parameter" {
				params = c
			}
		}
	}
	name := ""
	if k := l.kind(n); k != "lambda_expression" && k != "anonymous_method_expression" {
		name = l.nameOf(n)
	}
	fn := l.function(n, name, l.paramsCS(params))
	fn.Marks = l.marksBraces(n)
	fn.Returns = l.typeCS(l.field(n, "returns"))
	if fn.Body == nil {
		for _, c := range named(n) {
			if k := l.kind(c); k == "block" || k == "arrow_expression_clause" {
				fn.Body = l.node(c)
			}
		}
	}
	if list := named(params); len(list) > 0 && l.kind(n) == "method_declaration" {
		fn.Extends = l.modified(list[0], "this") || strings.HasPrefix(l.text(list[0]), "this ")
	}
	return fn
}

// made gives "new(…)" the type of what it is put into.
func made(n *inputs.Node, typ string) *inputs.Node {
	for x := n; x != nil; x = x.X[0] {
		if x.Op == inputs.Make && x.Name == "" {
			x.Name = typ
		}
		if x.Op != inputs.With || len(x.X) == 0 {
			break
		}
	}
	return n
}

func lowerCS(l *lowerer, n *ts.Node) *inputs.Node {
	list := named(n)
	first := func() *inputs.Node {
		if len(list) == 0 {
			return l.at(n, inputs.Nothing)
		}
		return l.node(list[0])
	}
	switch kind := l.kind(n); kind {
	case "identifier":
		return l.named(n, inputs.Var, l.text(n))
	case "this", "base", "this_expression", "base_expression":
		return l.named(n, inputs.Var, "this")
	case "predefined_type":
		return l.named(n, inputs.Class, l.text(n))
	case "generic_name":
		out := l.named(n, inputs.Class, l.text(firstOf(list)))
		out.Kind = l.genericCS(n)
		return out
	case "typeof_expression":
		return l.named(n, inputs.Class, l.typeCS(l.field(n, "type")))
	case "string_literal", "raw_string_literal":
		s, _ := l.written(n)
		return l.constant(n, s)
	case "verbatim_string_literal":
		return l.constant(n, strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(l.text(n), `@"`), `"`), `""`, `"`))
	case "interpolated_string_expression":
		return l.interpolatedCS(n, list)
	case "character_literal":
		return l.constant(n, unquote(l.text(n)))
	case "integer_literal", "real_literal", "boolean_literal":
		return l.constant(n, l.text(n))
	case "member_access_expression":
		name := l.field(n, "name")
		return l.named(n, inputs.Field, l.plainCS(name), l.node(l.field(n, "expression")))
	case "qualified_name":
		return l.named(n, inputs.Field, l.plainCS(l.field(n, "name")), l.node(l.field(n, "qualifier")))
	case "conditional_access_expression":
		if len(list) == 2 {
			return l.boundCS(n, l.node(list[0]), list[1])
		}
	case "element_access_expression":
		out := l.at(n, inputs.Elem, l.node(l.field(n, "expression")), l.argCS(firstOf(named(l.field(n, "subscript")))))
		out.Text = l.shown(n)
		return out
	case "argument":
		return l.argCS(n)
	case "parenthesized_expression", "await_expression", "expression_statement", "arrow_expression_clause", "ref_expression", "local_declaration_statement", "expression_element", "collection_element", "as_expression", "global_statement":
		if kind == "as_expression" {
			return l.node(l.field(n, "left"))
		}
		return first()
	case "spread_element":
		return l.at(n, inputs.Spread, first())
	case "invocation_expression":
		return l.callCS(n)
	case "object_creation_expression", "implicit_object_creation_expression":
		out := l.callCS(n)
		for _, c := range list {
			if l.kind(c) == "initializer_expression" {
				return l.at(n, inputs.With, out, l.entriesCS(c))
			}
		}
		return out
	case "anonymous_object_creation_expression", "with_initializer":
		return l.pairsCS(n, list)
	case "with_expression":
		if len(list) == 2 {
			return l.at(n, inputs.With, l.node(list[0]), l.node(list[1]))
		}
	case "array_creation_expression", "implicit_array_creation_expression":
		for _, c := range list {
			if l.kind(c) == "initializer_expression" {
				return l.entriesCS(c)
			}
		}
		return l.at(n, inputs.List)
	case "initializer_expression":
		return l.entriesCS(n)
	case "collection_expression", "tuple_expression":
		return l.at(n, inputs.List, l.nodes(list)...)
	case "lambda_expression", "anonymous_method_expression":
		return l.functionNode(n)
	case "local_function_statement":
		v := l.local(l.field(n, "name"), "")
		return l.at(n, inputs.Assign, v, l.functionNode(n))
	case "null_literal", "break_statement", "throw_expression", "default_expression", "goto_statement", "empty_statement":
		return l.at(n, inputs.Nothing)
	case "postfix_unary_expression":
		if strings.HasSuffix(l.text(n), "!") {
			return first()
		}
		return l.at(n, inputs.Nothing)
	case "variable_declaration":
		return l.localsBraces(n, list, l.typeCS(l.field(n, "type")))
	case "assignment_expression":
		return l.assignBraces(n)
	case "binary_expression":
		return l.binaryBraces(n)
	case "is_pattern_expression":
		return l.patternCS(n)
	case "is_expression":
		return l.compare(n, true, l.node(l.field(n, "left")))
	case "prefix_unary_expression":
		switch text := l.text(n); {
		case strings.HasPrefix(text, "!"):
			return l.at(n, inputs.Nothing, l.conditionBraces(firstOf(list)))
		case strings.HasPrefix(text, "^") || strings.HasPrefix(text, "&") || strings.HasPrefix(text, "*"):
			return first()
		}
		return l.convert(n, inputs.KindNumber, first())
	case "cast_expression":
		return l.castBraces(n, l.typeCS(l.field(n, "type")), l.node(l.field(n, "value")))
	case "conditional_expression":
		return l.at(n, inputs.Either, l.at(n, inputs.Nothing, l.conditionBraces(l.field(n, "condition"))), l.node(l.field(n, "consequence")), l.node(l.field(n, "alternative")))
	case "if_statement":
		return l.at(n, inputs.If, l.conditionBraces(l.field(n, "condition")), l.node(l.field(n, "consequence")), l.node(l.field(n, "alternative")))
	case "foreach_statement":
		left := l.field(n, "left")
		target := l.targetBraces(left)
		if l.kind(left) == "identifier" {
			target = l.local(left, l.typeCS(l.field(n, "type")))
		}
		return l.at(n, inputs.Loop, l.node(l.field(n, "right")), target, l.node(l.field(n, "body")))
	case "for_statement", "while_statement", "do_statement":
		return l.at(n, inputs.Nothing, l.node(l.field(n, "initializer")), l.at(n, inputs.Loop, l.conditionBraces(l.field(n, "condition")), nil, l.node(l.field(n, "body"))))
	case "switch_statement":
		return l.switchBraces(n, l.field(n, "value"), named(l.field(n, "body")))
	case "switch_expression":
		if len(list) > 0 {
			return l.switchBraces(n, list[0], list[1:])
		}
	case "try_statement":
		return l.tryBraces(n, l.at(n, inputs.Block))
	case "using_statement", "lock_statement", "checked_statement", "fixed_statement", "unsafe_statement":
		return l.block(n, list)
	case "return_statement":
		return l.at(n, inputs.Return, first())
	case "throw_statement", "continue_statement":
		return l.at(n, inputs.Stop, l.nodes(list)...)
	case "query_expression":
		return l.queryCS(n, list)
	case "block":
		// A function can be called before it is written.
		list = slices.Clone(list)
		slices.SortStableFunc(list, func(a, b *ts.Node) int { return l.later(a) - l.later(b) })
		return l.block(n, list)
	}
	return l.parts(n)
}

// plainCS is a name without the types it is given.
func (l *lowerer) plainCS(n *ts.Node) string {
	if l.kind(n) == "generic_name" {
		n = firstOf(named(n))
	}
	if n == nil {
		return ""
	}
	return l.text(n)
}

// genericCS is the first type a name is given: "Order" of Query<Order>.
func (l *lowerer) genericCS(n *ts.Node) string {
	if n == nil {
		return ""
	}
	if l.kind(n) == "generic_name" {
		if list := named(n); len(list) > 1 {
			return l.typeCS(firstOf(named(list[1])))
		}
		return ""
	}
	if _, ok := l.g.members[l.kind(n)]; ok {
		return l.genericCS(l.field(n, "name"))
	}
	if list := named(n); l.kind(n) == "conditional_access_expression" && len(list) == 2 {
		return l.genericCS(list[1])
	}
	return ""
}

// boundCS is what follows "?" in order?.Name.
func (l *lowerer) boundCS(at *ts.Node, on *inputs.Node, n *ts.Node) *inputs.Node {
	switch l.kind(n) {
	case "member_binding_expression":
		return l.named(n, inputs.Field, l.plainCS(l.field(n, "name")), on)
	case "element_binding_expression":
		out := l.at(n, inputs.Elem, on, l.argCS(firstOf(named(n))))
		out.Text = l.shown(at)
		return out
	}
	return l.at(n, inputs.Nothing, on, l.node(n))
}

func (l *lowerer) argCS(n *ts.Node) *inputs.Node {
	if n == nil {
		return nil
	}
	if l.kind(n) != "argument" {
		return l.node(n)
	}
	list := named(n)
	if len(list) == 0 {
		return l.at(n, inputs.Nothing)
	}
	x := list[len(list)-1]
	name := l.field(x, "name")
	var out *inputs.Node
	switch {
	case l.kind(x) == "declaration_expression" && name != nil:
		out = l.local(name, "")
	case strings.HasPrefix(l.text(n), "out "):
		out = l.local(x, "")
	default:
		out = l.node(x)
	}
	if name := l.field(n, "name"); name != nil && len(list) > 1 {
		return l.named(n, inputs.Entry, strings.TrimSuffix(l.text(name), ":"), out)
	}
	return out
}

// interpolatedCS is $"… {x}".
func (l *lowerer) interpolatedCS(n *ts.Node, list []*ts.Node) *inputs.Node {
	out := l.at(n, inputs.Concat)
	for _, c := range list {
		switch l.kind(c) {
		case "string_content", "string_literal_content", "raw_string_content", "escape_sequence":
			out.X = append(out.X, l.constant(c, strings.NewReplacer("{{", "{", "}}", "}").Replace(l.text(c))))
		case "interpolation":
			for _, x := range named(c) {
				if !strings.HasPrefix(l.kind(x), "interpolation_") {
					out.X = append(out.X, l.node(x))
					break
				}
			}
		}
	}
	if len(out.X) == 0 {
		return l.constant(n, "")
	}
	return out
}

// namesNext reports whether what follows a node is "=", so that it is the name of a field.
func (l *lowerer) namesNext(n *ts.Node) bool {
	rest := strings.TrimSpace(string(l.src[n.EndByte():min(int(n.EndByte())+20, len(l.src))]))
	return strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==") && !strings.HasPrefix(rest, "=>")
}

// pairsCS are new { Name = x, id } and with { Name = x }.
func (l *lowerer) pairsCS(n *ts.Node, list []*ts.Node) *inputs.Node {
	out := l.at(n, inputs.Object)
	for i := 0; i < len(list); i++ {
		c := list[i]
		if isComment(l.kind(c)) {
			continue
		}
		name := lastName(l.plainCS(c))
		if l.kind(c) == "member_access_expression" {
			name = l.plainCS(l.field(c, "name"))
		}
		if l.kind(c) == "identifier" && l.namesNext(c) && i+1 < len(list) {
			i++
			c = list[i]
		}
		out.X = append(out.X, l.named(c, inputs.Entry, name, l.node(c)))
	}
	return out
}

// entriesCS is what stands in braces after a new object: fields, entries or elements.
func (l *lowerer) entriesCS(n *ts.Node) *inputs.Node {
	out := l.at(n, inputs.List)
	for _, c := range named(n) {
		parts := named(c)
		switch kind := l.kind(c); {
		case isComment(kind):
		case kind == "assignment_expression":
			out.Op = inputs.Object
			left, right := l.field(c, "left"), l.node(l.field(c, "right"))
			name := ""
			if l.kind(left) == "identifier" {
				name = l.text(left)
			} else if key := l.argCS(firstOf(named(left))); key != nil && key.Op == inputs.Const { // ["name"] = x
				name = key.Text
			}
			out.X = append(out.X, l.named(c, inputs.Entry, name, right))
		case kind == "initializer_expression" && len(parts) == 2: // { "name", x }
			out.Op = inputs.Object
			name := ""
			if key := l.node(parts[0]); key.Op == inputs.Const {
				name = key.Text
			}
			out.X = append(out.X, l.named(c, inputs.Entry, name, l.node(parts[1])))
		default:
			out.X = append(out.X, l.node(c))
		}
	}
	return out
}

func (l *lowerer) callCS(n *ts.Node) *inputs.Node {
	out := l.at(n, inputs.Call)
	out.Text = l.shown(n)
	what := l.field(n, "function")
	var on *inputs.Node
	if what == nil {
		out.Op, what = inputs.Make, l.field(n, "type")
	}
	switch l.kind(what) {
	case "member_access_expression":
		if out.Op == inputs.Call {
			on = l.node(l.field(what, "expression"))
		}
	case "conditional_access_expression":
		if list := named(what); len(list) == 2 {
			on = l.node(list[0])
		}
	}
	if what != nil {
		out.Kind = l.genericCS(what)
		if name := l.calledName(what); name != nil {
			p := name.StartPoint()
			out.Name, out.Line, out.Col = l.text(name), int(p.Row)+1, int(p.Column)+1
		} else if out.Op == inputs.Call {
			on = l.node(what)
		}
	}
	args := l.field(n, "arguments")
	for _, c := range named(n) {
		if args == nil && l.kind(c) == "argument_list" {
			args = c
		}
	}
	out.X = []*inputs.Node{on}
	if out.Name == "nameof" && on == nil {
		return l.constant(n, "")
	}
	for _, a := range named(args) {
		if !isComment(l.kind(a)) {
			out.X = append(out.X, l.argCS(a))
		}
	}
	return out
}

// patternCS is "x is null", "x is { Length: > 3 }" or "x is Order o". What follows a
// constant with || or && is read as a part of it.
func (l *lowerer) patternCS(n *ts.Node) *inputs.Node {
	what, p := l.node(l.field(n, "expression")), l.field(n, "pattern")
	out := l.compare(n, false, what)
	if p == nil {
		return out
	}
	var more *ts.Node
	if in := firstOf(named(p)); l.kind(p) == "constant_pattern" && l.kind(in) == "binary_expression" {
		switch l.operator(in) {
		case "&&", "||":
			more = l.field(in, "right")
			p = l.field(in, "left")
			for l.kind(p) == "binary_expression" && (l.operator(p) == "&&" || l.operator(p) == "||") {
				more, p = in, l.field(p, "left")
			}
			out.Text = l.shown(l.field(n, "expression")) + " is " + l.shown(p)
		}
	}
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l.text(p)), "not "))
	kind := l.kind(p)
	out.Weak = text == "null" || text == `""` || text == "{ }" || text == "{}" || kind == "declaration_pattern" || kind == "type_pattern" || kind == "var_pattern" ||
		kind == "recursive_pattern" && !l.contains(p, "subpattern")
	list := []*inputs.Node{out}
	if name := l.field(p, "name"); name != nil {
		list = append(list, l.at(n, inputs.Assign, l.local(name, l.typeCS(l.field(p, "type"))), what))
	}
	if more != nil {
		list = append(list, l.conditionBraces(more))
	}
	return l.at(n, inputs.Nothing, list...)
}

// queryCS is "from o in orders where o.Name == q select o" as calls of Where.
func (l *lowerer) queryCS(n *ts.Node, list []*ts.Node) *inputs.Node {
	out := l.at(n, inputs.Nothing)
	var name *ts.Node
	for _, c := range list {
		parts := named(c)
		switch l.kind(c) {
		case "from_clause":
			if name == nil && len(parts) > 1 {
				name, out = l.field(c, "name"), l.node(parts[len(parts)-1])
			}
		case "where_clause":
			if name == nil || len(parts) == 0 {
				continue
			}
			f := l.at(c, inputs.Function)
			f.Fn = &inputs.Func{Path: l.out.Path, Class: l.class, Params: []inputs.Param{{Target: l.local(name, "")}}, Body: l.node(parts[0]), Start: int(c.StartByte()), End: int(c.EndByte())}
			call := l.named(c, inputs.Call, "Where", out, f)
			call.Text = l.shown(c)
			out = call
		}
	}
	return out
}
