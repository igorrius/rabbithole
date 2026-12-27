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

// Places in Rust that a reviewer easily overlooks, as far as the syntax tells for certain.
// What the compiler warns of by itself is mostly left to it.

type rustMarks struct {
	marks
	src     string
	fixture bool // code that shows something, or runs while the program is built
	names   rustNames
	shared  map[string]bool // types threads may share by unsafe code
}

var rustFixture = regexp.MustCompile(`(^|/)(examples|benches|fixtures|migrations|xtask)/|(^|/)(build|tests?_\w+)\.rs$|_test_utils/`)

func marksRust(v *view, path string) []Finding {
	if v.generated() {
		return nil
	}
	r := &rustMarks{marks: marks{view: v, test: lang.IsTest(path), comments: map[int]bool{}}, src: string(v.src), fixture: rustFixture.MatchString(path), names: (&facter{view: v}).rustNames(), shared: map[string]bool{}}
	r.readComments(v.root, noSilencer, func(string) string { return "" })
	r.walk(v.root)
	for _, text := range []string{rustUnsafe, rustAnyPanic} { // so often in one file it is a habit
		if other := slices.DeleteFunc(slices.Clone(r.out), func(f Finding) bool { return f.Text == text }); len(r.out)-len(other) >= habit {
			r.out = other
		}
	}
	return r.out
}

const (
	rustUnsafe   = "Nothing says why this unsafe code is sound: the compiler does not check it, and a // SAFETY: comment is the place to say so"
	rustAnyPanic = "Any panic passes this check, also one of the test itself: expected = \"…\" names the right one"
)

func (r *rustMarks) walk(n *ts.Node) {
	var lead []*ts.Node
	for _, c := range named(n) {
		kind := r.kind(c)
		if isComment(kind) {
			continue
		}
		if kind == "attribute_item" || kind == "inner_attribute_item" {
			r.silenced(c)
			if kind == "attribute_item" {
				lead = append(lead, c)
			}
			continue
		}
		was := r.test
		r.test = was || r.rustTested(lead)
		r.look(c, lead)
		r.walk(c)
		r.test, lead = was, nil
	}
	if r.kind(n) == "block" {
		r.unreachable(n)
	}
}

// rustTested reports whether attributes make what is below them a part of the tests.
func (v *view) rustTested(lead []*ts.Node) bool {
	return v.g.test(v, lead) || slices.ContainsFunc(lead, func(n *ts.Node) bool { return rustTest.MatchString(v.text(n)) })
}

func (r *rustMarks) look(n *ts.Node, lead []*ts.Node) {
	kind := r.kind(n)
	if r.test {
		switch kind {
		case "function_item":
			if slices.ContainsFunc(lead, func(a *ts.Node) bool { return rustTest.MatchString(r.text(a)) }) {
				r.testCase(n, lead)
			}
		case "macro_invocation":
			if r.rustCalled(n) == "matches!" && r.kind(n.Parent()) == "expression_statement" {
				r.add(codeindex.TestsKind.ID, "matches!() alone checks nothing: assert!(matches!(…)) does", n)
			}
		}
		return
	}
	switch kind {
	case "match_arm":
		if up := n.Parent().Parent(); up != nil {
			r.caught(n, r.field(n, "pattern"), r.field(n, "value"), r.field(up, "value"))
		}
	case "if_expression":
		if cond := r.field(n, "condition"); cond != nil && r.kind(cond) == "let_condition" && r.field(n, "alternative") == nil {
			r.caught(n, r.field(cond, "pattern"), r.field(n, "consequence"), r.field(cond, "value"))
		}
		r.conditions(n)
	case "let_declaration":
		value := r.field(n, "value")
		if value == nil {
			return
		}
		if r.rustDrops(n) {
			r.dropped(n, value)
		}
		r.named(r.field(n, "pattern"), value)
		r.guarded(n, value)
	case "const_item", "static_item":
		r.named(r.field(n, "name"), r.field(n, "value"))
		if kind == "static_item" && r.kind(n.Parent().Parent()) != "foreign_mod_item" && slices.ContainsFunc(named(n), func(c *ts.Node) bool { return r.kind(c) == "mutable_specifier" }) && !r.explained(n) {
			r.add(codeindex.ConcurrencyKind.ID, "Every thread may change "+r.text(r.field(n, "name"))+" at once: an atomic, a Mutex or a OnceLock does not have that problem", n)
		}
	case "field_initializer":
		r.named(cmpNode(r.field(n, "field"), r.field(n, "name")), r.field(n, "value"))
	case "impl_item":
		if t := r.field(n, "trait"); t != nil && strings.HasPrefix(r.text(n), "unsafe") && !r.told(n) {
			of := r.short(r.field(n, "type"))
			if name := r.text(t); (name == "Send" || name == "Sync") && !r.shared[of] { // both are one decision
				r.shared[of] = true
				r.add(codeindex.ConcurrencyKind.ID, "Nothing says why threads may share "+of+": the compiler has refused it, and unsafe impl "+name+" overrules that", n)
			}
		}
	case "unsafe_block":
		if !r.told(n) {
			r.add(codeindex.ErrorsKind.ID, rustUnsafe, n)
		}
	case "string_literal", "raw_string_literal":
		if s, _ := r.rustLiteral(n); !r.fixture {
			if found := hardcoded.Value(s); found != "" {
				r.add(codeindex.HardcodedKind.ID, found, n)
			}
		}
	case "macro_invocation":
		r.macro(n)
	case "call_expression":
		r.call(n)
	}
}

// told reports whether a comment stands at a node or above the statement it is in.
func (r *rustMarks) told(n *ts.Node) bool {
	for p := n; p != nil; p = p.Parent() {
		if r.explained(p) && same(p, n) || r.comments[firstRow(p)-1] {
			return true
		}
		if up := p.Parent(); up == nil || r.kind(up) == "block" || r.kind(up) == "declaration_list" || r.kind(up) == "match_block" {
			return false
		}
	}
	return false
}

// rustDrops reports whether a declaration is "let _ = …", which only throws a value away.
func (v *view) rustDrops(n *ts.Node) bool {
	p := v.field(n, "pattern")
	return v.kind(n) == "let_declaration" && p != nil && v.text(p) == "_"
}

// rustFunction is what a call calls, without the types it is given.
func (v *view) rustFunction(call *ts.Node) *ts.Node {
	fn := v.field(call, "function")
	if fn != nil && v.kind(fn) == "generic_function" {
		fn = v.field(fn, "function")
	}
	return fn
}

// rustCalled is the name of what is called: "send" of a.b(c).send(), "File::open" and "dbg!".
func (v *view) rustCalled(n *ts.Node) string {
	if v.kind(n) == "macro_invocation" {
		return v.text(v.field(n, "macro")) + "!"
	}
	fn := v.rustFunction(n)
	if fn == nil {
		return ""
	}
	if f := v.field(fn, "field"); f != nil {
		return v.text(f)
	}
	return v.text(fn)
}

func rustLast(name string) string { return name[strings.LastIndexByte(name, ':')+1:] }

// rustOn is the value a method is called of, or nil.
func (v *view) rustOn(call *ts.Node) *ts.Node {
	if fn := v.rustFunction(call); fn != nil && v.kind(fn) == "field_expression" {
		return v.field(fn, "value")
	}
	return nil
}

func (v *view) rustArgs(call *ts.Node) []*ts.Node {
	return slices.DeleteFunc(named(v.field(call, "arguments")), func(c *ts.Node) bool { return isComment(v.kind(c)) || v.kind(c) == "attribute_item" })
}

// rustSteps are the calls of a chain, the last one first: send, get and new of
// Client::new().get(url).send().await?.
func (v *view) rustSteps(n *ts.Node) []*ts.Node {
	var out []*ts.Node
	for n != nil {
		switch v.kind(n) {
		case "call_expression":
			out = append(out, n)
			n = v.rustOn(n)
		case "field_expression":
			n = v.field(n, "value")
		case "try_expression", "await_expression", "parenthesized_expression", "reference_expression", "unary_expression":
			list := named(n)
			if len(list) == 0 {
				return out
			}
			n = list[len(list)-1]
		default:
			return out
		}
	}
	return out
}

// rustStatements are those of a block, or the expression that stands instead of one.
func (v *view) rustStatements(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	if v.kind(n) != "block" {
		return []*ts.Node{n}
	}
	var out []*ts.Node
	for _, c := range named(n) {
		if isComment(v.kind(c)) {
			continue
		}
		if list := named(c); v.kind(c) == "expression_statement" && len(list) > 0 {
			c = list[0]
		}
		out = append(out, c)
	}
	return out
}

// rustAround is the function, the closure or the async block a node is in, or nil.
func (v *view) rustAround(n *ts.Node) *ts.Node {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if rustOwn[v.kind(p)] {
			return p
		}
	}
	return nil
}

// rustOwn are nodes whose code runs on its own.
var rustOwn = of("function_item", "closure_expression", "async_block")

func (v *view) rustAsync(fn *ts.Node) bool {
	return slices.ContainsFunc(named(fn), func(c *ts.Node) bool {
		return v.kind(c) == "function_modifiers" && strings.Contains(v.text(c), "async")
	}) || v.kind(fn) != "function_item" && strings.HasPrefix(v.text(fn), "async")
}

// rustHas reports whether code has a node of a kind that runs with it.
func (v *view) rustHas(n *ts.Node, kinds ...string) bool {
	return slices.ContainsFunc(named(n), func(c *ts.Node) bool {
		kind := v.kind(c)
		return slices.Contains(kinds, kind) || !rustOwn[kind] && v.rustHas(c, kinds...)
	})
}

// rustLiteral is the text of a string, also of "x".to_string() and String::from("x").
func (v *view) rustLiteral(n *ts.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	switch v.kind(n) {
	case "string_literal", "raw_string_literal":
		return (&facter{view: v}).rustString(n)
	case "reference_expression":
		if list := named(n); len(list) == 1 {
			return v.rustLiteral(list[0])
		}
	case "call_expression":
		switch name, args := v.rustCalled(n), v.rustArgs(n); {
		case name == "to_string" || name == "to_owned" || name == "into":
			return v.rustLiteral(v.rustOn(n))
		case (rustLast(name) == "from" || rustLast(name) == "new" || name == "Some") && len(args) == 1:
			return v.rustLiteral(args[0])
		}
	case "closure_expression":
		return v.rustLiteral(v.field(n, "body"))
	}
	return "", false
}

// full is what a call calls with the module it is imported from.
func (r *rustMarks) full(call *ts.Node) string {
	fn := r.rustFunction(call)
	if fn == nil || r.kind(fn) == "field_expression" {
		return ""
	}
	f := r.names.resolve(r.text(fn), nil)
	if f.Pkg == "" {
		return f.Name
	}
	return f.Pkg + "::" + f.Name
}

var (
	// rustHarmless are calls where a failure needs no word, as at the end of something,
	// and those that fail when nobody listens any more.
	rustHarmless = regexp.MustCompile(`^(close\w*|cancel|kill\w*|abort|shutdown|stop|flush|remove_\w+|unlink|disconnect|rollback|join|send|try_send|blocking_send|send_timeout|recv|try_recv|notify\w*|set|try_init|init|set_\w+|unsubscribe|unlock|release|wait|changed|execute|queue|writeln!|write!|print)$`)
	// rustReads are calls whose failure means only that a value is none.
	rustReads = regexp.MustCompile(`^(parse\w*|from_str\w*|from_utf8\w*|try_from|try_into|var|var_os|to_str|into_string|strip_prefix|binary_search\w*|decode|metadata|symlink_metadata|canonicalize|elapsed|duration_since|current_dir|try_lock|try_borrow\w*|downcast\w*|compare_exchange\w*|fetch_update|get|find|lookup\w*|current_exe|hostname|modified|parse_from\w*|try_acquire\w*)$`)
	// rustGood are results that say that all went well.
	rustGood = of("Ok(())", "Ok(None)", "Ok(vec![])", "Ok(Vec::new())", "Ok(Default::default())", "Ok(String::new())", "Ok(HashMap::new())", "Ok(0)", "Ok(false)", "Ok(true)", "Vec::new()", "vec![]", "Default::default()", "String::new()", "HashMap::new()", "vec!()")
	// rustMatters are calls after which something has to be there.
	rustMatters = regexp.MustCompile(`^(commit|write_all|sync_all|sync_data|persist|rename|create_dir_all|publish|enqueue)$`)
	// rustLastWords are written for people, and there is no better place to say that it failed.
	rustLastWords = regexp.MustCompile(`\b(stdout|stderr)\b`)
	rustSaves     = regexp.MustCompile(`^(execute|save|insert|update|upsert|store|create)(_\w+)?$`)
	rustFetches   = regexp.MustCompile(`^(fetch_all|fetch_one|fetch_optional|execute|json|query|query_one|query_as|load|get_results?|send)$`)
	rustEmpty     = of("None", "vec![]", "Vec::new()", "0", "false", "String::new()", "Default::default()")
	// rustFails are calls that depend on the world around the program.
	rustFails = regexp.MustCompile(`(^|::)(File::(open|create)|read_to_string|connect|bind|from_reader|create_dir_all|read_dir)$|^(fs|std::fs|tokio::fs)::\w+$`)
)

// excused reports whether it needs no word when a call fails.
func (r *rustMarks) excused(tried *ts.Node) bool {
	steps := r.rustSteps(tried)
	if len(steps) == 0 {
		return true // it is not known what may fail
	}
	name := rustLast(r.rustCalled(steps[0]))
	return rustHarmless.MatchString(name) || rustReads.MatchString(name)
}

// caught looks at the code for an error that tells nobody.
func (r *rustMarks) caught(at, pattern, body, tried *ts.Node) {
	if pattern == nil || body == nil || tried == nil {
		return
	}
	if r.kind(pattern) == "match_pattern" {
		if r.field(pattern, "condition") != nil {
			return
		}
		list := named(pattern)
		if len(list) != 1 {
			return
		}
		pattern = list[0]
	}
	of, isErr := strings.CutPrefix(r.text(pattern), "Err(")
	of = strings.TrimSuffix(of, ")")
	if !isErr || !rustAnyName.MatchString(of) || r.explained(at) || r.excused(tried) {
		return
	}
	list := r.rustStatements(body)
	if len(list) == 0 || len(list) == 1 && r.kind(list[0]) == "unit_expression" {
		r.add(codeindex.ErrorsKind.ID, "The error is caught and forgotten: nobody learns that something went wrong", at)
		return
	}
	if len(list) != 1 {
		return
	}
	last := list[0]
	switch kind := r.kind(last); kind {
	case "continue_expression":
		r.add(codeindex.ErrorsKind.ID, "A failed step is skipped without a trace", last)
		return
	case "return_expression":
		value := named(last)
		if len(value) == 0 {
			r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller cannot tell that something went wrong", last)
			return
		}
		last = value[0]
	}
	if result := strings.Join(strings.Fields(r.text(last)), ""); rustGood[result] {
		r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller gets "+result+", as if all went well", last)
	}
}

var rustAnyName = regexp.MustCompile(`^(_|_?[a-z]\w*)$`)

// dropped looks at a result that is thrown away on purpose, although something has to be
// there after the call.
func (r *rustMarks) dropped(at, value *ts.Node) {
	steps := r.rustSteps(value)
	if len(steps) == 0 || rustLastWords.MatchString(r.text(value)) || r.told(at) || r.kind(value) == "try_expression" {
		return
	}
	name := rustLast(r.rustCalled(steps[0]))
	if rustMatters.MatchString(name) || r.kind(value) == "await_expression" && rustSaves.MatchString(name) {
		r.add(codeindex.ErrorsKind.ID, "Nobody learns when "+name+"() fails: its error is thrown away here", at)
	}
}

func (r *rustMarks) call(n *ts.Node) {
	name, args, on := r.rustCalled(n), r.rustArgs(n), r.rustOn(n)
	full := r.full(n)
	alone := r.kind(n.Parent()) == "expression_statement"
	switch {
	case on != nil && name == "ok" && alone:
		r.dropped(n, on)
	case on != nil && (name == "unwrap_or_default" || name == "unwrap_or" && len(args) == 1 && rustEmpty[r.text(args[0])]) && r.kind(on) == "await_expression":
		if steps := r.rustSteps(on); len(steps) > 0 && rustFetches.MatchString(rustLast(r.rustCalled(steps[0]))) && !r.told(n) {
			r.add(codeindex.ErrorsKind.ID, "When "+rustLast(r.rustCalled(steps[0]))+"() fails, this goes on with an empty value, as if there were nothing", n)
		}
	case on != nil && name == "map_err" && len(args) == 1 && r.kind(args[0]) == "closure_expression":
		if p := r.field(args[0], "parameters"); p != nil && r.text(p) == "|_|" && rustNewError.MatchString(r.text(r.field(args[0], "body"))) && !r.excused(on) && !r.told(n) {
			r.add(codeindex.ErrorsKind.ID, "The new error does not say what caused it: the one that was caught is lost", args[0])
		}
	case on != nil && name == "unwrap" && !r.fixture:
		r.panics(n, on)
	case rustLast(name) == "spawn" && alone && len(args) == 1 && r.kind(args[0]) == "async_block" && !r.told(n):
		if r.rustHas(args[0], "try_expression") {
			r.add(codeindex.ErrorsKind.ID, "What goes wrong in this task is lost: ? ends it, and nothing looks at its result", n)
		}
	case full == "std::thread::sleep" || strings.HasPrefix(full, "reqwest::blocking::") || name == "block_on":
		if fn := r.rustAround(n); fn != nil && r.rustAsync(fn) && !r.told(n) {
			r.add(codeindex.ConcurrencyKind.ID, name+" keeps a thread of the runtime waiting, and every other task on it: this function is async", n)
		}
	case name == "open" && on != nil:
		r.opens(n, on)
	case (full == "reqwest::Client::new" || full == "reqwest::Client::builder" || full == "reqwest::get" || full == "reqwest::ClientBuilder::new") && !strings.Contains(r.src, "timeout") && !r.fixture && !r.told(n):
		r.add(codeindex.ResourcesKind.ID, "This has no time limit: without timeout() a request may wait forever", n)
	case on != nil && (name == "unwrap_or" || name == "unwrap_or_else") && len(args) == 1:
		if steps := r.rustSteps(on); len(steps) == 1 && rustLast(r.rustCalled(steps[0])) == "var" {
			if key := r.rustArgs(steps[0]); len(key) == 1 {
				r.named(key[0], args[0])
			}
		}
	}
	if len(args) > 0 && !r.fixture && (on != nil && rustRequests[name] || strings.HasPrefix(full, "reqwest::") && rustRequests[rustLast(name)] || rustLast(name) == "parse" && strings.HasSuffix(name, "Url::parse")) {
		at := 0
		if name == "request" && len(args) > 1 {
			at = 1
		}
		if s, _ := r.rustLiteral(args[at]); !r.told(n) {
			if found := hardcoded.Address(s); found != "" {
				r.add(codeindex.HardcodedKind.ID, found, args[at])
			}
		}
	}
}

var (
	rustRequests = of("get", "post", "put", "patch", "delete", "head", "request")
	rustNewError = regexp.MustCompile(`\b(anyhow|eyre|format)!|\bError::(new|other)\(`)
)

// panics finds an unwrap of something that fails in the best of programs, in a function
// that could hand on the error.
func (r *rustMarks) panics(n, on *ts.Node) {
	fn := r.rustAround(n)
	if fn == nil || r.kind(fn) != "function_item" || r.text(r.field(fn, "name")) == "main" || r.told(n) {
		return
	}
	if t := r.field(fn, "return_type"); t == nil || !strings.Contains(r.text(t), "Result") {
		return
	}
	waits := r.kind(on) == "await_expression"
	if waits {
		if list := named(on); len(list) > 0 {
			on = list[0]
		}
	}
	if r.kind(on) != "call_expression" {
		return
	}
	name := r.rustCalled(on)
	toChannel := name == "send" && len(r.rustArgs(on)) > 0
	if waits && !toChannel && !rustNeverFails.MatchString(rustLast(name)) || rustFails.MatchString(name) {
		r.add(codeindex.ErrorsKind.ID, "This panics when "+rustLast(name)+"() fails, although the function can hand an error to its caller: ? does that", n)
	}
}

// rustNeverFails are calls whose errors come only from a panic somewhere else.
var rustNeverFails = regexp.MustCompile(`^(lock|read|write|acquire\w*|join|spawn\w*|recv|changed|run_until|wait)$`)

// opens finds a file that is written from its start and keeps the rest of what it had.
func (r *rustMarks) opens(n, on *ts.Node) {
	has := map[string]bool{}
	steps := r.rustSteps(on)
	for _, s := range steps {
		has[rustLast(r.rustCalled(s))] = true
	}
	if len(steps) == 0 || !strings.HasSuffix(r.rustCalled(steps[len(steps)-1]), "OpenOptions::new") || r.told(n) {
		return
	}
	if has["write"] && has["create"] && !has["truncate"] && !has["append"] && !has["create_new"] && !has["read"] {
		r.add(codeindex.ErrorsKind.ID, "If the file is there already, the end of what it had stays: truncate(true) or append(true) says what should happen", n)
	}
}

func (r *rustMarks) macro(n *ts.Node) {
	if r.explained(n) || r.fixture {
		return
	}
	switch rustLast(r.rustCalled(n)) {
	case "dbg!":
		r.add(codeindex.UnusedKind.ID, "dbg!() is left over from a search for a mistake: it writes to the output of the program", n)
	case "todo!":
		r.add(codeindex.ErrorsKind.ID, "This is not written yet: the program panics when it gets here", n)
	}
}

// rustQuiet are warnings that tell of mistakes in the running program.
var rustQuiet = regexp.MustCompile(`\b(unused_must_use|static_mut_refs|invalid_value|unconditional_recursion|clippy::await_holding_(lock|refcell_ref)|clippy::let_underscore_(future|lock)|clippy::unused_io_amount)\b`)

func (r *rustMarks) silenced(n *ts.Node) {
	text := r.text(n)
	if m := rustQuiet.FindString(text); m != "" && !r.test && strings.Contains(text, "allow(") && !strings.Contains(text, "reason") && !r.explained(n) {
		r.add(codeindex.ErrorsKind.ID, "#[allow("+m+")] keeps the compiler from telling about mistakes here, and nothing says why", n)
	}
}

// guarded finds a lock of a thread that is still held while an async function waits.
func (r *rustMarks) guarded(n, value *ts.Node) {
	pattern := r.field(n, "pattern")
	fn := r.rustAround(n)
	if pattern == nil || r.kind(pattern) != "identifier" || fn == nil || !r.rustAsync(fn) || r.kind(value) != "call_expression" || r.told(n) {
		return
	}
	lock := r.rustOn(value)
	if name := r.rustCalled(value); name != "unwrap" && name != "expect" || lock == nil || r.kind(lock) != "call_expression" || len(r.rustArgs(lock)) > 0 || r.rustOn(lock) == nil {
		return
	}
	if name := r.rustCalled(lock); name != "lock" && name != "read" && name != "write" {
		return
	}
	name := r.text(pattern)
	after := false
	for _, s := range named(n.Parent()) {
		switch {
		case same(s, n):
			after = true
		case !after:
		case regexp.MustCompile(`\bdrop\(\s*` + name + `\s*\)`).MatchString(r.text(s)):
			return
		case r.kind(s) == "await_expression" || r.rustHas(s, "await_expression"):
			r.add(codeindex.ConcurrencyKind.ID, name+" keeps the lock while this function waits: a task on the same thread that wants it too stops everything", n)
			return
		}
	}
}

// named looks at the value something with a name gets.
func (r *rustMarks) named(name, value *ts.Node) {
	if name == nil || value == nil || r.fixture {
		return
	}
	called, isString := r.rustLiteral(name)
	if !isString {
		called = r.text(name)
	}
	if s, whole := r.rustLiteral(value); whole && !r.explained(value) {
		if found := hardcoded.Named(called, s); found != "" {
			r.add(codeindex.HardcodedKind.ID, found, value)
		}
	}
}

// conditions finds one that is always the same, or was asked before in "else if".
func (r *rustMarks) conditions(n *ts.Node) {
	if p := n.Parent(); r.kind(p) == "else_clause" {
		return // it is looked at with the first one
	}
	asked := map[string]bool{}
	for n != nil && r.kind(n) == "if_expression" {
		cond := r.inner(r.field(n, "condition"))
		if cond == nil {
			return
		}
		text := r.text(cond)
		switch {
		case r.kind(cond) == "boolean_literal":
			if !r.explained(n) {
				r.add(codeindex.UnusedKind.ID, "This condition is always "+text, n)
			}
		case r.kind(cond) == "call_expression" || r.rustHas(cond, "call_expression", "macro_invocation"): // it may answer differently
		case asked[text]:
			r.add(codeindex.UnusedKind.ID, "This condition was asked already, so this branch never runs", n)
		}
		asked[text] = true
		next := r.field(n, "alternative")
		n = nil
		if list := named(next); len(list) > 0 {
			n = list[len(list)-1]
		}
	}
}

// unreachable finds a statement after one that always leaves.
func (r *rustMarks) unreachable(n *ts.Node) {
	if r.test {
		return
	}
	left := false
	for _, s := range named(n) {
		kind := r.kind(s)
		switch {
		case isComment(kind):
			continue
		case kind == "attribute_item":
			return // only some builds have what is below
		case strings.HasSuffix(kind, "_item"), kind == "use_declaration":
			continue
		case left:
			if !r.explained(s) {
				r.add(codeindex.UnusedKind.ID, "This code never runs: the line before it always leaves", s)
			}
			return
		}
		if list := named(s); kind == "expression_statement" && len(list) > 0 {
			switch r.kind(list[0]) {
			case "return_expression", "break_expression", "continue_expression":
				left = true
			}
		}
	}
}

var (
	rustChecks  = regexp.MustCompile(`(?i)assert|expect|unwrap|check|verif|should|ensure|snapshot|panic|unreachable|prop_|compile_fail|^pass$|fail|validate|compare|matches_|round_?trip|^_?test|run_test|quickcheck|proptest|roundtrip`)
	rustNoError = regexp.MustCompile(`(?i)smoke|crash|compil|(no|not|dont|doesnt|without|never)_(\w+_)?(panic|fail|error|break|warn|overflow|deadlock)|no_?op|does_nothing|is_(send|sync)|(works|parses|loads|runs|starts|builds)$|succeeds`)
)

func (r *rustMarks) testCase(fn *ts.Node, lead []*ts.Node) {
	name := r.text(r.field(fn, "name"))
	for p := fn.Parent(); p != nil; p = p.Parent() {
		if id := r.field(p, "name"); r.kind(p) == "mod_item" && id != nil {
			name = r.text(id) + "." + name
		}
	}
	for _, a := range lead {
		switch text := strings.Join(strings.Fields(r.text(a)), ""); {
		case text == "#[ignore]":
			if !r.explained(a) {
				r.add(codeindex.TestsKind.ID, name+" is always skipped, and nothing says why", a)
			}
			return
		case strings.HasPrefix(text, "#[ignore"):
			return
		case text == "#[should_panic]":
			if !r.explained(a) {
				r.add(codeindex.TestsKind.ID, rustAnyPanic, a)
			}
			return
		case strings.HasPrefix(text, "#[should_panic"):
			return
		}
	}
	body := r.field(fn, "body")
	if len(r.rustStatements(body)) == 0 || rustNoError.MatchString(name) || r.rustHas(body, "try_expression") {
		return
	}
	checks := false
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch r.kind(n) {
		case "macro_invocation":
			called := r.rustCalled(n)
			checks = checks || rustChecks.MatchString(called) && strings.Join(strings.Fields(r.text(n)), "") != "assert!(true)" ||
				called == "matches!" // it has a marker of its own
		case "call_expression":
			checks = checks || rustChecks.MatchString(rustLast(r.rustCalled(n)))
		case "token_tree": // code within a macro
			for _, c := range r.macroCalls(n) {
				checks = checks || rustChecks.MatchString(r.text(c))
			}
		case "try_expression":
			checks = true
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(body)
	if !checks {
		r.out = append(r.out, Finding{Kind: codeindex.TestsKind.ID, Line: firstRow(r.field(fn, "name")) + 1, Text: name + " checks nothing: only a panic can make it fail", Helped: true})
	}
}
