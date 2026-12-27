package syntax

import (
	"path"
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/gone"
	"github.com/igorrius/rabbithole/internal/lang"
)

// How Java and C# write protection. A function is anything with a name, also a class and a
// field; what stands above it as an annotation or an attribute belongs to it.

// bracesGuards are the names that protect in one of the languages.
type bracesGuards struct {
	protects *regexp.Regexp // calls that protect, by their last names
	ignores  set            // and those that only have such a name
	asserts  *regexp.Regexp // the same by the whole of what is called, such as "Assert.notNull"
	guards   *regexp.Regexp // annotations that let only some calls or values through
	// rules are annotations for values; other tools have some of the same names, so
	// ruled has to be in the file.
	rules *regexp.Regexp
	ruled string
	// transactions are annotations, and begins calls that begin one.
	transactions, begins *regexp.Regexp
	locks                *regexp.Regexp // calls that take a lock
	quits                set            // calls that end the program or the request
	loops                *regexp.Regexp // annotations that run a test several times
	checks               *regexp.Regexp // calls that check something in a test
	refuses              *regexp.Regexp // calls that end with an error when something is not there
	attributes           bool           // written as [Authorize]
	closes               []string       // methods with which something is given back
}

type bracesProtection struct {
	*view
	*bracesGuards
	as    string
	test  bool
	made  bool // nobody has written the file
	ruled bool
	out   []*gone.Function
}

func protectionBraces(g *bracesGuards) func(v *view, p, as string) []*gone.Function {
	return func(v *view, p, as string) []*gone.Function {
		r := &bracesProtection{view: v, bracesGuards: g, as: as, test: lang.IsTest(p), made: v.generated(), ruled: strings.Contains(string(v.src), g.ruled)}
		r.children(v.root, r.function(path.Base(as), "", v.root, false))
		return r.out
	}
}

func (r *bracesProtection) function(name, params string, n *ts.Node, test bool) *gone.Function {
	f := &gone.Function{Scope: r.as, Group: path.Dir(r.as), Name: name, Params: params, From: firstRow(n) + 1, To: lastRow(n) + 1,
		Test: r.test, Case: test, Generated: r.made, Names: map[string]bool{}}
	r.out = append(r.out, f)
	return f
}

func (r *bracesProtection) add(f *gone.Function, t gone.Thing, at *ts.Node) {
	t.Line = firstRow(at) + 1
	f.Things = append(f.Things, t)
}

func (r *bracesProtection) children(n *ts.Node, f *gone.Function) {
	for _, c := range named(n) {
		r.walk(c, f)
	}
}

// define reads something with a name.
func (r *bracesProtection) define(n, id *ts.Node, f *gone.Function) *gone.Function {
	name := r.text(id)
	if f != r.out[0] {
		name = f.Name + "." + name
	}
	params := ""
	for _, p := range named(r.field(n, "parameters")) {
		if t := r.field(p, "type"); t != nil {
			params += r.text(t) + ","
		}
	}
	test := r.test && r.kind(n) == "method_declaration" && r.g.entry(r.view, n, nil, name) == EntryTest
	inner := r.function(name, params, n, test)
	r.annotated(inner, n)
	if r.modified(n, "synchronized") && !r.test {
		r.add(inner, gone.Thing{Kind: gone.Lock, Text: "a lock on this", Verb: "hold"}, n)
	}
	return inner
}

func (r *bracesProtection) annotated(f *gone.Function, n *ts.Node) {
	for _, a := range r.annotations(n) {
		text := "@" + a.name
		if r.attributes {
			text = "[" + a.name + "]"
		}
		switch {
		case r.test:
			if r.loops.MatchString(a.name) {
				f.Loops++
			}
		case r.transactions.MatchString(a.name):
			r.add(f, gone.Thing{Kind: gone.Lock, Text: text, Verb: "run in"}, a.node)
		case r.guards.MatchString(a.name), r.ruled && r.rules.MatchString(a.name):
			r.add(f, gone.Thing{Kind: gone.Call, Text: text, Verb: "have"}, a.node)
		}
	}
}

func (r *bracesProtection) walk(n *ts.Node, f *gone.Function) {
	kind := r.kind(n)
	switch {
	case isComment(kind):
		return
	case bracesTypes[kind], kind != "lambda_expression" && kind != "anonymous_method_expression" && kind != "accessor_declaration" && bracesFunctions[kind]:
		if id := r.field(n, "name"); id != nil {
			r.children(n, r.define(n, id, f))
			return
		}
	}
	switch kind {
	case "field_declaration":
		if d := cmpNode(r.field(n, "declarator"), r.declarator(n)); d != nil && r.field(d, "name") != nil {
			r.children(n, r.define(n, r.field(d, "name"), f))
			return
		}
	case "formal_parameter", "parameter":
		// The components of a record are its fields.
		if p := n.Parent(); r.field(n, "name") != nil && p.Parent() != nil && r.kind(p.Parent()) == "record_declaration" {
			r.children(n, r.define(n, r.field(n, "name"), f))
			return
		}
		r.annotated(f, n)
	case "identifier", "type_identifier":
		f.Names[r.text(n)] = true
	case "for_statement", "enhanced_for_statement", "foreach_statement", "while_statement", "do_statement":
		f.Loops++
	case "if_statement":
		cond := r.inner(r.field(n, "condition"))
		branch := gone.Thing{Kind: gone.Branch}
		if cond != nil {
			branch.Text = r.short(cond)
		}
		r.add(f, branch, n)
		if cond != nil && strings.Contains(r.text(cond), "ModelState.IsValid") && !r.test {
			r.add(f, gone.Thing{Kind: gone.Call, Text: "ModelState.IsValid", Verb: "check"}, n)
		} else if cond != nil && r.fails(r.steps(r.field(n, "consequence")), cond) {
			r.check(f, cond, r.short(cond), n)
		}
	case "switch_expression", "switch_statement", "ternary_expression", "conditional_expression":
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
	case "binary_expression": // name ?? throw new …
		if right := r.field(n, "right"); right != nil && r.kind(right) == "throw_expression" {
			r.add(f, gone.Thing{Kind: gone.Branch}, n)
			r.check(f, r.field(n, "left"), r.short(r.field(n, "left"))+" ??", n)
		}
	case "assert_statement":
		if r.test {
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		} else if list := named(n); len(list) > 0 {
			r.check(f, r.inner(list[0]), r.short(list[0]), n)
		}
	case "synchronized_statement", "lock_statement":
		if list := named(n); len(list) > 0 && !r.test {
			on := "this"
			if inner := r.inner(list[0]); inner != nil {
				on = r.madeOf(inner)
			}
			r.add(f, gone.Thing{Kind: gone.Lock, Text: "a lock on " + on, Verb: "hold"}, n)
		}
	case "try_statement", "try_with_resources_statement":
		r.try(f, n)
	case "resource", "variable_declarator":
		if name, value := r.variable(n); name != nil && (kind == "resource" || r.using(n)) && !r.test {
			for _, e := range r.closes { // back at the end
				r.add(f, gone.Thing{Kind: gone.Plain, Text: r.text(name) + "." + e}, n)
			}
			_ = value
		}
	case "assignment_expression":
		if name := lastName(r.madeOf(r.field(n, "left"))); bracesLimit.MatchString(name) && !r.test {
			r.add(f, gone.Thing{Kind: gone.Limit, Text: name}, n)
		}
	case "method_invocation", "invocation_expression", "object_creation_expression":
		r.call(f, n)
	}
	r.children(n, f)
}

// declarator is the first variable of a field in C#.
func (v *view) declarator(n *ts.Node) *ts.Node {
	for _, c := range named(n) {
		switch v.kind(c) {
		case "variable_declaration":
			return v.declarator(c)
		case "variable_declarator":
			return c
		}
	}
	return nil
}

// using reports whether C# gives a variable back at the end by itself.
func (v *view) using(n *ts.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch v.kind(p) {
		case "using_statement":
			return true
		case "local_declaration_statement":
			text := v.text(p)
			return strings.HasPrefix(text, "using ") || strings.HasPrefix(text, "await using ")
		case "variable_declaration":
		default:
			return false
		}
	}
	return false
}

// bracesLimit are names of what limits the time of something.
var bracesLimit = regexp.MustCompile(`(?i)^(set|with|use|add)?\w*time_?out(ms|millis|seconds|after|policy)?$|^(CancelAfter|orTimeout|completeOnTimeout)$`)

func (r *bracesProtection) call(f *gone.Function, n *ts.Node) {
	text := r.called(n)
	name := lastName(text)
	if name == "" {
		return
	}
	if r.test {
		switch {
		case r.checks.MatchString(text):
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		case bracesChecks.MatchString(name):
			f.Helpers++
		}
		return
	}
	if strings.HasPrefix(text, "new ") {
		if args, _ := r.arguments(n); text == "new CancellationTokenSource" && len(args) > 0 {
			r.add(f, gone.Thing{Kind: gone.Limit, Text: "CancellationTokenSource"}, n)
		}
		if r.begins.MatchString(text) {
			r.add(f, gone.Thing{Kind: gone.Lock, Text: "a transaction", Verb: "run in"}, n)
		}
		return
	}
	r.add(f, gone.Thing{Kind: gone.Plain, Text: text}, n)
	short := text
	if strings.Contains(text, "()") { // what comes before is another matter
		short = name
	}
	switch {
	case r.refuses.MatchString(name) && r.receiver(n) != nil:
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
		r.check(f, r.receiver(n), text+"()", n)
	case r.locks.MatchString(text):
		on := strings.TrimSuffix(text, "."+name)
		if args, _ := r.arguments(n); on == "Monitor" && len(args) > 0 {
			on = r.madeOf(args[0])
		}
		r.add(f, gone.Thing{Kind: gone.Lock, Text: "a lock on " + on, Verb: "hold"}, n)
	case r.begins.MatchString(text):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: "a transaction", Verb: "run in"}, n)
	case bracesLimit.MatchString(name):
		r.add(f, gone.Thing{Kind: gone.Limit, Text: name}, n)
	case r.ignores[name]:
	case r.protects.MatchString(name), r.asserts.MatchString(text):
		r.add(f, gone.Thing{Kind: gone.Call, Text: short}, n)
	}
}

// tidies are names of calls that give something back or put it in order.
var tidies = regexp.MustCompile(`(?i)close|release|unlock|dispose|shutdown|stop|delete|remove|clear|reset|end$|finish|restore|cancel|disconnect|rollback|commit|destroy|free|return|clean|pop|leave|exit|detach|unregister|decrement|countDown|^set(AutoCommit|ContextClassLoader|Interrupts)$`)

func (r *bracesProtection) try(f *gone.Function, n *ts.Node) {
	if r.test {
		return
	}
	catches, keeps := 0, false
	for _, c := range named(n) {
		switch r.kind(c) {
		case "catch_clause":
			catches++
			// One that only throws another error has not kept anything from the caller.
			list := r.steps(r.field(c, "body"))
			keeps = keeps || len(list) == 0 || r.kind(list[len(list)-1]) != "throw_statement"
		case "finally_clause":
			for _, call := range r.callsIn(c) {
				if on := r.receiver(call); on != nil && r.firstName(on) != "" && tidies.MatchString(lastName(r.called(call))) {
					r.add(f, gone.Thing{Kind: gone.Cleanup, Text: r.called(call), Root: r.firstName(on)}, call)
				}
			}
		}
	}
	calls := r.callsIn(r.field(n, "body"))
	if catches > 0 && keeps && len(calls) > 0 {
		root := lastName(strings.TrimPrefix(r.called(calls[0]), "new "))
		r.add(f, gone.Thing{Kind: gone.Rescue, Text: "does not catch errors", Root: root}, n)
	}
}

var bracesFail = regexp.MustCompile(`(?i)err|fail|abort|reject|forbid|denied|unauthori[sz]ed|notfound|not_found|badrequest|bad_request|conflict|unprocessable|invalid|^problem$|^challenge$`)

// failing reports whether code says that something is wrong.
func (v *view) failing(n *ts.Node) bool {
	switch v.kind(n) {
	case "identifier", "type_identifier":
		if bracesFail.MatchString(v.text(n)) {
			return true
		}
	case "decimal_integer_literal", "integer_literal":
		return badStatus.MatchString(v.text(n))
	}
	return slices.ContainsFunc(named(n), v.failing)
}

// fails reports whether a block leaves the function and says that something is wrong.
func (r *bracesProtection) fails(list []*ts.Node, cond *ts.Node) bool {
	if len(list) == 0 {
		return false
	}
	switch last := list[len(list)-1]; r.kind(last) {
	case "throw_statement":
		return true
	case "expression_statement":
		calls := r.callsIn(last)
		return len(calls) > 0 && r.quits[r.called(calls[0])]
	case "return_statement":
		if values := named(last); len(values) > 0 && r.kind(values[0]) != "null_literal" {
			return r.text(values[0]) == "false" || r.failing(values[0])
		}
		if len(list) == 1 {
			return r.asksNothing(cond)
		}
		return slices.ContainsFunc(list[:len(list)-1], r.failing)
	}
	return false
}

var isNothing = regexp.MustCompile(`==\s*null$|^null\s*==|\bis null$|^(string|String)\.IsNullOr(Empty|WhiteSpace)\([^()]*\)$`)

// asksNothing reports whether a condition asks for a missing value: "x == null".
func (r *bracesProtection) asksNothing(cond *ts.Node) bool {
	text := r.short(cond)
	return isNothing.MatchString(text) && !strings.Contains(text, "&&") && !strings.Contains(text, "||")
}

// check notes a condition after which the function ends with an error.
func (r *bracesProtection) check(f *gone.Function, cond *ts.Node, text string, at *ts.Node) {
	if cond == nil || r.test {
		return
	}
	var names []string
	root := ""
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if kind := r.kind(n); kind == "identifier" {
			if name := r.text(n); !errorName.MatchString(name) {
				names = append(names, name)
				if root == "" {
					root = name
				}
			}
			return
		} else if kind == "type_identifier" || kind == "predefined_type" {
			return
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(cond)
	// What several things have in common tells nothing: the variable, where there is more.
	if len(names) > 1 {
		names = slices.DeleteFunc(names, func(n string) bool { return n == root })
	}
	if len(names) == 0 {
		names = []string{root}
	}
	if root != "" {
		r.add(f, gone.Thing{Kind: gone.Check, Text: text, Root: root, Names: names}, at)
	}
}
