package syntax

import (
	"regexp"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/hardcoded"
	"github.com/igorrius/rabbithole/internal/lang"
)

// Places in Python that a reviewer easily overlooks, as far as the syntax tells for certain.

type pyMarks struct {
	marks
	src     string
	fixture bool // the file makes data for trying things out
	imports map[string]entries.Func
}

var (
	pySilenced = regexp.MustCompile(`^#\s*((?:type|pyright|ty|pyre|mypy)\s*:\s*ignore(?:-errors)?)\s*$`)
	pyFixture  = regexp.MustCompile(`(?i)(^|/)(seeds|fixtures|factories|migrations|examples?|docs)/`)
	pyImport   = regexp.MustCompile(`^\s*(import|from)\s`)
)

func marksPY(v *view, path string) []Finding {
	if v.generated() || strings.HasSuffix(path, ".pyi") {
		return nil
	}
	r := &pyMarks{marks: marks{view: v, test: lang.IsTest(path), comments: map[int]bool{}}, src: string(v.src), fixture: pyFixture.MatchString(path), imports: v.imports()}
	r.readComments(v.root, pySilenced, func(what string) string {
		return "# " + what + " hides every mistake of types here, and nothing says which one or why"
	})
	lines := strings.Split(r.src, "\n")
	const habit = 5 // so many in a file are the way of the project
	r.out = slices.DeleteFunc(r.out, func(f Finding) bool {
		return pyImport.MatchString(lines[f.Line-1]) // most often the library has no types
	})
	if len(r.out) >= habit {
		r.out = nil
	}
	r.walk(v.root)
	return r.out
}

func (r *pyMarks) walk(n *ts.Node) {
	switch kind := r.kind(n); kind {
	case "except_clause":
		if !r.test {
			r.caught(n)
		}
	case "finally_clause":
		r.leavesFinally(r.pyBody(n), false)
	case "raise_statement":
		if list := named(n); len(list) > 0 && (r.text(list[0]) == "NotImplemented" || r.callee(list[0]) == "NotImplemented") {
			r.add(codeindex.ErrorsKind.ID, "NotImplemented is no error, so this fails with a TypeError instead: it should be NotImplementedError", n)
		}
	case "with_item":
		r.suppressed(n)
	case "if_statement":
		r.conditions(n)
	case "module", "block":
		r.unreachable(n)
	case "call":
		r.call(n)
	case "assert_statement":
		if list := named(n); len(list) == 1 && r.kind(list[0]) == "tuple" && len(named(list[0])) > 0 {
			kind := codeindex.UnusedKind.ID
			if r.test {
				kind = codeindex.TestsKind.ID
			}
			r.add(kind, "This assert can never fail: it looks at a tuple, which always counts as true", n)
		}
	case "attribute":
		if name := r.text(r.field(n, "attribute")); r.test && r.statement(n) && strings.HasPrefix(name, "assert") {
			r.add(codeindex.TestsKind.ID, name+" is not called here, so it checks nothing", n)
		}
	case "function_definition":
		r.shared(n)
		if name := r.field(n, "name"); r.test && name != nil && strings.HasPrefix(r.text(name), "test") {
			r.testCase(r.text(name), n)
		}
	case "string":
		if s, _ := r.pyString(n); !r.test && !r.fixture && !r.statement(n) {
			if found := hardcoded.Value(s); found != "" {
				r.add(codeindex.HardcodedKind.ID, found, n)
			}
		}
	case "assignment":
		r.named(r.field(n, "left"), r.field(n, "right"))
		r.opened(n)
	case "keyword_argument", "default_parameter", "typed_default_parameter":
		r.named(r.field(n, "name"), r.field(n, "value"))
		if kind == "keyword_argument" && r.text(r.field(n, "name")) == "base_url" && !r.test {
			r.address(r.field(n, "value"))
		}
	case "pair":
		r.named(r.field(n, "key"), r.field(n, "value"))
	}
	for _, c := range named(n) {
		r.walk(c)
	}
}

// pyBody returns the statements of a clause or a definition, without comments.
func (v *view) pyBody(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	block := cmpNode(v.field(n, "body"), v.field(n, "consequence"))
	if v.kind(n) == "block" {
		block = n
	}
	if block == nil {
		for _, c := range named(n) {
			if v.kind(c) == "block" {
				block = c
			}
		}
	}
	return slices.DeleteFunc(named(block), func(c *ts.Node) bool { return isComment(v.kind(c)) })
}

// pyString is the text of a string up to its first value; whole: it has none.
func (v *view) pyString(n *ts.Node) (s string, whole bool) {
	if n == nil {
		return "", false
	}
	switch v.kind(n) {
	case "string":
		for _, c := range named(n) {
			switch v.kind(c) {
			case "string_content":
				s += v.text(c)
			case "interpolation":
				return s, false
			}
		}
		return s, true
	case "concatenated_string", "parenthesized_expression":
		for _, c := range named(n) {
			part, all := v.pyString(c)
			if s += part; !all {
				return s, false
			}
		}
		return s, true
	}
	return "", false
}

// pyArgs are the values a call is given in order, and those given by name. all: there may
// be more in *args or **kwargs.
func (v *view) pyArgs(n *ts.Node) (args []*ts.Node, byName map[string]*ts.Node, all bool) {
	byName, all = map[string]*ts.Node{}, true
	for _, a := range named(v.field(n, "arguments")) {
		switch kind := v.kind(a); {
		case isComment(kind):
		case kind == "keyword_argument":
			byName[v.text(v.field(a, "name"))] = v.field(a, "value")
		case kind == "list_splat" || kind == "dictionary_splat":
			all = false
		default:
			args = append(args, a)
		}
	}
	return args, byName, all
}

// pyAround is the function a node is in, or nil.
func (v *view) pyAround(n *ts.Node) *ts.Node {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if kind := v.kind(p); kind == "function_definition" || kind == "lambda" {
			return p
		}
	}
	return nil
}

// pyCallsIn lists the calls in some code.
func (v *view) pyCallsIn(nodes ...*ts.Node) []*ts.Node {
	var out []*ts.Node
	for _, n := range nodes {
		if v.kind(n) == "call" {
			out = append(out, n)
		}
		out = append(out, v.pyCallsIn(named(n)...)...)
	}
	return out
}

// has reports whether code has a node of a kind that runs with it.
func (v *view) has(n *ts.Node, kinds ...string) bool {
	return slices.ContainsFunc(named(n), func(c *ts.Node) bool {
		kind := v.kind(c)
		return slices.Contains(kinds, kind) || kind != "function_definition" && kind != "lambda" && kind != "class_definition" && v.has(c, kinds...)
	})
}

// full is the name of what a call calls, with the module it is imported from:
// "requests.get" however the file has imported it.
func (r *pyMarks) full(call *ts.Node) string {
	text, imported := r.fromModule(call)
	if first, rest, member := strings.Cut(text, "."); member && !imported {
		if made := r.made(first, call); made != nil {
			by, _ := r.fromModule(made)
			return by + "()." + rest
		}
	}
	return text
}

func (r *pyMarks) fromModule(call *ts.Node) (name string, imported bool) {
	text := r.callee(call)
	first, rest, member := strings.Cut(text, ".")
	if member {
		rest = "." + rest
	}
	if from, ok := r.imports[first]; ok {
		switch {
		case from.Name != "*":
			return from.Pkg + "." + from.Name + rest, true
		case strings.HasPrefix(from.Pkg, first+"."): // import a.b
			return text, true
		}
		return from.Pkg + rest, true
	}
	return text, false
}

// made is the call that has made a variable, in the same function or for the whole file.
func (r *pyMarks) made(name string, at *ts.Node) *ts.Node {
	var out *ts.Node
	times := 0
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		for _, c := range named(n) {
			switch r.kind(c) {
			case "function_definition", "class_definition", "lambda":
				continue
			case "assignment":
				if left := r.field(c, "left"); left != nil && r.text(left) == name {
					times++
					if right := r.field(c, "right"); right != nil && r.kind(right) == "call" {
						out = right
					}
				}
			}
			walk(c)
		}
	}
	if fn := r.pyAround(at); fn != nil {
		if p := r.field(fn, "parameters"); p != nil && regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).MatchString(r.text(p)) {
			return nil
		}
		walk(fn)
	}
	if times == 0 {
		walk(r.root)
	}
	if times != 1 {
		return nil
	}
	return out
}

var (
	// pyHarmless are calls where a failure needs no word, as at the end of something.
	pyHarmless = regexp.MustCompile(`^(a?close|closing|cancel|terminate|kill|killpg|unlink|remove|rmdir|rmtree|release|disconnect|rollback|shutdown|stop|flush|wait_closed|cleanup|detach|quit|join|chmod|utime|setlocale|set_event_loop_policy|reconfigure|print|exc_info|clear|unsubscribe|unregister|close_all|setproctitle)$`)
	// pyReads are calls whose failure means only that a value is none.
	pyReads = regexp.MustCompile(`^(loads|parse\w*|fromisoformat|strptime|literal_eval|import_module|find_spec|version|getattr|isoformat|decode|b64decode|unquote|urlparse|urlsplit|getpass|getuser|getlogin|get_terminal_size|isatty|fileno|repr|signature|getsource\w*|getfile|getmodule|get_type_hints|UUID|Decimal|stat|getsize|getmtime|gethostname)$`)
	// pyPlain only put a value into another form.
	pyPlain = regexp.MustCompile(`^(int|float|str|bool|bytes|len|list|dict|set|tuple|type|isinstance|issubclass|hasattr|callable|sorted|min|max|sum|abs|round|get|items|keys|values|strip|split|rsplit|splitlines|join|lower|upper|replace|startswith|endswith|format|append|Path|encode)$`)
	// pyAbsent are errors that say only that there is no such thing, or that somebody
	// wants to stop.
	pyAbsent = regexp.MustCompile(`^(KeyError|IndexError|LookupError|AttributeError|NameError|ValueError|TypeError|OverflowError|ArithmeticError|ZeroDivisionError|InvalidOperation|Import\w*|ModuleNotFoundError|EOFError|Stop(Async)?Iteration|GeneratorExit|KeyboardInterrupt|SystemExit|NotImplementedError|File(NotFound|Exists)Error|NotADirectoryError|IsADirectoryError|ProcessLookupError|ChildProcessError|BrokenPipeError|BlockingIOError|InterruptedError|BdbQuit|Connection(Reset|Aborted)Error|Empty|Full|Unicode\w*|binascii|SyntaxError|SkipTest|Skipped)$|(NotFound|NoSuch|NoMatch|NoReverseMatch|DoesNotExist|Missing|NoResult|Cancell?ed|Disconnect|Closed|Timeout|Decode|TimedOut|Expired)\w*$|(NotRegistered|IntegrityError)$`)
	pyEmpty  = of("None", "[]", "{}", "()", `""`, "''", "0", "0.0", "dict()", "list()", "set()", "tuple()", "frozenset()")
)

// pyErrors are the types a clause or suppress() is about; none for a bare except.
func (v *view) pyErrors(n *ts.Node) []string {
	if n == nil {
		return nil
	}
	switch v.kind(n) {
	case "as_pattern":
		if list := named(n); len(list) > 0 {
			return v.pyErrors(list[0])
		}
	case "tuple", "parenthesized_expression", "expression_list":
		var out []string
		for _, c := range named(n) {
			out = append(out, v.pyErrors(c)...)
		}
		return out
	}
	return []string{lastName(v.text(n))}
}

// absent reports whether errors say no more than that something is not there.
func absent(errors []string) bool {
	return len(errors) > 0 && !slices.ContainsFunc(errors, func(e string) bool { return !pyAbsent.MatchString(e) })
}

// excused reports whether it needs no word when some code fails.
func (r *pyMarks) excused(tried []*ts.Node) bool {
	some := false
	for _, c := range r.pyCallsIn(tried...) {
		switch name := lastName(r.callee(c)); {
		case pyHarmless.MatchString(name), pyReads.MatchString(name):
			some = true
		case !pyPlain.MatchString(name):
			return false
		}
	}
	return some || slices.ContainsFunc(tried, func(s *ts.Node) bool { return strings.HasPrefix(r.kind(s), "import_") })
}

// documented reports whether the function around a node says in its comment what happens
// to errors.
func (r *pyMarks) documented(n *ts.Node) bool {
	fn := r.pyAround(n)
	if fn == nil || r.kind(fn) == "lambda" {
		return false
	}
	if list := r.pyBody(fn); len(list) > 0 && r.kind(list[0]) == "string" && aboutErrors.MatchString(r.text(list[0])) {
		return true
	}
	above := fn.PrevSibling()
	return above != nil && isComment(r.kind(above)) && aboutErrors.MatchString(r.text(above))
}

// caught looks at an except clause that tells nobody.
func (r *pyMarks) caught(n *ts.Node) {
	errors, list := r.pyErrors(r.field(n, "value")), r.pyBody(n)
	if r.explained(n) || absent(errors) {
		return
	}
	known := len(r.out)
	if !r.excused(r.pyBody(n.Parent())) && !r.documented(n) && len(list) == 1 {
		switch last := list[0]; r.kind(last) {
		case "pass_statement", "ellipsis":
			r.add(codeindex.ErrorsKind.ID, "The error is caught and forgotten: nobody learns that something went wrong", n)
		case "continue_statement":
			r.add(codeindex.ErrorsKind.ID, "A failed step is skipped without a trace", n)
		case "return_statement":
			value := named(last)
			if len(value) == 0 {
				r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller cannot tell that something went wrong", last)
			} else if result := strings.Join(strings.Fields(r.text(value[0])), ""); pyEmpty[result] {
				r.add(codeindex.ErrorsKind.ID, "The error is lost: the caller gets "+result+", as if all went well", last)
			}
		}
	}
	if len(errors) > 0 || len(r.out) > known || r.has(n, "raise_statement") {
		return
	}
	for _, c := range r.pyCallsIn(list...) {
		if r.ending(c) {
			return
		}
	}
	r.add(codeindex.ErrorsKind.ID, "A bare except catches Ctrl+C and the end of the program too: except Exception does not", n)
}

// pyLeaves are calls that end the program.
var pyLeaves = of("sys.exit", "os._exit", "os.abort", "exit", "quit")

func (r *pyMarks) ending(call *ts.Node) bool {
	return r.kind(call) == "call" && pyLeaves[r.full(call)]
}

// leavesFinally finds what throws an error away that is on its way through finally.
func (r *pyMarks) leavesFinally(list []*ts.Node, loop bool) {
	for _, n := range list {
		word := ""
		switch r.kind(n) {
		case "function_definition", "class_definition", "lambda":
			continue
		case "for_statement", "while_statement":
			r.leavesFinally(named(n), true)
			continue
		case "return_statement":
			word = "return"
		case "break_statement":
			word = "break"
		case "continue_statement":
			word = "continue"
		}
		if word == "return" || word != "" && !loop {
			r.add(codeindex.ErrorsKind.ID, "This "+word+" in finally throws away the error that is on its way", n)
			continue
		}
		r.leavesFinally(named(n), loop)
	}
}

// suppressed finds "with suppress(Exception):", which is an except that tells nobody.
func (r *pyMarks) suppressed(item *ts.Node) {
	call := r.field(item, "value")
	if call == nil || r.kind(call) != "call" || r.full(call) != "contextlib.suppress" || r.test {
		return
	}
	args, _, all := r.pyArgs(call)
	var errors []string
	for _, a := range args {
		errors = append(errors, r.pyErrors(a)...)
	}
	with := item.Parent().Parent()
	if !all || len(errors) == 0 || absent(errors) || r.explained(call) || r.documented(call) || r.excused(r.pyBody(with)) {
		return
	}
	if list := r.pyBody(with); len(list) > 0 && r.comments[firstRow(list[0])-1] {
		return
	}
	r.add(codeindex.ErrorsKind.ID, "The error is caught and forgotten: nobody learns that something went wrong", call)
}

var (
	pyDebuggers = of("breakpoint", "pdb.set_trace", "ipdb.set_trace", "pudb.set_trace", "IPython.embed", "pdb.Pdb().set_trace")
	pyRequests  = regexp.MustCompile(`^requests\.((Session|session)\(\)\.)?(get|post|put|patch|delete|head|options|request)$`)
	pyClient    = regexp.MustCompile(`^(requests|httpx)\.((Session|session|Client|AsyncClient)\(\)\.)?(get|post|put|patch|delete|head|options|request|stream)$`)
	// pyBlocks are calls that keep the whole program waiting.
	pyBlocks = regexp.MustCompile(`^(time\.sleep|urllib\.request\.urlopen|subprocess\.(run|call|check_call|check_output)|os\.system|httpx\.(get|post|put|patch|delete|head|options|request))$`)
	pyLock   = regexp.MustCompile(`(?i)lock|mutex|sem(aphore)?$`)
	pyTasks  = regexp.MustCompile(`^(asyncio\.(create_task|ensure_future)|(self\.)?_?loop\.create_task|asyncio\.get_(running|event)_loop\(\)\.create_task)$`)
)

func (r *pyMarks) call(n *ts.Node) {
	name := r.full(n)
	args, byName, all := r.pyArgs(n)
	if r.test {
		r.testCall(n, args, byName)
		return
	}
	fn := r.pyAround(n)
	switch async := fn != nil && r.async(fn); {
	case pyDebuggers[name] && !r.explained(n):
		r.add(codeindex.UnusedKind.ID, name+"() stops the program for a developer: it looks left over from a search for a mistake", n)
	case pyTasks.MatchString(name) && r.statement(n) && !r.explained(n):
		r.add(codeindex.ConcurrencyKind.ID, "Nothing keeps this task: Python may drop it before it ends, and what it raises is lost", n)
	case name == "asyncio.gather" && byName["return_exceptions"] != nil && r.text(byName["return_exceptions"]) == "True" && r.alone(n) && !r.explained(n):
		r.add(codeindex.ErrorsKind.ID, "With return_exceptions=True gather never fails, and nothing looks at its results: what goes wrong is lost", n)
	case async && (pyBlocks.MatchString(name) || pyRequests.MatchString(name)) && !r.explained(n):
		r.add(codeindex.ConcurrencyKind.ID, r.callee(n)+" stops everything else in the program while it waits: this function is async", n)
	case (pyRequests.MatchString(name) || name == "urllib.request.urlopen" && len(args) < 3 || (name == "smtplib.SMTP" || name == "smtplib.SMTP_SSL") && len(args) > 0) &&
		byName["timeout"] == nil && all && !strings.Contains(r.src, "setdefaulttimeout") && !r.explained(n):
		r.add(codeindex.ResourcesKind.ID, "This has no time limit: without timeout "+r.callee(n)+" may wait forever", n)
	case strings.HasSuffix(name, ".acquire") && r.statement(n):
		r.taken(n, strings.TrimSuffix(r.callee(n), ".acquire"))
	case (name == "os.getenv" || name == "os.environ.get" || name == "os.environ.setdefault") && len(args) == 2:
		r.named(args[0], args[1])
	}
	if pyClient.MatchString(name) {
		at := 0
		if method := lastName(name); method == "request" || method == "stream" {
			at = 1
		}
		if at < len(args) {
			r.address(args[at])
		}
	}
}

func (r *pyMarks) address(n *ts.Node) {
	s, _ := r.pyString(n)
	if found := hardcoded.Address(s); found != "" && !r.fixture && !r.explained(n) {
		r.add(codeindex.HardcodedKind.ID, found, n)
	}
}

// taken finds a lock that stays taken when something fails before it is given back.
func (r *pyMarks) taken(n *ts.Node, lock string) {
	fn := r.pyAround(n)
	if fn == nil || !pyLock.MatchString(lock) || r.explained(n) {
		return
	}
	released := false
	for _, c := range r.pyCallsIn(fn) {
		if r.callee(c) != lock+".release" {
			continue
		}
		released = true
		for p := c.Parent(); p != nil && !same(p, fn); p = p.Parent() {
			if kind := r.kind(p); kind == "finally_clause" || kind == "except_clause" {
				return
			}
		}
	}
	if released {
		r.add(codeindex.ResourcesKind.ID, "If something fails before "+lock+".release(), the lock stays taken: with "+lock+" gives it back in any case", n)
	}
}

// pyReaders are calls that use a file and leave it open.
var pyReaders = of("load", "safe_load", "dump", "safe_dump", "reader", "writer", "DictReader", "DictWriter", "print", "enumerate", "list", "len", "iter", "next", "sorted")

// opened finds a file in a variable that nothing closes and nobody else gets.
func (r *pyMarks) opened(n *ts.Node) {
	left, call := r.field(n, "left"), r.field(n, "right")
	fn := r.pyAround(n)
	if r.test || fn == nil || left == nil || call == nil || r.kind(left) != "identifier" || r.kind(call) != "call" || r.full(call) != "open" || r.explained(n) {
		return
	}
	name := r.text(left)
	closed := false
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		if r.kind(n) == "identifier" && r.text(n) == name {
			p := n.Parent()
			switch r.kind(p) {
			case "attribute":
				if a := r.field(p, "attribute"); same(r.field(p, "object"), n) {
					closed = closed || r.text(a) == "close" || r.kind(p.Parent()) != "call"
				}
			case "for_statement", "for_in_clause", "assignment":
				closed = closed || same(r.field(p, "right"), n) && r.kind(p) == "assignment"
			case "argument_list":
				closed = closed || !pyReaders[lastName(r.callee(p.Parent()))]
			case "keyword_argument":
				closed = closed || !same(r.field(p, "name"), n) && r.text(r.field(p, "name")) != "file"
			default:
				closed = true
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(r.field(fn, "body"))
	if !closed {
		r.add(codeindex.ResourcesKind.ID, name+" is never closed: with open(…) as "+name+" closes it in any case", n)
	}
}

// pyChanges are methods that change a list, a dict or a set.
var pyChanges = of("append", "extend", "insert", "add", "update", "setdefault", "pop", "popitem", "remove", "discard", "clear", "sort", "reverse")

var pyKeeps = regexp.MustCompile(`(?i)cache|memo|seen`)

// shared finds a default value that a function changes: there is one for all its calls.
func (r *pyMarks) shared(fn *ts.Node) {
	for _, p := range named(r.field(fn, "parameters")) {
		name, value := r.field(p, "name"), r.field(p, "value")
		if name == nil || value == nil || r.explained(p) {
			continue
		}
		what := ""
		switch r.kind(value) {
		case "list":
			what = "list"
		case "dictionary":
			what = "dict"
		case "call":
			if c := r.callee(value); (c == "list" || c == "dict" || c == "set") && len(named(r.field(value, "arguments"))) == 0 {
				what = c
			}
		}
		if what == "" {
			continue
		}
		called, changed, replaced := r.text(name), false, false
		if len(named(value)) > 0 && r.kind(value) != "call" || strings.HasPrefix(called, "_") || pyKeeps.MatchString(called) {
			continue // it is there to remember something
		}
		is := func(n *ts.Node) bool { return n != nil && r.kind(n) == "identifier" && r.text(n) == called }
		var walk func(n *ts.Node)
		walk = func(n *ts.Node) {
			switch r.kind(n) {
			case "call":
				if f := r.field(n, "function"); f != nil && r.kind(f) == "attribute" && is(r.field(f, "object")) && pyChanges[r.text(r.field(f, "attribute"))] {
					changed = true
				}
			case "assignment":
				left := r.field(n, "left")
				replaced = replaced || is(left)
				changed = changed || left != nil && r.kind(left) == "subscript" && is(r.field(left, "value"))
			case "augmented_assignment":
				left := r.field(n, "left")
				changed = changed || is(left) || left != nil && r.kind(left) == "subscript" && is(r.field(left, "value"))
			}
			for _, c := range named(n) {
				walk(c)
			}
		}
		walk(r.field(fn, "body"))
		if changed && !replaced {
			r.add(codeindex.ConcurrencyKind.ID, "There is one "+what+" for all calls, and "+r.text(r.field(fn, "name"))+" changes it: the next call finds what this one has left in "+called, p)
		}
	}
}

// named looks at the value something with a name gets.
func (r *pyMarks) named(name, value *ts.Node) {
	if name == nil || value == nil || r.test || r.fixture {
		return
	}
	if r.kind(name) == "subscript" { // config["SECRET_KEY"] = …
		name = r.field(name, "subscript")
	}
	called, isString := r.pyString(name)
	if !isString {
		called = lastName(r.text(name))
	}
	s, whole := r.pyString(value)
	if !whole || r.explained(value) {
		return
	}
	if found := hardcoded.Named(called, s); found != "" {
		r.add(codeindex.HardcodedKind.ID, found, value)
	}
}

// conditions finds one that is always the same, or was asked before in "elif".
func (r *pyMarks) conditions(n *ts.Node) {
	if r.test {
		return
	}
	asked := map[string]bool{}
	for _, p := range append([]*ts.Node{n}, named(n)...) {
		cond := r.inner(r.field(p, "condition"))
		if cond == nil || !same(p, n) && r.kind(p) != "elif_clause" {
			continue
		}
		text := r.text(cond)
		if kind := r.kind(cond); kind == "true" || kind == "false" || kind == "integer" {
			always := "true"
			if text == "False" || text == "0" {
				always = "false"
			}
			body := r.pyBody(p)
			typed := !slices.ContainsFunc(body, func(s *ts.Node) bool { return !strings.HasPrefix(r.kind(s), "import_") })
			if !r.explained(p) && !typed && !r.has(p, "yield") {
				r.add(codeindex.UnusedKind.ID, "This condition is always "+always, p)
			}
			continue
		}
		if r.has(p.Parent(), "named_expression") || r.kind(cond) == "call" || len(r.pyCallsIn(cond)) > 0 {
			continue // it may answer differently
		}
		if asked[text] {
			r.add(codeindex.UnusedKind.ID, "This condition was asked already, so this branch never runs", p)
		}
		asked[text] = true
	}
}

// pyIdle are statements that do no harm where nobody reaches them.
var pyIdle = of("yield", "string", "return_statement", "break_statement", "continue_statement", "pass_statement")

// unreachable finds a statement after one that always leaves.
func (r *pyMarks) unreachable(n *ts.Node) {
	left := false
	for _, s := range named(n) {
		kind := r.kind(s)
		if isComment(kind) {
			continue
		}
		if left {
			// A yield nobody reaches makes the function a generator.
			if !r.explained(s) && !pyIdle[kind] && !r.has(s, "yield") {
				r.add(codeindex.UnusedKind.ID, "This code never runs: the line before it always leaves", s)
			}
			return
		}
		switch kind {
		case "return_statement", "raise_statement", "break_statement", "continue_statement":
			left = true
		case "call":
			left = r.ending(s)
		}
	}
}

var (
	// pyChecks are names of calls that fail when something is not as it should be.
	pyChecks = regexp.MustCompile(`(?i)assert|expect|should|verif|check|raises|warns|deprecated_call|snapshot|compare|validate|ensure|^_?test|^fail$|^wait_for|^wait_until|^benchmark$|^run_until|^(assume|given)$|^testmod$`)
	// pyNoError says that a test is there to see that nothing is raised.
	pyNoError = regexp.MustCompile(`(?i)smoke|crash|import|(no|not|n't|without|never)_?\s?(\w+[_\s])?(rais|throw|fail|error|exception|break|warn)|does_nothing|no_?op|is_ok$|(works|parses|loads|compiles|runs|starts)$|succeeds`)
	// pyMockChecks are questions to a mock that it answers itself, always with yes.
	pyMockChecks = regexp.MustCompile(`^(called_(once|with|once_with)|has_calls|not_called)$`)
)

func (r *pyMarks) testCall(n *ts.Node, args []*ts.Node, byName map[string]*ts.Node) {
	name := r.callee(n)
	switch last := lastName(name); {
	case pyMockChecks.MatchString(last) && strings.Contains(name, ".") && !strings.Contains(r.src, "def "+last):
		r.add(codeindex.TestsKind.ID, last+"() is no check of a mock: it is made up on the spot and always true. It should be assert_"+last+"()", n)
	case (name == "pytest.raises" && byName["match"] == nil || last == "assertRaises") && len(args) > 0 && (r.text(args[0]) == "Exception" || r.text(args[0]) == "BaseException") && !r.explained(n) && !r.kept(n):
		r.add(codeindex.TestsKind.ID, "Any mistake passes this check, also a misspelled name: "+last+"("+r.text(args[0])+")", n)
	}
}

// kept reports whether the test looks at the error itself later: "with raises(…) as e".
func (r *pyMarks) kept(call *ts.Node) bool { return r.kind(call.Parent()) == "as_pattern" }

// pySkips are decorators and calls that leave a test out.
var pySkips = regexp.MustCompile(`^@?(pytest\.mark\.|unittest\.|pytest\.)?skip$`)

func (r *pyMarks) testCase(title string, fn *ts.Node) {
	skipped := func(n *ts.Node) (skips, told bool) {
		what, reason := n, false
		if r.kind(n) == "call" {
			args, byName, all := r.pyArgs(n)
			what = r.field(n, "function")
			reason = !all || len(args) > 0 && !same(args[0], fn) || byName["reason"] != nil || byName["msg"] != nil
		}
		return pySkips.MatchString(r.text(what)), reason
	}
	if p := fn.Parent(); r.kind(p) == "decorated_definition" {
		for _, d := range named(p) {
			if list := named(d); r.kind(d) == "decorator" && len(list) > 0 {
				if skips, told := skipped(list[0]); skips {
					if !told && !r.explained(d) {
						r.add(codeindex.TestsKind.ID, title+" is always skipped", d)
					}
					return
				}
			}
		}
	}
	list := r.pyBody(fn)
	doc := ""
	if len(list) > 0 && r.kind(list[0]) == "string" {
		doc = r.text(list[0])
		list = list[1:]
	}
	if len(list) == 0 {
		return
	}
	if first := list[0]; r.kind(first) == "call" {
		if skips, told := skipped(first); skips || lastName(r.callee(first)) == "skipTest" {
			if !told && !r.explained(first) {
				r.add(codeindex.TestsKind.ID, title+" is always skipped", first)
			}
			return
		}
	}
	if pyNoError.MatchString(title) || pyNoError.MatchString(doc) || r.has(fn, "raise_statement", "yield") {
		return
	}
	checks := false
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch r.kind(n) {
		case "assert_statement":
			if list := named(n); len(list) > 0 && r.kind(list[0]) != "true" {
				checks = true
			}
		case "attribute": // a check that is not called has a marker of its own
			checks = checks || r.statement(n) && strings.HasPrefix(r.text(r.field(n, "attribute")), "assert")
		case "call":
			args, _, _ := r.pyArgs(n)
			name := lastName(r.callee(n))
			if pyChecks.MatchString(name) && (name != "assertTrue" || len(args) == 0 || r.kind(args[0]) != "true") {
				checks = true
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(r.field(fn, "body"))
	if !checks {
		r.out = append(r.out, Finding{Kind: codeindex.TestsKind.ID, Line: firstRow(r.field(fn, "name")) + 1, Text: title + " checks nothing: only an exception can make it fail", Helped: true})
	}
}
