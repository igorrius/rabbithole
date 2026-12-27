package syntax

import (
	"slices"
	"strconv"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Read returns what a file declares. IDs are made for the path as, which differs
// from path for the old version of a file that was moved.
func (g *Grammar) Read(path, as string, src []byte) (*codeindex.File, error) {
	out := &codeindex.File{Pkg: dirOf(as), Test: lang.IsTest(path)}
	err := g.parse(path, src, func(v *view) {
		r := &reader{view: v, path: path, as: as, out: out, seen: map[string]bool{}}
		r.children(v.root, owner{}, nil)
	})
	slices.SortStableFunc(out.Decls, func(a, b *codeindex.Decl) int {
		if a.Sym.Loc.Line != b.Sym.Loc.Line {
			return a.Sym.Loc.Line - b.Sym.Loc.Line
		}
		return a.Sym.Loc.Col - b.Sym.Loc.Col
	})
	return out, err
}

type reader struct {
	*view
	path, as string
	out      *codeindex.File
	seen     map[string]bool
	facts    *facter // made when needed
}

// stub reports whether a body only says that there is such a function: "..." in Python.
func (r *reader) stub(body *ts.Node) bool {
	// Statements may stand alone or in an expression_statement, by the grammar.
	plain := func(n *ts.Node) *ts.Node {
		if inner := named(n); r.kind(n) == "expression_statement" && len(inner) == 1 {
			return inner[0]
		}
		return n
	}
	list := named(body)
	for len(list) > 1 && r.kind(plain(list[0])) == "string" {
		list = list[1:] // a docstring
	}
	return len(list) == 1 && r.kind(plain(list[0])) == "ellipsis"
}

// async reports whether a function is marked so.
func (v *view) async(fn *ts.Node) bool {
	for _, c := range fn.Children() {
		if !c.IsNamed() && v.text(c) == "async" {
			return true
		}
	}
	return false
}

// effects lists what the calls in a body do outside of the program.
func (r *reader) effects(body *ts.Node) []codeindex.Fact {
	if r.g.effect == nil || body == nil {
		return nil
	}
	if r.facts == nil {
		r.facts = &facter{view: r.view, path: r.path, imports: r.imports()}
	}
	var out []codeindex.Fact
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if _, ok := r.g.calls[r.kind(n)]; ok {
			if text, ok := r.g.effect(r.facts, n); ok {
				out = append(out, codeindex.Fact{Kind: codeindex.FactEffect, Text: text, Line: int(n.StartPoint().Row) + 1})
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(body)
	return out
}

// owner is what declarations are in.
type owner struct {
	name string
	typ  bool // a type, so its functions are methods
	test bool
}

func (o owner) with(name string, typ bool) owner {
	if o.name != "" {
		name = o.name + "." + name
	}
	return owner{name: name, typ: typ, test: o.test}
}

// span is the code of a declaration, with its comment and whatever stands before it.
type span struct {
	start, row int
	lead       []*ts.Node
}

func (r *reader) children(n *ts.Node, o owner, outer *span) {
	list := named(n)
	for i, c := range list {
		s := outer
		if s == nil {
			s = r.lead(n, list, i)
		}
		r.node(c, o, s)
	}
}

// lead returns where the code of a node starts if what belongs to it is included.
func (r *reader) lead(parent *ts.Node, list []*ts.Node, i int) *span {
	first := i
	for j := i - 1; j >= 0; j-- {
		c := list[j]
		comment := isComment(r.kind(c))
		if !comment && !r.g.leading[r.kind(c)] || lastRow(c)+1 < firstRow(list[first]) {
			break
		}
		if comment && firstRow(c) < firstRow(list[first]) {
			// A comment at the end of a line is about that line.
			if j > 0 && lastRow(list[j-1]) == firstRow(c) && !r.g.leading[r.kind(list[j-1])] {
				break
			}
			if j == 0 && parent != r.root && firstRow(parent) == firstRow(c) {
				break
			}
		}
		first = j
	}
	return &span{start: int(list[first].StartByte()), row: firstRow(list[first]), lead: list[first:i]}
}

func (r *reader) node(n *ts.Node, o owner, s *span) {
	kind := r.kind(n)
	if r.g.wrappers[kind] {
		r.children(n, o, s)
		return
	}
	if kind == "call_expression" && r.out.Test && r.testCall(n, o, s) {
		return
	}
	rl, ok := r.g.decls[kind]
	switch {
	case !ok && r.g.through[kind]:
		r.children(n, o, nil)
	case !ok:
	case rl.each != "":
		for _, c := range named(n) {
			if r.kind(c) == rl.each {
				r.declare(rl, c, n, o, s)
			}
		}
	default:
		r.declare(rl, n, n, o, s)
	}
}

// declare notes what n declares; whole is the statement it is in.
func (r *reader) declare(rl rule, n, whole *ts.Node, o owner, s *span) {
	if r.g.test != nil && r.g.test(r.view, s.lead) {
		o.test = true
	}
	id := r.name(rl, n)
	if id == nil {
		return
	}
	name := r.nameText(id)
	if rl.name == "-" || rl.kind == "" {
		r.children(r.body(n), o.with(name, rl.holds), nil)
		return
	}
	kind, body, fn := rl.kind, r.body(n), n
	if rl.value != "" {
		value := r.field(n, rl.value)
		if fn = r.function(value); fn != nil {
			kind, body = analyzer.KindFunc, r.body(fn)
		} else {
			defer r.object(value, o.with(name, true))
		}
	}
	if kind == analyzer.KindFunc {
		if body == nil || (r.kind(body) == "accessor_list" && !r.computed(body)) || r.stub(body) {
			return // it only says that there is such a function
		}
		if o.typ {
			kind = analyzer.KindMethod
		}
	} else if rl.only || (o.typ && kind != analyzer.KindType) {
		return // a field is a part of its type
	}
	if kind == analyzer.KindVar && strings.ToUpper(name) == name && strings.ToLower(name) != name {
		kind = analyzer.KindConst
	}

	d := &codeindex.Decl{Start: s.start, End: int(whole.EndByte())}
	full := o.with(name, false).name
	at := id.StartPoint()
	d.Sym = analyzer.Symbol{
		ID: r.id(full, n), Name: full, Pkg: r.out.Pkg, Kind: kind, Signature: r.head(rl, kind, n, whole, id, body), Test: r.out.Test || o.test,
		Loc: analyzer.Location{Path: r.path, Line: int(at.Row) + 1, Col: int(at.Column) + 1, StartLine: s.row + 1, EndLine: lastRow(whole) + 1},
	}
	if kind == analyzer.KindFunc || kind == analyzer.KindMethod {
		var branches int
		d.Features, branches = r.features(name, fn, body)
		d.Facts = append([]codeindex.Fact{{Kind: codeindex.FactBranches, Text: strconv.Itoa(branches), Line: d.Sym.Loc.Line}}, r.effects(body)...)
		if r.g.entry != nil {
			if e := r.g.entry(r.view, n, s.lead, full); e != "" {
				d.Facts = append(d.Facts, codeindex.Fact{Kind: codeindex.FactEntry, Text: e, Line: d.Sym.Loc.Line})
			}
		}
		if r.g.promises != nil {
			d.Facts = append(d.Facts, r.g.promises(r, name, fn, body)...)
		}
		if r.async(fn) && len(d.FactsOf(codeindex.FactAsync)) == 0 {
			d.Facts = append(d.Facts, codeindex.Fact{Kind: codeindex.FactAsync, Line: d.Sym.Loc.Line})
		}
	}
	r.out.Decls = append(r.out.Decls, d)
	if rl.holds {
		r.children(body, o.with(name, true), nil)
	}
}

// TestFunction reports whether a function of a test file is a test by its name.
func (g *Grammar) TestFunction(name string) bool {
	name = name[strings.LastIndexByte(name, '.')+1:]
	for _, p := range g.testNames {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// testCall reads describe(…) and it(…) of a test file: a test is a handler named
// after its suites and itself.
func (r *reader) testCall(n *ts.Node, o owner, s *span) bool {
	callee := r.field(n, "function")
	if callee == nil {
		return false
	}
	what := r.text(callee)
	what = what[:strings.IndexByte(what+".", '.')] // it.each, test.skip
	suite, test := r.g.suites[what], r.g.tests[what]
	args := named(r.field(n, "arguments"))
	if !suite && !test || len(args) < 2 {
		return false
	}
	name := strings.Trim(r.text(args[0]), "\"'`")
	fn := r.function(args[1])
	if fn == nil || name == "" {
		return false
	}
	if suite {
		if o.name != "" {
			name = o.name + " › " + name
		}
		r.children(r.body(fn), owner{name: name, test: true}, nil)
		return true
	}
	full := name
	if o.name != "" {
		full = o.name + " › " + name
	}
	body := r.body(fn)
	at := args[0].StartPoint()
	d := &codeindex.Decl{Start: s.start, End: int(n.EndByte())}
	d.Sym = analyzer.Symbol{
		ID: r.id(codeindex.HandlerMark+full, n), Name: full, Pkg: r.out.Pkg, Kind: analyzer.KindHandler, Signature: what + "(" + r.text(args[0]) + ")", Test: true,
		Loc: analyzer.Location{Path: r.path, Line: int(at.Row) + 1, Col: int(at.Column) + 1, StartLine: s.row + 1, EndLine: lastRow(n) + 1},
	}
	if body != nil {
		var branches int
		d.Features, branches = r.features(name, fn, body)
		d.Facts = append([]codeindex.Fact{{Kind: codeindex.FactBranches, Text: strconv.Itoa(branches), Line: d.Sym.Loc.Line}}, r.effects(body)...)
	}
	r.out.Decls = append(r.out.Decls, d)
	return true
}

// name finds the node with the name of a declaration.
func (r *reader) name(rl rule, n *ts.Node) *ts.Node {
	field := rl.name
	if field == "" || field == "-" {
		field = "name"
	}
	id := r.field(n, field)
	if id == nil && rl.each != "" { // some grammars do not say which child is the name
		if list := named(n); len(list) > 0 {
			id = list[0]
		}
	}
	if id == nil || id.StartByte() == id.EndByte() {
		return nil
	}
	if inner := r.field(id, "type"); inner != nil { // Box<T>
		id = inner
	}
	switch r.kind(id) {
	case "object_pattern", "array_pattern", "attribute", "subscript", "pattern_list", "tuple_pattern", "member_expression", "computed_property_name":
		return nil // it declares several names, or none
	}
	return id
}

func (r *reader) nameText(id *ts.Node) string { return strings.Trim(r.text(id), `"'#$`) }

// function returns the function a value is, also if it is wrapped by one that only
// decorates it.
func (v *view) function(n *ts.Node) *ts.Node {
	if n == nil {
		return nil
	}
	switch v.kind(n) {
	case "arrow_function", "function_expression", "generator_function", "lambda", "anonymous_function", "closure_expression", "lambda_expression":
		return n
	case "call_expression":
		switch lastName(v.text(v.field(n, "function"))) {
		case "memo", "forwardRef", "observer", "useCallback":
			for _, a := range named(v.field(n, "arguments")) {
				if f := v.function(a); f != nil {
					return f
				}
			}
		}
	}
	return nil
}

// object reads the functions of an object, such as "const api = { load() {} }".
func (r *reader) object(v *ts.Node, o owner) {
	if v == nil {
		return
	}
	switch r.kind(v) {
	case "object":
		r.children(v, o, nil)
	case "as_expression", "satisfies_expression":
		if list := named(v); len(list) > 0 {
			r.object(list[0], o)
		}
	}
}

// computed reports whether the accessors of a property have code.
func (r *reader) computed(accessors *ts.Node) bool {
	return slices.ContainsFunc(named(accessors), func(a *ts.Node) bool { return r.field(a, "body") != nil })
}

// id of a name in this file. If there are several of that name, the first one gets
// it, and others are told by their parameters.
func (r *reader) id(full string, n *ts.Node) analyzer.SymbolID {
	id := r.g.id + ":" + r.as + "#" + full
	if r.seen[id] {
		if p := r.field(n, "parameters"); p != nil {
			id += oneLine(r.text(p))
		}
		for base, i := id, 2; r.seen[id]; i++ {
			id = base + "~" + strconv.Itoa(i)
		}
	}
	r.seen[id] = true
	return analyzer.SymbolID(id)
}

// head is the declaration without its body, modifiers and attributes.
func (r *reader) head(rl rule, kind analyzer.Kind, n, whole, id, body *ts.Node) string {
	from, to := int(id.StartByte()), int(n.EndByte())
	if body != nil {
		to = int(body.StartByte())
	}
	word := ""
	switch {
	case kind == analyzer.KindFunc || kind == analyzer.KindMethod:
		if t := r.field(n, rl.typed); t != nil {
			from = int(t.StartByte())
		}
	case n != whole: // the keyword stands before the list
		word = r.text(whole.Child(0)) + " "
	default:
		word = r.keyword(n, id)
	}
	if to < from {
		return word
	}
	return oneLine(word + r.withoutComments(n, from, to))
}

// withoutComments returns the text between two places of a node. On one line, a
// comment would look like a part of the code after it.
func (r *reader) withoutComments(n *ts.Node, from, to int) string {
	var b strings.Builder
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if int(n.EndByte()) <= from || int(n.StartByte()) >= to {
			return
		}
		if kind := r.kind(n); kind == "comment" || kind == "line_comment" || kind == "block_comment" {
			if at := int(n.StartByte()); at >= from {
				b.Write(r.src[from:at])
				from = min(int(n.EndByte()), to)
			}
			return
		}
		for _, c := range n.Children() {
			walk(c)
		}
	}
	walk(n)
	b.Write(r.src[from:to])
	return b.String()
}

// keyword returns the last word of n before a child, such as "interface ".
func (r *reader) keyword(n, before *ts.Node) string {
	word := ""
	for _, c := range n.Children() {
		if c.StartByte() >= before.StartByte() {
			break
		}
		if !c.IsNamed() {
			word = r.text(c) + " "
		}
	}
	return word
}

func lastName(s string) string { return s[strings.LastIndexAny(s, ".:>")+1:] }

// features describes a function by its syntax and counts its branches. Names of
// variables do not count.
func (r *reader) features(name string, fn, body *ts.Node) ([]uint32, int) {
	var out codeindex.Features
	for _, w := range codeindex.Words(name) {
		out.Add("name", w)
	}
	branches := 0
	var walk func(n *ts.Node, parent string)
	walk = func(n *ts.Node, parent string) {
		kind := r.kind(n)
		if isComment(kind) {
			return
		}
		if r.g.branches[kind] {
			branches++
		}
		if m, ok := r.g.members[kind]; ok {
			if p := r.field(n, m[1]); p != nil {
				out.Add("uses", r.text(p))
				out.Shape("." + r.text(p))
			}
		}
		if f, ok := r.g.calls[kind]; ok {
			out.Shape("call")
			if c := r.field(n, f); c != nil {
				out.Add("calls", lastName(r.text(c)))
			}
		}
		switch {
		case kind == "type_identifier" || kind == "predefined_type" || kind == "primitive_type":
			out.Add("type", r.text(n))
		case isLiteral(kind):
			out.Shape("literal")
			if text := r.text(n); len(text) > 1 && len(text) < 200 { // 0 and 1 say nothing
				out.Add("literal", text)
			}
			return
		case strings.HasPrefix(kind, "binary_") || strings.HasPrefix(kind, "boolean_operator") || strings.HasPrefix(kind, "comparison_") || strings.HasPrefix(kind, "assignment") || strings.HasPrefix(kind, "augmented_"):
			op := r.operator(n)
			out.Shape(op)
			if op == "&&" || op == "||" || op == "and" || op == "or" {
				branches++
			}
			if list := named(n); len(list) == 2 && isLiteral(r.kind(list[1])) {
				out.Add("op", op+r.text(list[1]))
			}
		case strings.HasSuffix(kind, "_statement") && kind != "expression_statement" || strings.HasSuffix(kind, "_expression") && r.g.calls[kind] == "" && r.g.members[kind] == [2]string{}:
			if !strings.HasPrefix(kind, "parenthesized") {
				out.Shape(strings.TrimSuffix(strings.TrimSuffix(kind, "_statement"), "_expression"))
			}
		}
		for _, c := range named(n) {
			walk(c, kind)
		}
	}
	if p := r.field(fn, "parameters"); p != nil {
		for _, c := range named(p) {
			if t := r.field(c, "type"); t != nil {
				out.Add("type", strings.TrimLeft(r.text(t), ": "))
			}
		}
	}
	walk(body, "")
	return out.Sorted(), branches
}

func isLiteral(kind string) bool {
	switch kind {
	case "string", "number", "integer", "float", "encapsed_string", "regex", "character_literal":
		return true
	}
	return strings.HasSuffix(kind, "_literal") && kind != "null_literal" && kind != "boolean_literal"
}
