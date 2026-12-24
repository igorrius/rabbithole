package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/hardcoded"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Places in TypeScript and JavaScript that a reviewer easily overlooks, as far as the
// syntax tells for certain.

// marks are what is found in a file, in any language.
type marks struct {
	*view
	test     bool
	comments map[int]bool // rows that have one
	out      []Finding
}

type tsMarks struct {
	marks
	revokes bool // the file gives up addresses of blobs
}

func marksTS(v *view, path string) []Finding {
	if v.generated() {
		return nil
	}
	r := &tsMarks{marks: marks{view: v, test: lang.IsTest(path), comments: map[int]bool{}}, revokes: strings.Contains(string(v.src), "revokeObjectURL")}
	r.readComments(v.root, silenced, func(what string) string {
		return "@ts-" + what + " keeps the compiler from telling about mistakes here, and nothing says why"
	})
	r.walk(v.root)
	return r.out
}

func (r *marks) add(kind, text string, at *ts.Node) {
	r.out = append(r.out, Finding{Kind: kind, Line: firstRow(at) + 1, Text: text})
}

// explained reports whether the author has commented on a node: above it or on its lines.
func (r *marks) explained(n *ts.Node) bool {
	for row := firstRow(n) - 1; row <= lastRow(n); row++ {
		if r.comments[row] {
			return true
		}
	}
	return false
}

// silenced is an order to the compiler with nothing after it that says why.
var silenced = regexp.MustCompile(`^(?://|/\*)\s*@ts-(ignore|nocheck|expect-error)\W*$`)

// readComments notes where comments are, and those that only silence a tool.
func (r *marks) readComments(n *ts.Node, silenced *regexp.Regexp, say func(what string) string) {
	var before *ts.Node
	for _, c := range named(n) {
		if isComment(r.kind(c)) {
			for row := firstRow(c); row <= lastRow(c); row++ {
				r.comments[row] = true
			}
			if m := silenced.FindStringSubmatch(r.text(c)); m != nil && !r.test && (before == nil || !isComment(r.kind(before)) || lastRow(before)+1 < firstRow(c)) {
				r.add(codeindex.ErrorsKind.ID, say(m[1]), c)
			}
		}
		before = c
		r.readComments(c, silenced, say)
	}
}

func (r *tsMarks) walk(n *ts.Node) {
	kind := r.kind(n)
	switch kind {
	case "catch_clause":
		if !r.test {
			r.caught(n)
		}
	case "call_expression", "new_expression":
		r.call(n)
	case "if_statement":
		r.condition(n)
	case "statement_block", "program", "switch_case", "switch_default":
		r.unreachable(n)
	case "variable_declarator", "public_field_definition", "field_definition", "pair", "assignment_expression":
		r.named(n)
	case "string", "template_string":
		if found := hardcoded.Value(r.literal(n)); found != "" && !r.test {
			r.add(codeindex.HardcodedKind.ID, found, n)
		}
	}
	for _, c := range named(n) {
		r.walk(c)
	}
}

// harmless are calls where a failure needs no word: at the end of something, where
// nothing is left to do about it, or that only prepare what will be asked for again.
var harmless = regexp.MustCompile(`^(close|cancel|abort|release|disconnect|terminate|destroy|unsubscribe|unlink|rm|kill|play|pause|vibrate|writeText|readText|json|waitFor\w*|(prefetch|preload|exitFullscreen|requestFullscreen|unlock)\w*)$`)

// answers are calls whose failure means only that a value is not there: a text that is no
// JSON, a storage the browser does not allow.
var answers = regexp.MustCompile(`^(JSON\.|(window\.|globalThis\.)?(localStorage|sessionStorage|matchMedia)\b|URL$|RegExp$|BigInt$|atob$|btoa$|decodeURI|encodeURI|Intl\.|new Intl|CSS\.)`)

// plain are calls that only put a value into another form.
var plain = regexp.MustCompile(`^(Array|Object|Number|String|Boolean|Math|Date|parseInt|parseFloat|Map|Set)\b|(^|\.)(getAttribute|toString|trim|split|slice|replace|includes|startsWith|endsWith|test|match|map|filter|every|some|find|join|get|has|toLowerCase)$`)

// excused reports whether what is tried fails only when a value is not there, or gives
// the same result itself when it finds nothing.
func (r *tsMarks) excused(tried *ts.Node, result string) bool {
	if tried == nil {
		return false
	}
	some, only, answer := false, true, false
	r.calls(tried, func(call *ts.Node) {
		text := r.what(call)
		switch {
		case answers.MatchString(text):
			some, answer = true, true
		case harmless.MatchString(lastName(text)):
			some = true
		case !plain.MatchString(text):
			only = false
		}
	})
	if some && only || answer && !strings.Contains(r.text(tried), "await ") {
		return true
	}
	return result != "" && regexp.MustCompile(`(return|\|\||\?\?|:)\s*`+regexp.QuoteMeta(result)+`(\W|$)`).MatchString(r.text(tried))
}

// documented reports whether the comment above the function around a node says what
// happens to errors.
func (r *tsMarks) documented(n *ts.Node, result string) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch r.kind(p) {
		case "function_declaration", "method_definition", "lexical_declaration", "export_statement":
		default:
			continue
		}
		above := p.PrevSibling()
		if above == nil || !isComment(r.kind(above)) {
			continue
		}
		text := r.text(above)
		return aboutErrors.MatchString(text) || result != "" && strings.Contains(text, result)
	}
	return false
}

var aboutErrors = regexp.MustCompile(`(?i)fail|error|swallow|throw|catch|reject|помил|невдач|недоступн|ошибк|недоступ`)

// caught looks at a catch clause that tells nobody.
func (r *tsMarks) caught(n *ts.Node) {
	body := r.field(n, "body")
	if body == nil || r.explained(n) {
		return
	}
	list := r.blockOf(body)
	result := ""
	if len(list) == 1 && r.kind(list[0]) == "return_statement" && len(named(list[0])) > 0 {
		result = strings.Join(strings.Fields(r.text(named(list[0])[0])), "")
	}
	if r.excused(r.field(n.Parent(), "body"), result) || r.documented(n, result) {
		return
	}
	if len(list) == 0 {
		r.add(codeindex.ErrorsKind.ID, "The error is caught and forgotten: nobody learns that something went wrong", n)
		return
	}
	if len(list) > 1 {
		return // it does something about it
	}
	switch last := list[0]; r.kind(last) {
	case "continue_statement":
		r.add(codeindex.ErrorsKind.ID, "A failed step is skipped without a trace", n)
	case "return_statement":
		if value := named(last); len(value) == 0 {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller cannot tell that something went wrong", last)
		} else if empty[result] {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller gets "+result+", as if all went well", last)
		}
	}
}

// empty are results that look like a success with nothing in it.
var empty = of("null", "undefined", "[]", "{}", `""`, "''", "0", "newMap()", "newSet()")

// calls lists the calls in some code, also those of "new".
func (r *tsMarks) calls(n *ts.Node, f func(*ts.Node)) {
	if n == nil {
		return
	}
	if kind := r.kind(n); kind == "call_expression" || kind == "new_expression" {
		f(n)
	}
	for _, c := range named(n) {
		r.calls(c, f)
	}
}

// what is the text of what a call calls: "JSON.parse", and "URL" of "new URL(…)".
func (r *tsMarks) what(call *ts.Node) string {
	if r.kind(call) == "new_expression" {
		if c := r.field(call, "constructor"); c != nil {
			return r.short(c)
		}
	}
	return r.callee(call)
}

// waits are functions of arrays and what they do with a promise: nothing.
var (
	drops  = of("forEach")
	truths = of("filter", "some", "every", "find", "findIndex", "findLast")
)

func (r *tsMarks) call(n *ts.Node) {
	text, args := r.what(n), named(r.field(n, "arguments"))
	name := lastName(text)
	fn := r.field(n, "function")
	member := fn != nil && r.kind(fn) == "member_expression"
	if len(args) > 0 {
		async := r.isAsync(args[0])
		switch {
		case async && member && drops[name] && !r.explained(n):
			r.add(codeindex.ConcurrencyKind.ID, "forEach does not wait for async functions: what follows runs before they end, and their errors are lost", args[0])
		case async && member && truths[name]:
			r.add(codeindex.ConcurrencyKind.ID, name+" does not wait for async functions: it gets a promise, which always counts as true", args[0])
		case async && text == "Promise" && r.kind(n) == "new_expression":
			r.add(codeindex.ConcurrencyKind.ID, "An error in the async function given to new Promise is lost: the promise never ends", args[0])
		case async && r.g.hooks[name]:
			r.add(codeindex.ConcurrencyKind.ID, name+" takes the promise of an async function for the function that undoes it", args[0])
		}
	}
	if r.test {
		r.testCall(n, text, args)
		return
	}
	switch {
	case member && name == "catch" && len(args) == 1:
		r.dropped(n, fn, args[0])
	case text == "Promise.allSettled" && r.alone(n) && !r.explained(n):
		r.add(codeindex.ErrorsKind.ID, "Promise.allSettled never fails, and nothing looks at its results: what goes wrong is lost", n)
	case strings.HasSuffix(text, "URL.createObjectURL") && !r.revokes && !r.explained(n):
		r.add(codeindex.ResourcesKind.ID, "The address of createObjectURL is never given up with revokeObjectURL, so its data stays in memory", n)
	}
	if service[text] || strings.HasPrefix(text, "axios.") {
		for _, a := range args[:min(1, len(args))] {
			r.address(a)
		}
	}
}

// service are calls whose first argument is the address of another program.
var service = of("fetch", "axios", "WebSocket", "EventSource")

func (r *tsMarks) address(n *ts.Node) {
	if found := hardcoded.Address(r.literal(n)); found != "" && !r.explained(n) {
		r.add(codeindex.HardcodedKind.ID, found, n)
	}
}

// literal is the text of a string up to its first value.
func (r *tsMarks) literal(n *ts.Node) string {
	switch r.kind(n) {
	case "string":
		return strings.Trim(r.text(n), `"'`)
	case "template_string":
		s, _, _ := strings.Cut(strings.Trim(r.text(n), "`"), "${")
		return s
	}
	return ""
}

// dropped finds "save().catch(() => {})".
func (r *tsMarks) dropped(n, fn, handler *ts.Node) {
	f := r.function(handler)
	if f == nil || r.explained(handler) {
		return
	}
	body := r.body(f)
	if body == nil {
		return
	}
	if r.kind(body) == "statement_block" {
		if len(named(body)) > 0 {
			return
		}
	} else if text := strings.Join(strings.Fields(r.text(r.inner(body))), ""); !empty[text] {
		return
	}
	object := r.inner(r.field(fn, "object"))
	if object == nil || r.kind(object) != "call_expression" {
		return
	}
	what := r.what(object)
	if harmless.MatchString(lastName(what)) || what == "import" || r.documented(n, "") {
		return
	}
	r.add(codeindex.ErrorsKind.ID, "What goes wrong in "+what+" is thrown away here", handler)
}

func (r *tsMarks) isAsync(n *ts.Node) bool {
	f := r.function(n)
	return f != nil && f == n && r.async(f)
}

// named looks at the value something with a name gets.
func (r *tsMarks) named(n *ts.Node) {
	name, value := cmpNode(r.field(n, "name"), cmpNode(r.field(n, "key"), cmpNode(r.field(n, "property"), r.field(n, "left")))), cmpNode(r.field(n, "value"), r.field(n, "right"))
	if name == nil || value == nil || r.test {
		return
	}
	called := strings.Trim(lastName(r.text(name)), `"'#`)
	if found := hardcoded.Named(called, r.literal(value)); found != "" && r.kind(value) == "string" && !r.explained(value) {
		r.add(codeindex.HardcodedKind.ID, found, value)
	}
	if called == "baseURL" || called == "baseUrl" {
		r.address(value)
	}
}

// condition finds one that is always the same, or was asked before in "else if".
func (r *tsMarks) condition(n *ts.Node) {
	if r.test {
		return
	}
	cond := r.inner(r.field(n, "condition"))
	if cond == nil {
		return
	}
	if kind := r.kind(cond); kind == "true" || kind == "false" {
		r.add(codeindex.UnusedKind.ID, "This condition is always "+kind, n)
	}
	text := r.text(cond)
	if strings.Contains(text, "(") {
		return // a call may answer differently
	}
	for p := n.Parent(); p != nil; p = p.Parent() {
		if r.kind(p) == "else_clause" {
			continue
		}
		if r.kind(p) != "if_statement" {
			return
		}
		if c := r.inner(r.field(p, "condition")); c != nil && r.text(c) == text {
			// Only in the branch where it was not true.
			if alt := r.field(p, "alternative"); alt != nil && alt.StartByte() <= n.StartByte() {
				r.add(codeindex.UnusedKind.ID, "This condition was asked already, so this branch never runs", n)
			}
			return
		}
	}
}

// unreachable finds a statement after one that always leaves.
func (r *tsMarks) unreachable(n *ts.Node) {
	left := false
	for _, s := range named(n) {
		kind := r.kind(s)
		if isComment(kind) {
			continue
		}
		if left {
			switch kind {
			case "function_declaration", "generator_function_declaration", "empty_statement", "interface_declaration", "type_alias_declaration":
				continue // these are there from the start
			}
			r.add(codeindex.UnusedKind.ID, "This code never runs: the line before it always leaves", s)
			return
		}
		switch kind {
		case "return_statement", "throw_statement", "break_statement", "continue_statement":
			left = true
		}
	}
}

var (
	onlyTest = regexp.MustCompile(`^(it|test|describe|suite|context|specify)\.(\w+\.)*only(\.|$)|^(fit|fdescribe)$`)
	skipTest = regexp.MustCompile(`^(it|test|describe|suite|context|specify)\.(\w+\.)*skip(\.|$)|^(xit|xtest|xdescribe)$`)
	// canFail are names of calls that fail when something is not as it should be.
	canFail = regexp.MustCompile(`(?i)expect|assert|should|verify|check|snapshot|waitFor|waitUntil|^(get|find)(All)?By|^fail$|^toHave|^toBe|^done$|^plan$|^throws|^rejects|^bench`)
)

func (r *tsMarks) testCall(n *ts.Node, text string, args []*ts.Node) {
	if len(args) < 2 || r.kind(n) != "call_expression" || r.kind(args[0]) != "string" && r.kind(args[0]) != "template_string" {
		return
	}
	title := strings.Trim(r.text(args[0]), "\"'`")
	switch {
	case onlyTest.MatchString(text):
		r.add(codeindex.TestsKind.ID, "Only this runs: "+text+" leaves out all other tests of the file", n)
	case skipTest.MatchString(text) && !r.explained(args[0]):
		r.add(codeindex.TestsKind.ID, title+" is always skipped", n)
	}
	what, _, _ := strings.Cut(text, ".")
	fn := r.function(args[len(args)-1])
	if fn == nil {
		fn = r.function(args[1])
	}
	if !r.g.tests[what] || fn == nil || r.body(fn) == nil {
		return
	}
	checks := false
	r.calls(r.body(fn), func(call *ts.Node) {
		text := r.what(call)
		root := r.rootOf(cmpNode(r.field(call, "function"), r.field(call, "constructor")))
		if canFail.MatchString(lastName(text)) || canFail.MatchString(root) || root == "cy" || root == "t" {
			checks = true
		}
	})
	if !checks && !strings.Contains(r.text(r.body(fn)), "throw ") {
		out := Finding{Kind: codeindex.TestsKind.ID, Line: firstRow(args[0]) + 1, Text: title + " checks nothing: only an exception can make it fail", Helped: true}
		r.out = append(r.out, out)
	}
}
