package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/hardcoded"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Places in Java and C# that a reviewer easily overlooks, as far as the syntax tells for
// certain. What only one of them has is in marks_java.go and marks_csharp.go.

// bracesWords are the names that matter in one of the languages.
type bracesWords struct {
	// harmless are calls where a failure needs no word, as at the end of something; reads
	// are those whose failure means only that a value is none; plain only put a value into
	// another form.
	harmless, reads, plain *regexp.Regexp
	// absent are errors that say only that there is no such thing, or that somebody wants
	// to stop.
	absent *regexp.Regexp
	empty  set // results that look like a success with nothing in it
	// opens are calls that give something to be closed, closes the methods for that.
	opens, closes *regexp.Regexp
	closing       string // how the language closes it in any case
	locks         map[string]string
	services      *regexp.Regexp // calls whose first text is the address of another program
	leftOver      set            // calls that stop the program for a developer
	noError       *regexp.Regexp // names of tests that only see that nothing fails
	skips         *regexp.Regexp // annotations that leave a test out
	anyError      *regexp.Regexp // a check that passes with any mistake
	alone         func(r *bracesMarks, call *ts.Node, name string) string
	call          func(r *bracesMarks, n *ts.Node, name string)
	declared      func(r *bracesMarks, n *ts.Node)
}

type bracesMarks struct {
	marks
	*bracesWords
	src     string
	fixture bool // the file makes data for trying things out
}

var (
	bracesFixture = regexp.MustCompile(`(?i)(^|/)(seeds?|seeders?|fixtures?|migrations?|examples?|samples?|docs|benchmarks?|testdata)/`)
	// ignoredName is how people say that an error does not matter.
	ignoredName = regexp.MustCompile(`(?i)^(_+|ignored?\w*|\w*ignored?|expected|unused|swallow\w*)$`)
	noSilencer  = regexp.MustCompile(`$^`)
)

func marksBraces(w *bracesWords) func(v *view, path string) []Finding {
	return func(v *view, path string) []Finding {
		if v.generated() {
			return nil
		}
		r := &bracesMarks{marks: marks{view: v, test: lang.IsTest(path), comments: map[int]bool{}}, bracesWords: w, src: string(v.src), fixture: bracesFixture.MatchString(path)}
		r.readComments(v.root, noSilencer, func(string) string { return "" })
		r.walk(v.root)
		// So often in one file it is a habit.
		if other := slices.DeleteFunc(slices.Clone(r.out), func(f Finding) bool { return f.Text == anyMistake }); len(r.out)-len(other) >= habit {
			r.out = other
		}
		return r.out
	}
}

func (r *bracesMarks) walk(n *ts.Node) {
	switch kind := r.kind(n); kind {
	case "catch_clause":
		if !r.test {
			r.caught(n)
		}
	case "finally_clause":
		r.leavesFinally(r.steps(n), false)
	case "if_statement":
		r.conditions(n)
	case "block", "constructor_body", "switch_block_statement_group", "switch_section":
		r.unreachable(r.steps(n))
	case "method_invocation", "invocation_expression", "object_creation_expression":
		r.calls(n)
	case "string_literal", "verbatim_string_literal", "raw_string_literal", "interpolated_string_expression":
		if s, _ := r.written(n); !r.test && !r.fixture {
			if found := hardcoded.Value(s); found != "" {
				r.add(codeindex.HardcodedKind.ID, found, n)
			}
		}
	case "variable_declarator", "property_declaration", "resource":
		name, value := r.variable(n)
		r.named(name, value)
		if kind == "variable_declarator" {
			r.opened(name, value, n)
		}
	case "assignment_expression":
		r.named(r.field(n, "left"), r.field(n, "right"))
	case "element_value_pair":
		r.named(r.field(n, "key"), r.field(n, "value"))
	case "method_declaration":
		if r.test && r.g.entry(r.view, n, nil, r.text(r.field(n, "name"))) == EntryTest {
			r.testCase(n)
		}
	}
	r.declared(r, n)
	for _, c := range named(n) {
		r.walk(c)
	}
}

// missing reports whether errors say no more than that something is not there.
func (r *bracesMarks) missing(types []string) bool {
	return len(types) > 0 && !slices.ContainsFunc(types, func(t string) bool { return !r.absent.MatchString(t) })
}

// excused reports whether it needs no word when some code fails.
func (r *bracesMarks) excused(tried *ts.Node) bool {
	some := false
	for _, c := range r.callsIn(tried) {
		switch name := lastName(r.called(c)); {
		case strings.HasPrefix(r.called(c), "new"):
		case r.harmless.MatchString(name), r.reads.MatchString(name):
			some = true
		case !r.plain.MatchString(name):
			return false
		}
	}
	return some
}

// documented reports whether the comment above the function around a node says what
// happens to errors.
func (r *bracesMarks) documented(n *ts.Node) bool {
	fn := r.around(n)
	if fn == nil {
		return false
	}
	for above := fn.PrevSibling(); above != nil && isComment(r.kind(above)); above = above.PrevSibling() {
		if aboutErrors.MatchString(r.text(above)) {
			return true
		}
	}
	return false
}

// caught looks at a catch clause that tells nobody.
func (r *bracesMarks) caught(n *ts.Node) {
	types, name := r.caughtIn(n)
	list := r.steps(r.field(n, "body"))
	if r.explained(n) || ignoredName.MatchString(name) || r.contains(n, "catch_filter_clause") {
		return
	}
	if slices.Contains(types, "InterruptedException") {
		r.interrupted(n)
		return
	}
	if r.missing(types) {
		return
	}
	r.lostCause(n, name)
	if len(list) > 1 || r.documented(n) || r.excused(r.field(n.Parent(), "body")) {
		return
	}
	if len(list) == 0 {
		r.add(codeindex.ErrorsKind.ID, "The error is caught and forgotten: nobody learns that something went wrong", n)
		return
	}
	switch last := list[0]; r.kind(last) {
	case "continue_statement":
		r.add(codeindex.ErrorsKind.ID, "A failed step is skipped without a trace", n)
	case "return_statement":
		if value := named(last); len(value) == 0 {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller cannot tell that something went wrong", last)
		} else if result := r.madeOf(value[0]); r.empty[result] {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller gets "+r.short(value[0])+", as if all went well", last)
		}
	case "expression_statement":
		if r.text(last) == name+".printStackTrace();" {
			r.add(codeindex.ErrorsKind.ID, "The error goes to the console only: the log and the caller learn nothing of it", last)
		}
	}
}

// interrupted looks at a caught request to stop.
func (r *bracesMarks) interrupted(n *ts.Node) {
	body := r.field(n, "body")
	// A variable may keep it: interrupted = true.
	if body == nil || r.contains(body, "throw_statement", "return_statement", "break_statement", "assignment_expression") {
		return
	}
	for _, c := range r.callsIn(body) {
		if name := lastName(r.called(c)); strings.Contains(strings.ToLower(name), "interrupt") || name == "exit" {
			return
		}
	}
	r.add(codeindex.ConcurrencyKind.ID, "The request to stop is forgotten here: Thread.currentThread().interrupt() keeps it for the code around", n)
}

// lostCause finds a new error in place of a caught one that it says nothing of.
func (r *bracesMarks) lostCause(n *ts.Node, name string) {
	body := r.field(n, "body")
	list := r.steps(body)
	if len(list) == 0 || r.kind(list[len(list)-1]) != "throw_statement" || name != "" && r.mentions(body, name) {
		return
	}
	made := named(list[len(list)-1])
	if len(made) == 0 || r.kind(made[0]) != "object_creation_expression" {
		return
	}
	// Somebody was told before.
	if len(list) > 1 {
		return
	}
	r.add(codeindex.ErrorsKind.ID, "The new error does not say what caused it: the one that was caught is lost", list[0])
}

// leavesFinally finds what throws an error away that is on its way through finally.
func (r *bracesMarks) leavesFinally(list []*ts.Node, loop bool) {
	for _, n := range list {
		kind := r.kind(n)
		switch kind {
		case "for_statement", "enhanced_for_statement", "foreach_statement", "while_statement", "do_statement", "switch_expression", "switch_statement":
			r.leavesFinally(named(n), true)
			continue
		case "class_body":
			continue
		}
		if bracesFunctions[kind] {
			continue
		}
		if kind == "return_statement" || !loop && (kind == "break_statement" || kind == "continue_statement") {
			r.add(codeindex.ErrorsKind.ID, "This "+strings.TrimSuffix(kind, "_statement")+" in finally throws away the error that is on its way", n)
			continue
		}
		r.leavesFinally(named(n), loop)
	}
}

func (r *bracesMarks) calls(n *ts.Node) {
	name := r.called(n)
	args, _ := r.arguments(n)
	if r.test {
		r.testCall(n, name, args)
		return
	}
	if r.leftOver[name] && !r.explained(n) {
		r.add(codeindex.UnusedKind.ID, name+"() stops the program for a developer: it looks left over from a search for a mistake", n)
	}
	if release := r.locks[lastName(name)]; release != "" && strings.Contains(name, ".") && (r.statement(n) || r.kind(n.Parent()) == "await_expression" && r.statement(n.Parent())) {
		r.taken(n, strings.TrimSuffix(name, "."+lastName(name)), release)
	}
	if len(args) > 0 && r.services.MatchString(name) && !errorType.MatchString(r.src) {
		if s, _ := r.written(args[0]); !r.fixture && !r.explained(n) {
			if found := hardcoded.Address(s); found != "" {
				r.add(codeindex.HardcodedKind.ID, found, args[0])
			}
		}
	}
	r.call(r, n, name)
}

// taken finds a lock that stays taken when something fails before it is given back.
func (r *bracesMarks) taken(n *ts.Node, lock, release string) {
	fn := r.around(n)
	if fn == nil || r.explained(n) {
		return
	}
	released := false
	for _, c := range r.callsIn(fn) {
		if r.called(c) != lock+"."+release {
			continue
		}
		if args, _ := r.arguments(c); len(args) > 0 {
			return // no lock, or one of many
		}
		released = true
		if same(c.Parent().PrevSibling(), n.Parent()) {
			return // it only waits for others to be ready
		}
		for p := c.Parent(); p != nil && !same(p, fn); p = p.Parent() {
			if kind := r.kind(p); kind == "finally_clause" || kind == "catch_clause" {
				return
			}
		}
	}
	if released {
		r.add(codeindex.ResourcesKind.ID, "If something fails before "+lock+"."+release+"(), the lock stays taken: it belongs into finally", n)
	}
}

// opened finds something in a variable of a function that nothing closes and nobody else gets.
func (r *bracesMarks) opened(id, call, at *ts.Node) {
	fn := r.around(at)
	if r.test || fn == nil || id == nil || call == nil || !r.opening(call) || r.explained(at) {
		return
	}
	statement := at.Parent()
	for statement != nil && !strings.HasSuffix(r.kind(statement), "_statement") && r.kind(statement) != "local_variable_declaration" {
		statement = statement.Parent()
	}
	if statement == nil || r.kind(statement) == "using_statement" || strings.HasPrefix(r.text(statement), "using ") || strings.HasPrefix(r.text(statement), "await using ") {
		return
	}
	name := r.text(id)
	closed := false
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if r.kind(n) == "identifier" && r.text(n) == name && !same(n, id) {
			p := n.Parent()
			switch r.kind(p) {
			case "method_invocation":
				if same(r.field(p, "object"), n) {
					closed = closed || r.closes.MatchString(r.text(r.field(p, "name")))
				} else if same(r.field(p, "name"), n) {
					break // a method of the same name
				}
			case "member_access_expression":
				if same(r.field(p, "expression"), n) {
					closed = closed || r.closes.MatchString(r.madeOf(r.field(p, "name")))
				}
			case "conditional_access_expression":
				closed = closed || r.closes.MatchString(lastName(r.madeOf(p)))
			default:
				closed = true // somebody else has it
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(fn)
	if !closed {
		r.add(codeindex.ResourcesKind.ID, name+" is never closed: "+r.closing+" closes it in any case", at)
	}
}

// opening reports whether a call opens something, also within another that only wraps it.
func (r *bracesMarks) opening(call *ts.Node) bool {
	for call != nil && (r.kind(call) == "await_expression" || r.kind(call) == "cast_expression") {
		list := named(call)
		call = list[len(list)-1]
	}
	if !bracesCalls[r.kind(call)] {
		return false
	}
	name := r.called(call)
	if r.opens.MatchString(name) {
		return true
	}
	args, _ := r.arguments(call)
	return strings.HasPrefix(name, "new ") && wrapsStream.MatchString(name) && len(args) > 0 && r.opening(args[0])
}

var wrapsStream = regexp.MustCompile(`(Reader|Writer|Stream|Scanner)$`)

// named looks at the value something with a name gets.
func (r *bracesMarks) named(name, value *ts.Node) {
	if name == nil || value == nil || r.test || r.fixture {
		return
	}
	called := lastName(r.madeOf(name))
	if r.kind(name) == "element_access_expression" { // config["Password"] = …
		if keys := named(name); len(keys) > 1 {
			if inner := named(keys[len(keys)-1]); len(inner) > 0 && len(named(inner[0])) > 0 {
				called, _ = r.written(named(inner[0])[0])
			}
		}
	} else if s, whole := r.written(name); whole {
		called = lastName(s)
	}
	s, whole := r.written(value)
	if !whole || r.explained(value) {
		return
	}
	if found := hardcoded.Named(called, s); found != "" {
		r.add(codeindex.HardcodedKind.ID, found, value)
	}
}

// conditions finds one that is always the same, or was asked before in "else if".
func (r *bracesMarks) conditions(n *ts.Node) {
	if r.test {
		return
	}
	cond := r.inner(r.field(n, "condition"))
	if cond == nil {
		return
	}
	text := r.text(cond)
	if text == "true" || text == "false" {
		if !r.explained(n) {
			r.add(codeindex.UnusedKind.ID, "This condition is always "+text, n)
		}
		return
	}
	changes := func(c *ts.Node) bool { // it may answer differently
		return len(r.callsIn(c)) > 0 || r.contains(c, "assignment_expression", "update_expression", "postfix_unary_expression", "prefix_unary_expression") && strings.Contains(r.text(c), "++") || r.contains(c, "assignment_expression")
	}
	if len(r.callsIn(cond)) > 0 {
		return
	}
	for at, p := n, n.Parent(); p != nil && r.kind(p) == "if_statement" && same(r.field(p, "alternative"), at); at, p = p, p.Parent() {
		c := r.inner(r.field(p, "condition"))
		if c == nil || changes(c) {
			return
		}
		if r.text(c) == text {
			r.add(codeindex.UnusedKind.ID, "This condition was asked already, so this branch never runs", n)
			return
		}
	}
}

// unreachable finds a statement after one that always leaves.
func (r *bracesMarks) unreachable(list []*ts.Node) {
	if len(list) > 0 && strings.Contains(r.text(list[0].Parent()), "\n#") {
		return // what #if leaves out is not known, and it may cut a statement in two
	}
	left := false
	for _, s := range list {
		kind := r.kind(s)
		if left {
			switch {
			case kind == "local_function_statement" || kind == "empty_statement" || kind == "break_statement":
				continue // it is there from the start, or does no harm
			case strings.HasPrefix(kind, "preproc_") || kind == "labeled_statement" || strings.HasPrefix(kind, "switch_") || !strings.HasSuffix(kind, "_statement") && !strings.HasSuffix(kind, "_declaration"):
				return
			}
			if !r.explained(s) {
				r.add(codeindex.UnusedKind.ID, "This code never runs: the line before it always leaves", s)
			}
			return
		}
		switch kind {
		case "return_statement", "throw_statement", "break_statement", "continue_statement":
			left = true
		}
	}
}

// bracesChecks are names of calls that fail when something is not as it should be.
var bracesChecks = regexp.MustCompile(`(?i)assert|expect|should|verif|check|validat|ensure|fail|throws|snapshot|approv|receive|inspect|compare|match|await(ility)?\.|until|stepverifier|^then`)

const habit = 5

const anyMistake = "Any mistake passes this check, also one of the test itself: it should name the error"

// errorType is code with an error of its own: an address there names what went wrong, and
// nobody calls it.
var errorType = regexp.MustCompile(`\bclass\s+\w+(Exception|Error)\b`)

func (r *bracesMarks) testCall(n *ts.Node, name string, args []*ts.Node) {
	if !r.statement(n) && r.kind(n.Parent()) != "await_expression" || r.explained(n) {
		return
	}
	if what := r.alone(r, n, name); what != "" {
		r.add(codeindex.TestsKind.ID, what, n)
		return
	}
	if r.anyError.MatchString(strings.Join(strings.Fields(r.text(n)), "")) && r.view.alone(n) {
		r.add(codeindex.TestsKind.ID, anyMistake, n)
	}
}

func (r *bracesMarks) testCase(fn *ts.Node) {
	id, body := r.field(fn, "name"), r.field(fn, "body")
	title := r.text(id)
	own := r.annotations(fn)
	for _, a := range own {
		if r.skips.MatchString(a.name) {
			if args, _ := r.arguments(a.node); len(args) == 0 && !r.explained(a.node) {
				r.add(codeindex.TestsKind.ID, title+" is always skipped, and nothing says why", id)
			}
			return
		}
	}
	list := r.steps(body)
	head := string(r.src[fn.StartByte():id.StartByte()])
	if len(list) == 0 || r.noError.MatchString(title) || strings.Contains(strings.ToLower(head), "expected") || r.contains(body, "throw_statement", "throw_expression", "return_statement") {
		return
	}
	checks := r.contains(body, "assert_statement")
	for _, c := range r.callsIn(body) {
		name := r.called(c)
		args, _ := r.arguments(c)
		always := len(args) == 1 && r.text(args[0]) == "true" && strings.HasSuffix(strings.ToLower(name), "true")
		if bracesChecks.MatchString(name) && !always {
			checks = true
		}
	}
	if !checks {
		r.out = append(r.out, Finding{Kind: codeindex.TestsKind.ID, Line: firstRow(id) + 1, Text: title + " checks nothing: only an exception can make it fail", Helped: true})
	}
}
