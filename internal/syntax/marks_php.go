package syntax

import (
	"regexp"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/hardcoded"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Places in PHP that a reviewer easily overlooks, as far as the syntax tells for certain.

type phpMarks struct {
	marks
	src       string // of the file, in lower case
	fixture   bool   // the file makes data for trying things out
	namespace bool
	imports   map[string]entries.Func
}

var (
	phpSilenced = regexp.MustCompile(`@(phpstan-ignore(?:-next-line|-line)?)\s*(?:\*/)?\s*$`)
	phpFixture  = regexp.MustCompile(`(?i)(^|/)(seeders|seeds|factories|fixtures|lang|translations)/`)
)

func marksPHP(v *view, path string) []Finding {
	if !isBlade(path) {
		return marksOfPHP(v, path)
	}
	var out []Finding
	_ = v.g.parse(path, readBlade(string(v.src)).php(true), func(v *view) { out = marksOfPHP(v, path) }) // nothing is known of one that cannot be read
	return out
}

func marksOfPHP(v *view, path string) []Finding {
	if v.generated() {
		return nil
	}
	r := &phpMarks{marks: marks{view: v, test: lang.IsTest(path), comments: map[int]bool{}}, src: strings.ToLower(string(v.src)), fixture: phpFixture.MatchString(path), imports: map[string]entries.Func{}}
	v.phpImports(r.imports)
	for _, c := range named(v.root) {
		r.namespace = r.namespace || v.kind(c) == "namespace_definition" && v.field(c, "name") != nil
	}
	r.readComments(v.root, phpSilenced, func(what string) string {
		return "@" + what + " keeps PHPStan from telling about mistakes here, and nothing says why"
	})
	r.walk(v.root)
	return r.out
}

func (r *phpMarks) walk(n *ts.Node) {
	switch kind := r.kind(n); kind {
	case "catch_clause":
		r.types(n)
		if !r.test {
			r.caught(n)
		}
	case "object_creation_expression":
		if list := named(n); len(list) > 0 && r.kind(list[0]) == "name" {
			r.foreign(list[0], "is looked for")
		}
		r.client(n)
	case "error_suppression_expression":
		r.hidden(n)
	case "if_statement":
		r.conditions(n)
	case "program", "compound_statement", "colon_block", "case_statement", "default_statement":
		r.unreachable(n)
	case "function_call_expression", "member_call_expression", "nullsafe_member_call_expression", "scoped_call_expression":
		r.call(n)
	case "method_declaration":
		if r.test && r.phpTest(n) && r.field(n, "body") != nil {
			r.testCase(r.text(r.field(n, "name")), r.field(n, "name"), r.field(n, "body"))
		}
	case "string", "encapsed_string":
		if s, _ := r.phpString(n); !r.test && !r.fixture {
			if found := hardcoded.Value(s); found != "" {
				r.add(codeindex.HardcodedKind.ID, found, n)
			}
		}
	case "property_element", "simple_parameter", "property_promotion_parameter":
		r.named(r.field(n, "name"), r.field(n, "default_value"))
	case "assignment_expression":
		r.named(r.field(n, "left"), r.field(n, "right"))
	case "const_element", "array_element_initializer":
		if list := named(n); len(list) == 2 {
			r.named(list[0], list[1])
		}
	}
	for _, c := range named(n) {
		r.walk(c)
	}
}

// phpErrors are classes of the language that are often used without their namespace.
var phpErrors = of("Exception", "Throwable", "Error", "ErrorException", "RuntimeException", "LogicException", "InvalidArgumentException", "DomainException", "LengthException",
	"OutOfRangeException", "OutOfBoundsException", "RangeException", "UnexpectedValueException", "BadMethodCallException", "TypeError", "ValueError", "JsonException", "PDOException")

// foreign finds a class of the language that is looked for in the namespace of the file.
func (r *phpMarks) foreign(name *ts.Node, how string) {
	text := r.text(name)
	if _, imported := r.imports[text]; !r.namespace || imported || !phpErrors[text] {
		return
	}
	r.out = append(r.out, Finding{Kind: codeindex.ErrorsKind.ID, Line: firstRow(name) + 1, Unless: text,
		Text: text + " " + how + " in the namespace of this file, where there is none: it needs \\" + text + " or a use"})
}

func (r *phpMarks) types(n *ts.Node) {
	for _, t := range named(r.field(n, "type")) {
		if list := named(t); len(list) == 1 && r.kind(list[0]) == "name" {
			r.foreign(list[0], "is never caught, as it is looked for")
		}
	}
}

var (
	// phpHarmless are calls where a failure needs no word, as at the end of something.
	phpHarmless = regexp.MustCompile(`(?i)^(f?close|unlink|rmdir|release|disconnect|rollback|delete|forget|flush|ini_set|set_time_limit|session_\w+|ob_\w+|chmod|touch|mkdir|opcache_\w+|header|setlocale|libxml_\w+|trigger_error|error_log|putenv|parse_str|define|socket_close|closedir|loadHTML|loadXML)$`)
	// phpReads are calls whose failure means only that a value is none.
	phpReads = regexp.MustCompile(`^(json_decode|unserialize|decrypt\w*|parse|createFromFormat|fromString|createFromTimestamp|class_exists|route)$`)
	// phpAbsent are errors that say only that there is no such thing.
	phpAbsent = regexp.MustCompile(`(NotFound|NoSuch|Missing|Decrypt|InvalidFormat|InvalidUuid|Json|UniqueConstraint|Reflection|InvalidArgument|ValueError|TypeError|OutOf|BadMethodCall)\w*$`)
	phpEmpty  = of("null", "[]", "array()", "''", `""`, "0", "collect()", "newCollection()", "0.0")
)

// caught looks at a catch clause that tells nobody.
func (r *phpMarks) caught(n *ts.Node) {
	if r.explained(n) || r.documented(n) || phpAbsent.MatchString(r.text(r.field(n, "type"))) {
		return
	}
	some, only := false, true
	for _, c := range r.phpInner(r.field(n.Parent(), "body")) {
		_, name := r.phpCall(c)
		if r.kind(c) == "object_creation_expression" {
			name = "new"
			if strings.Contains(r.text(c), "Date") || strings.Contains(r.text(c), "Reflection") {
				name = "parse"
			}
		}
		some = true
		only = only && (phpHarmless.MatchString(name) || phpReads.MatchString(name))
	}
	if some && only {
		return
	}
	list := r.phpBlock(r.field(n, "body"))
	switch {
	case len(list) == 0:
		r.add(codeindex.ErrorsKind.ID, "The error is caught and forgotten: nobody learns that something went wrong", n)
	case len(list) > 1: // it does something about it
	case r.kind(list[0]) == "continue_statement":
		r.add(codeindex.ErrorsKind.ID, "A failed step is skipped without a trace", n)
	case r.kind(list[0]) == "return_statement":
		value := named(list[0])
		if len(value) == 0 {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller cannot tell that something went wrong", list[0])
		} else if result := strings.Join(strings.Fields(r.text(value[0])), ""); phpEmpty[result] || phpEmpty[strings.ToLower(result)] {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller gets "+result+", as if all went well", list[0])
		}
	}
}

// phpInner lists the calls in some code, also those of "new".
func (r *phpMarks) phpInner(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	var out []*ts.Node
	if kind := r.kind(n); phpCalls[kind] || kind == "object_creation_expression" {
		out = append(out, n)
	}
	for _, c := range named(n) {
		out = append(out, r.phpInner(c)...)
	}
	return out
}

// documented reports whether the comment above the function around a node says what
// happens to errors.
func (r *phpMarks) documented(n *ts.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if kind := r.kind(p); kind == "method_declaration" || kind == "function_definition" {
			above := p.PrevSibling()
			return above != nil && isComment(r.kind(above)) && aboutErrors.MatchString(r.text(above))
		}
	}
	return false
}

// hidden finds "@copy($a, $b);": nothing looks at the result, and the warning is gone too.
func (r *phpMarks) hidden(n *ts.Node) {
	list := named(n)
	if p := n.Parent(); r.test || len(list) != 1 || p == nil || r.kind(p) != "expression_statement" || r.explained(n) {
		return
	}
	if on, name := r.phpCall(list[0]); name != "" && !phpHarmless.MatchString(name) {
		r.add(codeindex.ErrorsKind.ID, "@ hides what goes wrong in "+on+name+", and nothing looks at its result", n)
	}
}

// phpDebug are functions that show data to a developer.
var phpDebug = of("dd", "ddd", "dump", "var_dump", "ray", "xdebug_break", "debug_zval_refcount")

func (r *phpMarks) call(n *ts.Node) {
	on, name := r.phpCall(n)
	args := r.phpArgs(n)
	if r.test {
		title := ""
		if len(args) > 0 {
			title, _ = r.phpString(args[0])
		}
		switch fn := r.last(args); {
		case on == "" && (name == "it" || name == "test") && title != "" && fn != nil && r.body(fn) != nil:
			r.testCase(title, args[0], r.body(fn))
		case (name == "only" || name == "skip" && len(args) == 0) && r.pest(n) != "":
			text := r.pest(n) + " is always skipped"
			if name == "only" {
				text = "Only this runs: ->only() leaves out all other tests"
			}
			if !r.explained(n) {
				r.add(codeindex.TestsKind.ID, text, n)
			}
		}
		return
	}
	switch {
	case on == "" && phpDebug[name] && !r.explained(n) && !r.debugs(n):
		r.out = append(r.out, Finding{Kind: codeindex.UnusedKind.ID, Line: firstRow(n) + 1, Text: name + "() shows data to a developer: it looks left over from a search for a mistake"})
	case on == "" && name == "curl_init" && !strings.Contains(r.src, "timeout"):
		r.add(codeindex.ResourcesKind.ID, "This request has no time limit: without CURLOPT_TIMEOUT it may wait forever", n)
	case name == "beginTransaction" && strings.Contains(r.src, "commit") && !strings.Contains(r.src, "rollback"):
		r.add(codeindex.ResourcesKind.ID, "If something fails before the commit, the transaction stays open: nothing here rolls it back", n)
	case on == "" && (name == "define" || name == "env") && len(args) == 2:
		r.named(args[0], args[1])
	}
	at := -1
	switch {
	case on == "" && (name == "curl_init" || name == "file_get_contents" || strings.HasPrefix(name, "wp_remote_") || strings.HasPrefix(name, "wp_safe_remote_")),
		strings.HasPrefix(on, "Http::") && (httpVerbs[name] != "" || name == "baseUrl"):
		at = 0
	case on != "" && name == "request":
		at = 1
	case on == "" && name == "curl_setopt" && len(args) > 2 && r.text(args[1]) == "CURLOPT_URL":
		at = 2
	}
	if at >= 0 && at < len(args) {
		r.address(args[at])
	}
}

// debugs reports whether code is in a function that is there to show data.
func (r *phpMarks) debugs(n *ts.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if name := r.field(p, "name"); name != nil && r.g.decls[r.kind(p)].kind != "" && forDebug.MatchString(r.text(name)) {
			return true
		}
	}
	return false
}

var forDebug = regexp.MustCompile(`(?i)dump|debug|^dd|inspect`)

func (r *phpMarks) last(args []*ts.Node) *ts.Node {
	if len(args) < 2 {
		return nil
	}
	return r.function(args[len(args)-1])
}

// pest is the title of the test a call is chained to: it('saves', …)->skip().
func (r *phpMarks) pest(n *ts.Node) string {
	for n = r.field(n, "object"); n != nil; n = r.field(n, "object") {
		if on, name := r.phpCall(n); on == "" && (name == "it" || name == "test" || name == "describe") {
			if args := r.phpArgs(n); len(args) > 0 {
				s, _ := r.phpString(args[0])
				return s
			}
		}
	}
	return ""
}

func (r *phpMarks) address(n *ts.Node) {
	s, _ := r.phpString(n)
	if found := hardcoded.Address(s); found != "" && !r.fixture && !r.explained(n) {
		r.add(codeindex.HardcodedKind.ID, found, n)
	}
}

// client finds clients of Guzzle, which wait forever if they are not told otherwise.
func (r *phpMarks) client(n *ts.Node) {
	list := named(n)
	if r.test || len(list) == 0 || strings.Contains(r.src, "timeout") {
		return
	}
	class := r.text(list[0])
	if from, ok := r.imports[class]; ok {
		class = from.Pkg + `\` + from.Name
	}
	if !strings.HasSuffix(strings.ReplaceAll(class, "/", `\`), `GuzzleHttp\Client`) {
		return
	}
	if args := r.phpArgs(n); len(args) == 0 || r.kind(args[0]) == "array_creation_expression" {
		r.add(codeindex.ResourcesKind.ID, "This client has no time limit: without the option timeout Guzzle may wait forever", n)
	}
}

// phpRule is a text that says what a value has to be like, such as "required|min:8".
var phpRule = regexp.MustCompile(`\||^\w+:\w|^(required|nullable|sometimes|string)\b`)

// named looks at the value something with a name gets.
func (r *phpMarks) named(name, value *ts.Node) {
	if name == nil || value == nil || r.test || r.fixture {
		return
	}
	called, isString := r.phpString(name)
	if !isString {
		called = r.text(name)
	}
	called = strings.TrimLeft(called[strings.LastIndexAny(called, ">:.")+1:], "$")
	if called == "base_uri" || called == "base_url" || called == "baseUrl" {
		r.address(value)
	}
	s, whole := r.phpString(value)
	if !whole || phpRule.MatchString(s) || r.explained(value) {
		return
	}
	if found := hardcoded.Named(called, s); found != "" {
		r.add(codeindex.HardcodedKind.ID, found, value)
	}
}

// conditions finds one that is always the same, or was asked before in "elseif".
func (r *phpMarks) conditions(n *ts.Node) {
	if r.test {
		return
	}
	if p := n.Parent(); p != nil && r.kind(p) == "else_clause" {
		return // seen with the first one
	}
	asked := map[string]bool{}
	for n != nil {
		at := n
		n = nil
		parts := []*ts.Node{at}
		for _, c := range named(at) {
			switch r.kind(c) {
			case "else_if_clause":
				parts = append(parts, c)
			case "else_clause":
				if body := r.field(c, "body"); body != nil && r.kind(body) == "if_statement" {
					n = body
				}
			}
		}
		for _, p := range parts {
			cond := r.inner(r.field(p, "condition"))
			if cond == nil {
				continue
			}
			text := r.text(cond)
			if r.kind(cond) == "boolean" {
				if r.declares(r.field(p, "body")) || r.explained(p) {
					continue // it only tells an editor of a class
				}
				r.add(codeindex.UnusedKind.ID, "This condition is always "+strings.ToLower(text), p)
				continue
			}
			if strings.Contains(text, "(") {
				continue // a call may answer differently
			}
			if asked[text] {
				r.add(codeindex.UnusedKind.ID, "This condition was asked already, so this branch never runs", p)
			}
			asked[text] = true
		}
	}
}

func (r *phpMarks) declares(body *ts.Node) bool {
	for _, s := range r.phpBlock(body) {
		if r.g.decls[r.kind(s)].kind != "" {
			return true
		}
	}
	return false
}

// unreachable finds a statement after one that always leaves.
func (r *phpMarks) unreachable(n *ts.Node) {
	left := false
	for _, s := range named(n) {
		kind := r.kind(s)
		switch {
		case isComment(kind):
		case kind == "named_label_statement":
			left = false
		case left:
			if strings.HasSuffix(kind, "_statement") && kind != "empty_statement" && kind != "break_statement" && kind != "return_statement" && !r.explained(s) && !strings.Contains(r.text(s), "yield") {
				r.add(codeindex.UnusedKind.ID, "This code never runs: the line before it always leaves", s)
				return
			}
		case kind == "return_statement", kind == "break_statement", kind == "continue_statement", r.throws(s), kind == "exit_statement", kind == "expression_statement" && r.leaves(s):
			left = true
		}
	}
}

var (
	// phpChecks are names of calls that fail when something is not as it should be.
	phpChecks   = regexp.MustCompile(`(?i)assert|expect|should|verify|check|^see|^dontSee|^fail$|^throws|doesNotPerform|^todo$`)
	phpNoChecks = regexp.MustCompile(`@(doesNotPerformAssertions|expectedException)`)
	phpSkips    = of("markTestSkipped", "markTestIncomplete")
	phpDecided  = of("true", "false", "null", "1")
)

func (r *phpMarks) testCase(title string, at, body *ts.Node) {
	for _, s := range r.phpBlock(body) {
		if list := named(s); r.kind(s) == "expression_statement" && len(list) == 1 {
			if _, name := r.phpCall(list[0]); phpSkips[name] {
				if len(r.phpArgs(list[0])) == 0 && !r.explained(s) {
					r.add(codeindex.TestsKind.ID, title+" is always skipped", s)
				}
				return
			}
		}
	}
	for _, c := range r.phpInner(body) {
		_, name := r.phpCall(c)
		if args := r.phpArgs(c); phpChecks.MatchString(name) && (len(args) == 0 || !strings.HasPrefix(name, "assert") || !phpDecided[strings.ToLower(r.text(args[0]))] || len(args) > 1 && name != "assertTrue") {
			return
		}
	}
	if strings.Contains(r.text(body), "throw ") {
		return
	}
	if above := at.Parent().PrevSibling(); above != nil && isComment(r.kind(above)) && phpNoChecks.MatchString(r.text(above)) {
		return
	}
	r.out = append(r.out, Finding{Kind: codeindex.TestsKind.ID, Line: firstRow(at) + 1, Text: title + " checks nothing: only an exception can make it fail", Helped: true})
}
