package syntax

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/gone"
	"github.com/igorrius/rabbithole/internal/lang"
)

// How TypeScript and JavaScript write protection. A function is anything with a name:
// also one within another, and one given to a call together with a string, such as the
// handler of a route or a test. What is in a function without a name belongs to the one
// around it.

type tsProtection struct {
	*view
	as   string
	test bool
	made bool // nobody has written the file
	seen map[string]int
	out  []*gone.Function
}

func protectionTS(v *view, p, as string) []*gone.Function {
	r := &tsProtection{view: v, as: as, test: lang.IsTest(p), made: v.generated(), seen: map[string]int{}}
	f := r.function(path.Base(as), v.root, false)
	r.children(v.root, f)
	return r.out
}

func (r *tsProtection) function(name string, n *ts.Node, test bool) *gone.Function {
	scope := r.as
	if r.seen[name]++; r.seen[name] > 1 {
		scope += "~" + strconv.Itoa(r.seen[name]) // an overload, or a second handler of a path
	}
	f := &gone.Function{Scope: scope, Group: path.Dir(r.as), Name: name, From: firstRow(n) + 1, To: lastRow(n) + 1,
		Test: r.test, Case: test, Generated: r.made, Names: map[string]bool{}}
	r.out = append(r.out, f)
	return f
}

func (r *tsProtection) add(f *gone.Function, k gone.Kind, text, root string, names []string, at *ts.Node) {
	f.Things = append(f.Things, gone.Thing{Kind: k, Text: text, Root: root, Names: names, Line: firstRow(at) + 1})
}

func (r *tsProtection) children(n *ts.Node, f *gone.Function) {
	for _, c := range named(n) {
		r.walk(c, f)
	}
}

// within is the name of something declared in a function; the file itself is not named.
func (r *tsProtection) within(f *gone.Function, name string) string {
	if f == r.out[0] {
		return name
	}
	return f.Name + "." + name
}

func (r *tsProtection) walk(n *ts.Node, f *gone.Function) {
	kind := r.kind(n)
	if isComment(kind) {
		return
	}
	switch kind {
	case "function_declaration", "generator_function_declaration", "method_definition", "class_declaration", "abstract_class_declaration":
		if name := r.field(n, "name"); name != nil {
			r.children(n, r.function(r.within(f, r.text(name)), n, false))
			return
		}
	case "variable_declarator", "pair", "public_field_definition", "field_definition":
		name, value := r.field(n, "name"), r.field(n, "value")
		if name == nil {
			name = cmpNode(r.field(n, "key"), r.field(n, "property"))
		}
		if kind == "pair" && value != nil && name != nil {
			r.option(f, r.text(name), value)
		}
		// Anything declared for the whole file has a name; within a function only functions.
		if name != nil && value != nil && (r.view.function(value) != nil || kind == "variable_declarator" && f == r.out[0] && r.kind(name) == "identifier") {
			f.Names[r.text(name)] = true
			r.children(n, r.function(r.within(f, strings.Trim(r.text(name), `"'`)), n, false))
			return
		}
	case "identifier", "property_identifier", "shorthand_property_identifier", "type_identifier", "private_property_identifier":
		f.Names[r.text(n)] = true
	case "for_statement", "for_in_statement", "while_statement", "do_statement":
		f.Loops++
	case "if_statement":
		r.add(f, gone.Branch, "", "", nil, n)
		r.check(f, n)
	case "switch_statement":
		r.add(f, gone.Branch, "", "", nil, n)
	case "try_statement":
		r.try(f, n)
	case "jsx_opening_element", "jsx_self_closing_element":
		if name := r.field(n, "name"); name != nil && !r.test {
			switch text := r.text(name); {
			case guardElement.MatchString(text):
				r.add(f, gone.Call, text, "", nil, n)
			case strings.HasSuffix(text, "ErrorBoundary"):
				r.add(f, gone.Rescue, "does not catch the errors of its components", "", nil, n)
			}
		}
	case "call_expression":
		if inner := r.given(n, f); inner != nil {
			r.call(inner, n)
			r.children(n, inner)
			return
		}
		r.call(f, n)
	}
	r.children(n, f)
}

func cmpNode(a, b *ts.Node) *ts.Node {
	if a != nil {
		return a
	}
	return b
}

// given returns the function for the code a call is given together with a string:
// app.post("/orders", …), it("saves", …).
func (r *tsProtection) given(n *ts.Node, f *gone.Function) *gone.Function {
	callee, args := r.field(n, "function"), named(r.field(n, "arguments"))
	if callee == nil || len(args) < 2 {
		return nil
	}
	switch r.kind(args[0]) {
	case "string", "template_string":
	default:
		return nil
	}
	if !slices.ContainsFunc(args[1:], func(a *ts.Node) bool { return r.view.function(a) != nil }) {
		return nil
	}
	text := r.callee(n)
	what, _, _ := strings.Cut(text, ".")
	if suite, test := r.g.suites[what], r.g.tests[what]; r.test && (suite || test) {
		name := strings.Trim(r.text(args[0]), "\"'`")
		if f != r.out[0] {
			name = f.Name + " › " + name
		}
		return r.function(name, n, test)
	}
	return r.function(r.within(f, text+"("+r.text(args[0])+")"), n, false)
}

var (
	// tsProtects are names of functions whose call is a check.
	tsProtects = regexp.MustCompile(`^(?i:check|verify|validate|ensure|authori[sz]e|authenticate|sanitize|escape|auth|require|assert)(d|r)?([A-Z_0-9].*)?$|^(can|has(Permission|Role|Access|Scope)s?|is(Admin|Allowed|Authori[sz]ed|Authenticated)|useRequire[A-Z]\w*|UseGuards)$`)
	// tsBuilders are what makes a description of a check, or something else of that name.
	tsBuilders   = regexp.MustCompile(`^(z|yup|Yup|v|Joi|expect|path|url|URL|JSON|CSS|console|module)\.|^require$`)
	tsMiddleware = regexp.MustCompile(`(?i)^(with|require|ensure|verify|check|is)?_?(auth|csrf|csurf|cors|helmet|rate_?limit|limiter|permission|admin|role)`)
	routing      = of("use", "get", "post", "put", "patch", "delete", "all", "route", "register", "addHook")
	// guardOptions are given to Fastify and the like with the handler.
	guardOptions = of("preHandler", "onRequest", "preValidation")
	guardElement = regexp.MustCompile(`^(Require|Protected|Private)[A-Z]\w*$|^(Auth|Permission|Role|Access|Admin)(Guard|Gate|Boundary|Required|Only)$|^Can$|Guard$`)
	timeOptions  = regexp.MustCompile(`^(timeout|timeoutMs|timeoutMS|requestTimeout)$`)
	locks        = of("lock", "acquire", "runExclusive")
	// helpers of tests that fail when something is not as it should be.
	assertsItself = regexp.MustCompile(`^(expect|assert|verify|check|should)[A-Z_]|^waitFor`)
	// lookup finds something on a page, or fails.
	lookup = regexp.MustCompile(`^(find|get)(All)?By[A-Z]`)
)

// callee is what is called, as it is written, with "a?.b" as "a.b".
func (v *view) callee(call *ts.Node) string {
	fn := v.field(call, "function")
	if fn == nil {
		return ""
	}
	text := v.short(fn)
	if name := v.calledName(fn); name != nil && !strings.HasSuffix(text, v.text(name)) {
		return v.rootOf(fn) + "." + v.text(name) // too long to be shown
	}
	return text
}

// short is the code of a node in one line, cut if it is long.
func (v *view) short(n *ts.Node) string {
	const longest = 80
	s := []rune(strings.ReplaceAll(strings.Join(strings.Fields(v.text(n)), " "), "?.", "."))
	if len(s) > longest {
		return string(s[:longest]) + "…"
	}
	return string(s)
}

func (r *tsProtection) call(f *gone.Function, n *ts.Node) {
	text := r.callee(n)
	name := lastName(text)
	fn, args := r.field(n, "function"), named(r.field(n, "arguments"))
	root := r.rootOf(fn)
	if name == "each" || name == "forEach" {
		f.Loops++
	}
	if r.test {
		switch {
		case text == "expect" || strings.HasPrefix(text, "expect.") && r.kind(fn) == "member_expression" && !strings.Contains(text, "("), root == "assert", lookup.MatchString(name) && r.alone(n):
			f.Asserts++
			r.add(f, gone.Assert, "", "", nil, n)
		case assertsItself.MatchString(name):
			f.Helpers++
		}
		return
	}
	member := r.kind(fn) == "member_expression"
	r.add(f, gone.Plain, text, root, nil, n)
	switch {
	case member && locks[name] || text == "navigator.locks.request":
		r.add(f, gone.Lock, strings.TrimSuffix(text, "."+name), root, nil, n)
	case text == "Promise.allSettled":
		r.add(f, gone.Rescue, "does not catch errors", "", nil, n)
	case text == "AbortSignal.timeout":
		r.add(f, gone.Limit, text, "", nil, n)
	case member && name == "catch":
		if object := r.field(fn, "object"); object != nil {
			if done := r.firstCall(object); done != "" {
				r.add(f, gone.Rescue, "does not catch errors", done, nil, n)
			}
		}
	}
	if tsProtects.MatchString(name) && !tsBuilders.MatchString(text) {
		r.add(f, gone.Call, text, "", nil, n)
	}
	if member && routing[name] {
		for _, a := range args {
			r.guard(f, a)
		}
	}
	if r.g.hooks[name] && len(args) > 0 {
		r.undo(f, r.view.function(args[0]))
	}
}

// alone reports whether a call is a statement of its own, awaited or not.
func (v *view) alone(n *ts.Node) bool {
	if p := n.Parent(); p != nil && (v.kind(p) == "await_expression" || v.kind(p) == "await") {
		n = p
	}
	return v.statement(n)
}

// guard notes a function given to a router that lets only some requests through.
func (r *tsProtection) guard(f *gone.Function, n *ts.Node) {
	text := ""
	switch r.kind(n) {
	case "identifier", "member_expression":
		text = r.short(n)
		if tsProtects.MatchString(lastName(text)) {
			r.add(f, gone.Call, text, "", nil, n)
			return
		}
	case "call_expression":
		text = r.callee(n)
		if tsProtects.MatchString(lastName(text)) {
			return // noted as a call
		}
	case "array":
		for _, c := range named(n) {
			r.guard(f, c)
		}
	}
	if text != "" && tsMiddleware.MatchString(lastName(text)) {
		r.add(f, gone.Call, text, "", nil, n)
	}
}

// option notes "timeout: 5000" and "preHandler: authenticate".
func (r *tsProtection) option(f *gone.Function, key string, value *ts.Node) {
	switch {
	case r.test:
	case guardOptions[key]:
		r.guard(f, value)
	case timeOptions.MatchString(key):
		r.add(f, gone.Limit, key, "", nil, value)
	}
}

func (r *tsProtection) try(f *gone.Function, n *ts.Node) {
	if r.test {
		return
	}
	if c := r.field(n, "handler"); c != nil {
		// One that only throws another error has not kept anything from the caller.
		list := named(r.field(c, "body"))
		if done := r.firstCall(r.field(n, "body")); done != "" && (len(list) == 0 || r.kind(list[len(list)-1]) != "throw_statement") {
			r.add(f, gone.Rescue, "does not catch errors", done, nil, n)
		}
	}
	if c := r.field(n, "finalizer"); c != nil {
		r.cleanups(f, r.field(c, "body"))
	}
}

// undo notes what the function returned by an effect calls.
func (r *tsProtection) undo(f *gone.Function, effect *ts.Node) {
	for _, s := range named(r.body(effect)) {
		if r.kind(s) != "return_statement" {
			continue
		}
		for _, x := range named(s) {
			if fn := r.view.function(x); fn != nil {
				r.cleanups(f, r.body(fn))
			}
		}
	}
}

// cleanups notes the calls in code that runs at the end in any case.
func (r *tsProtection) cleanups(f *gone.Function, n *ts.Node) {
	if n == nil || r.view.function(n) == n {
		return
	}
	if r.kind(n) == "call_expression" {
		fn := r.field(n, "function")
		root := r.rootOf(fn)
		// clearInterval(timer), window.removeEventListener("resize", onResize)
		if r.kind(fn) == "identifier" || root == "window" || root == "document" {
			for _, a := range named(r.field(n, "arguments")) {
				if r.kind(a) == "identifier" || r.kind(a) == "member_expression" {
					root = r.rootOf(a)
				}
			}
		}
		if root != "" {
			r.add(f, gone.Cleanup, r.callee(n), root, nil, n)
		}
		return
	}
	for _, c := range named(n) {
		r.cleanups(f, c)
	}
}

// firstCall is the name of the first function called in some code.
func (r *tsProtection) firstCall(n *ts.Node) string {
	if n == nil {
		return ""
	}
	if r.kind(n) == "call_expression" {
		if name := r.calledName(r.field(n, "function")); name != nil {
			return r.text(name)
		}
	}
	for _, c := range named(n) {
		if name := r.firstCall(c); name != "" {
			return name
		}
	}
	return ""
}

// check notes a condition after which the function ends with an error.
func (r *tsProtection) check(f *gone.Function, n *ts.Node) {
	cond := r.inner(r.field(n, "condition"))
	if cond == nil || !r.fails(r.field(n, "consequence"), cond) {
		return
	}
	if names, root := r.operands(cond); len(names) > 0 {
		r.add(f, gone.Check, r.short(cond), root, names, n)
	}
}

// inner is an expression without the parentheses around it.
func (v *view) inner(n *ts.Node) *ts.Node {
	for n != nil && v.kind(n) == "parenthesized_expression" {
		list := named(n)
		if len(list) == 0 {
			return nil
		}
		n = list[0]
	}
	return n
}

// blockOf returns the statements of a block, or a statement without one.
func (v *view) blockOf(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	if v.kind(n) == "statement_block" {
		return slices.DeleteFunc(named(n), func(c *ts.Node) bool { return isComment(v.kind(c)) })
	}
	return []*ts.Node{n}
}

var (
	errorName = regexp.MustCompile(`^(?i:e|err\w*|\w*err|\w*error)$`)
	tellsFail = regexp.MustCompile(`(?i)err|fail|abort|reject|forbid|denied|unauthori[sz]ed|notfound|badrequest|^exit$`)
	badStatus = regexp.MustCompile(`^[45]\d\d$`)
)

// tells reports whether code says that something is wrong.
func (v *view) tells(n *ts.Node) bool {
	switch kind := v.kind(n); {
	case strings.HasPrefix(kind, "jsx_"):
		return false // what is shown instead
	case strings.HasSuffix(kind, "identifier") && tellsFail.MatchString(v.text(n)), kind == "number" && badStatus.MatchString(v.text(n)):
		return true
	}
	return slices.ContainsFunc(named(n), v.tells)
}

// fails reports whether a block leaves the function and says that something is wrong.
func (r *tsProtection) fails(block, cond *ts.Node) bool {
	list := r.blockOf(block)
	if len(list) == 0 {
		return false
	}
	switch last := list[len(list)-1]; r.kind(last) {
	case "throw_statement":
		return true
	case "return_statement":
		values := named(last)
		if len(values) > 0 && !nothing[r.text(values[0])] {
			return r.text(values[0]) == "false" || r.tells(values[0])
		}
		if len(list) == 1 {
			return r.asksNothing(cond)
		}
		return slices.ContainsFunc(list[:len(list)-1], r.tells)
	case "expression_statement":
		text := r.text(last)
		return strings.HasPrefix(text, "process.exit(") || strings.HasPrefix(text, "reject(")
	}
	return false
}

var nothing = of("null", "undefined", "void 0")

// asksNothing reports whether a condition asks for a missing value: "!x", "x == null".
func (r *tsProtection) asksNothing(cond *ts.Node) bool {
	list := named(cond)
	switch r.kind(cond) {
	case "unary_expression":
		return strings.HasPrefix(r.text(cond), "!") && len(list) == 1 && (r.kind(list[0]) == "identifier" || r.kind(list[0]) == "member_expression")
	case "binary_expression":
		return len(list) == 2 && nothing[r.text(list[1])] && strings.HasPrefix(r.operator(cond), "==")
	}
	return false
}

// operator returns the sign between two operands.
func (v *view) operator(n *ts.Node) string {
	for _, c := range n.Children() {
		if !c.IsNamed() {
			return v.text(c)
		}
	}
	return ""
}

// operands lists what a condition is about, and the first variable in it. Errors of
// calls are left out: such a condition belongs to its call.
func (r *tsProtection) operands(cond *ts.Node) (names []string, root string) {
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch r.kind(n) {
		case "member_expression":
			if p := r.field(n, "property"); p != nil {
				names = append(names, r.text(p))
			}
			if root == "" {
				root = r.rootOf(n)
			}
			if o := r.field(n, "object"); o != nil && r.kind(o) != "identifier" {
				walk(o)
			}
			return
		case "identifier":
			text := r.text(n)
			if text == "undefined" || errorName.MatchString(text) {
				return
			}
			names = append(names, text)
			if root == "" {
				root = text
			}
			return
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(cond)
	return names, root
}

// rootOf is the variable an expression begins with.
func (v *view) rootOf(n *ts.Node) string {
	for n != nil {
		switch v.kind(n) {
		case "identifier", "this":
			return v.text(n)
		case "member_expression", "subscript_expression", "attribute":
			n = v.field(n, "object")
		case "subscript": // of Python
			n = v.field(n, "value")
		case "call_expression", "call":
			n = v.field(n, "function")
		case "parenthesized_expression", "non_null_expression", "await_expression", "as_expression", "await":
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

var madeBy = regexp.MustCompile(`(?i)@generated|do not edit|auto-?generated|automatically generated|generated by`)

// generated reports whether the comments at the top of a file say that a program has made it.
func (v *view) generated() bool {
	for _, c := range named(v.root) {
		if v.kind(c) == "php_tag" {
			continue
		}
		if !isComment(v.kind(c)) {
			return false
		}
		if madeBy.MatchString(v.text(c)) {
			return true
		}
	}
	return false
}
