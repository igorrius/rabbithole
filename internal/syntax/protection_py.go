package syntax

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/gone"
	"github.com/igorrius/rabbithole/internal/lang"
)

// How Python writes protection, with the ways of Django, FastAPI and Flask. A function is
// anything with a name, a class included; what stands above it with @ belongs to it.

type pyProtection struct {
	*view
	as      string
	test    bool
	made    bool // nobody has written the file
	imports map[string]entries.Func
	seen    map[string]int
	out     []*gone.Function
}

func protectionPY(v *view, p, as string) []*gone.Function {
	r := &pyProtection{view: v, as: as, test: lang.IsTest(p), made: v.generated(), imports: v.imports(), seen: map[string]int{}}
	r.children(v.root, r.function(path.Base(as), v.root, false))
	return r.out
}

func (r *pyProtection) function(name string, n *ts.Node, test bool) *gone.Function {
	scope := r.as
	if r.seen[name]++; r.seen[name] > 1 {
		scope += "~" + strconv.Itoa(r.seen[name])
	}
	f := &gone.Function{Scope: scope, Group: path.Dir(r.as), Name: name, From: firstRow(n) + 1, To: lastRow(n) + 1,
		Test: r.test, Case: test, Generated: r.made, Names: map[string]bool{}}
	r.out = append(r.out, f)
	return f
}

func (r *pyProtection) add(f *gone.Function, t gone.Thing, at *ts.Node) {
	t.Line = firstRow(at) + 1
	f.Things = append(f.Things, t)
}

func (r *pyProtection) children(n *ts.Node, f *gone.Function) {
	for _, c := range named(n) {
		r.walk(c, f)
	}
}

// define reads a function or a class; whole is that with its decorators.
func (r *pyProtection) define(def, whole *ts.Node, f *gone.Function) {
	name := r.text(r.field(def, "name"))
	full := name
	if f != r.out[0] {
		full = f.Name + "." + name
	}
	fn := r.kind(def) == "function_definition"
	inner := r.function(full, whole, r.test && fn && strings.HasPrefix(name, "test"))
	for _, d := range named(whole) {
		if r.kind(d) == "decorator" {
			r.decorator(inner, d)
			r.children(d, inner)
		}
	}
	if !fn && !r.test {
		for _, c := range named(r.field(def, "superclasses")) {
			if text := r.short(c); pyGuardClass.MatchString(lastName(text)) {
				r.add(inner, gone.Thing{Kind: gone.Call, Text: text, Verb: "inherit"}, c)
			}
		}
	}
	r.children(def, inner)
}

func (r *pyProtection) walk(n *ts.Node, f *gone.Function) {
	switch kind := r.kind(n); kind {
	case "comment":
		return
	case "decorated_definition":
		if def := r.field(n, "definition"); def != nil && r.field(def, "name") != nil {
			r.define(def, n, f)
			return
		}
	case "function_definition", "class_definition":
		if r.field(n, "name") != nil {
			r.define(n, n, f)
			return
		}
	case "identifier":
		f.Names[r.text(n)] = true
	case "for_statement", "while_statement", "for_in_clause":
		f.Loops++
	case "if_statement", "elif_clause":
		cond := r.inner(r.field(n, "condition"))
		branch := gone.Thing{Kind: gone.Branch}
		if cond != nil {
			branch.Text = r.short(cond)
		}
		r.add(f, branch, n)
		if cond != nil && r.fails(r.pyBody(n), cond) {
			r.check(f, cond, n)
		}
	case "match_statement", "conditional_expression":
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
	case "assert_statement":
		if r.test {
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		} else if list := named(n); len(list) > 0 && !r.forTypes(list[0]) {
			r.check(f, r.inner(list[0]), n)
		}
	case "try_statement":
		r.try(f, n)
	case "with_item":
		r.with(f, n)
	case "assignment":
		r.listed(f, n)
	case "typed_parameter", "typed_default_parameter":
		// An alias for Annotated[User, Depends(…)] is written as a type alone.
		if t := r.field(n, "type"); t != nil && !r.test && pyGuardType.MatchString(r.short(t)) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: r.short(t), Verb: "take"}, n)
		}
	case "keyword_argument":
		if name := r.text(r.field(n, "name")); !r.test && pyTimeOption.MatchString(name) && r.text(r.field(n, "value")) != "None" {
			root := ""
			if call := n.Parent().Parent(); r.kind(call) == "call" {
				root = lastName(r.callee(call))
			}
			r.add(f, gone.Thing{Kind: gone.Limit, Text: name, Root: root}, n)
		}
	case "call":
		r.call(f, n)
	}
	r.children(n, f)
}

var (
	pyProtects = regexp.MustCompile(`^_*(check|verify|validate|ensure|authori[sz]e|authenticate|saniti[sz]e|escape|require|assert)(d|s)?(_\w+)?$` +
		`|^(has_(perms?|permissions?|object_permission|module_perms|roles?|access|scopes?)|user_can\w*|can_\w+|compare_digest|secure_filename|safe_join|conditional_escape|full_clean|is_valid|url_has_allowed_host_and_scheme|is_safe_url|abort_if\w*)$`)
	pyProtectsAs  = of("bleach.clean", "nh3.clean", "shlex.quote", "html.escape")
	pyCare        = of("raise_for_status", "safe_load")
	pyGuardName   = regexp.MustCompile(`(?i)required|require|permission|auth($|[_A-Z]|en|ori[sz])|(^|_)role|(^|_)scope|csrf_protect|rate_?limit|^limit$|throttl|admin|staff|user_passes_test|superuser|jwt|validat|signature`)
	pyOpen        = regexp.MustCompile(`(?i)exempt|public|allow_?any|not_required|optional`)
	pyGuardClass  = regexp.MustCompile(`(LoginRequired|PermissionRequired|UserPassesTest|SuperuserRequired|StaffuserRequired|GroupRequired|Access|Permissions?|Authenticat\w*|Throttle\w*)Mixin$`)
	pyGuardType   = regexp.MustCompile(`(?i)current_?(\w*_?)?(user|admin|account|principal)|auth(ent|ori[sz]|ed)\w*|permission|require`)
	pyDepends     = regexp.MustCompile(`(?i)auth|user|permission|role|scope|token|verif|admin|require|limit|csrf|api_?key|tenant|check|valid|guard|signature`)
	pyMiddleware  = regexp.MustCompile(`(?i)csrf|auth|security|clickjacking|xframe|permission|throttl|rate_?limit|session|validator|trustedhost|httpsredirect`)
	pyLists       = of("permission_classes", "authentication_classes", "throttle_classes", "DEFAULT_PERMISSION_CLASSES", "DEFAULT_AUTHENTICATION_CLASSES", "DEFAULT_THROTTLE_CLASSES")
	pyTimeOption  = regexp.MustCompile(`^(timeout|connect_timeout|read_timeout|socket_timeout|total_timeout|timeout_seconds|time_limit)$`)
	pyLimits      = of("asyncio.wait_for", "asyncio.timeout", "asyncio.timeout_at", "async_timeout.timeout", "anyio.fail_after", "anyio.move_on_after")
	pyTransaction = regexp.MustCompile(`(^|\.)(atomic|begin|begin_nested|transaction)$`)
	pyEnds        = of("abort", "exit", "quit")
)

// decorator notes one that lets only some calls through.
func (r *pyProtection) decorator(f *gone.Function, d *ts.Node) {
	list := named(d)
	if len(list) == 0 {
		return
	}
	text := r.short(list[0])
	if r.kind(list[0]) == "call" {
		text = r.callee(list[0])
	}
	name := lastName(text)
	switch {
	case r.test:
		if name == "parametrize" || name == "given" || name == "data" {
			f.Loops++
		}
	case pyLists[name] && r.kind(list[0]) == "call":
		args, _, _ := r.pyArgs(list[0])
		for _, a := range args {
			r.classes(f, a)
		}
	case pyTransaction.MatchString(text):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: text, Verb: "run in"}, d)
	case pyGuardName.MatchString(name) && !pyOpen.MatchString(name):
		r.add(f, gone.Thing{Kind: gone.Call, Text: "@" + text, Verb: "have"}, d)
	}
}

// classes notes those of a list such as permission_classes that ask for something.
func (r *pyProtection) classes(f *gone.Function, n *ts.Node) {
	switch r.kind(n) {
	case "identifier", "attribute":
		if text := r.short(n); !pyOpen.MatchString(lastName(text)) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: text, Verb: "ask for"}, n)
		}
	case "string":
		if s, _ := r.pyString(n); s != "" && !pyOpen.MatchString(lastName(s)) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: lastName(s), Verb: "ask for"}, n)
		}
	default:
		for _, c := range named(n) {
			r.classes(f, c)
		}
	}
}

// listed notes permission_classes = […] and MIDDLEWARE = […].
func (r *pyProtection) listed(f *gone.Function, n *ts.Node) {
	left, right := r.field(n, "left"), r.field(n, "right")
	if left == nil || right == nil || r.test {
		return
	}
	switch name := lastName(r.text(left)); {
	case pyLists[name]:
		r.classes(f, right)
	case name == "MIDDLEWARE" || name == "MIDDLEWARE_CLASSES":
		for _, c := range named(right) {
			if s, _ := r.pyString(c); pyMiddleware.MatchString(lastName(s)) {
				r.add(f, gone.Thing{Kind: gone.Call, Text: lastName(s), Verb: "have"}, c)
			}
		}
	}
}

func (r *pyProtection) call(f *gone.Function, n *ts.Node) {
	text := r.callee(n)
	name := lastName(text)
	if name == "" {
		return
	}
	args, _, _ := r.pyArgs(n)
	if r.test {
		switch {
		case strings.HasPrefix(name, "assert"), name == "raises", name == "warns", text == "expect":
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		case name == "subTest":
			f.Loops++
		case pyChecks.MatchString(name):
			f.Helpers++
		}
		return
	}
	r.add(f, gone.Thing{Kind: gone.Plain, Text: text}, n)
	switch {
	case (name == "Depends" || name == "Security") && len(args) > 0:
		if on := r.short(args[0]); name == "Security" || pyDepends.MatchString(on) && !pyOpen.MatchString(on) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: name + "(" + on + ")", Verb: "have"}, n)
		}
	case name == "add_middleware" && len(args) > 0:
		if on := r.short(args[0]); pyMiddleware.MatchString(on) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: name + "(" + on + ")"}, n)
		}
	case name == "select_for_update" || name == "with_for_update":
		r.add(f, gone.Thing{Kind: gone.Lock, Text: name, Verb: "call"}, n)
	case name == "acquire" && pyLock.MatchString(strings.TrimSuffix(text, ".acquire")):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: strings.TrimSuffix(text, ".acquire"), Verb: "hold"}, n)
	case pyLimits[text] || name == "settimeout":
		r.add(f, gone.Thing{Kind: gone.Limit, Text: text}, n)
	case pyCare[name] && text != name:
		r.add(f, gone.Thing{Kind: gone.Care, Text: text, Verb: "call", Root: r.rootOf(n), Names: []string{text}}, n)
	case pyProtects.MatchString(name), pyProtectsAs[text]:
		r.add(f, gone.Thing{Kind: gone.Call, Text: text}, n)
	}
}

// ended are methods with which something is given back, as "with" does it.
var ended = []string{"close", "aclose", "release", "shutdown", "stop", "cleanup", "disconnect", "rollback", "terminate", "join", "wait"}

func (r *pyProtection) with(f *gone.Function, item *ts.Node) {
	value := r.field(item, "value")
	if value == nil || r.test {
		return
	}
	alias := ""
	if r.kind(value) == "as_pattern" {
		if a := r.field(value, "alias"); a != nil {
			alias = r.text(a)
		}
		if list := named(value); len(list) > 0 {
			value = list[0]
		}
	}
	text, call := r.short(value), r.kind(value) == "call"
	if call {
		text = r.callee(value)
	}
	given := []string{alias, text} // back at the end
	if args, _, _ := r.pyArgs(value); call && len(args) > 0 && lastName(text) == "closing" {
		given = append(given, r.short(args[0]))
	}
	for _, g := range given {
		for _, e := range ended {
			if g != "" {
				r.add(f, gone.Thing{Kind: gone.Plain, Text: g + "." + e}, item)
			}
		}
	}
	if strings.Contains(strings.ToLower(text), "temp") {
		for _, e := range []string{"shutil.rmtree", "os.unlink", "os.remove", "os.rmdir"} {
			r.add(f, gone.Thing{Kind: gone.Plain, Text: e}, item)
		}
	}
	switch {
	case pyTransaction.MatchString(text):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: text, Verb: "run in"}, item)
	case pyLock.MatchString(lastName(text)):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: text, Verb: "hold"}, item)
	case lastName(text) == "suppress":
		r.add(f, gone.Thing{Kind: gone.Rescue, Text: "does not catch errors"}, item)
	}
}

func (r *pyProtection) try(f *gone.Function, n *ts.Node) {
	if r.test {
		return
	}
	catches, keeps := 0, false
	for _, c := range named(n) {
		switch r.kind(c) {
		case "except_clause":
			catches++
			// One that only raises another error has not kept anything from the caller.
			list := r.pyBody(c)
			keeps = keeps || len(list) == 0 || r.kind(list[len(list)-1]) != "raise_statement"
		case "finally_clause":
			for _, s := range r.pyBody(c) {
				r.cleanups(f, s)
			}
		}
	}
	calls := r.pyCallsIn(r.pyBody(n)...)
	if catches > 0 && keeps && len(calls) > 0 {
		r.add(f, gone.Thing{Kind: gone.Rescue, Text: "does not catch errors", Root: lastName(r.callee(calls[0]))}, n)
	}
}

// cleanups notes the calls in code that runs at the end in any case.
func (r *pyProtection) cleanups(f *gone.Function, n *ts.Node) {
	switch r.kind(n) {
	case "function_definition", "lambda":
		return
	case "call":
		text, root := r.callee(n), r.pyRoot(r.field(n, "function"))
		if _, module := r.imports[root]; module || !strings.Contains(text, ".") { // os.unlink(path)
			root = ""
			if args, _, _ := r.pyArgs(n); pyEnding.MatchString(lastName(text)) && len(args) > 0 {
				root = r.pyRoot(args[0])
			}
		}
		if root != "" {
			r.add(f, gone.Thing{Kind: gone.Cleanup, Text: text, Root: root}, n)
		}
		return
	}
	for _, c := range named(n) {
		r.cleanups(f, c)
	}
}

// pyEnding are functions that end something, by their names.
var pyEnding = regexp.MustCompile(`(?i)close|unlink|rmdir|rmtree|free|release|delete|remove|restore|reset|destroy|clean|clear|stop|end|kill`)

// pyRoot is the variable an expression begins with. That of self.orders is "orders", as
// self is there in any case.
func (v *view) pyRoot(n *ts.Node) string {
	for n != nil {
		if o := v.field(n, "object"); v.kind(n) == "attribute" && o != nil && (v.text(o) == "self" || v.text(o) == "cls") {
			return v.text(v.field(n, "attribute"))
		}
		switch v.kind(n) {
		case "attribute":
			n = v.field(n, "object")
		case "subscript":
			n = v.field(n, "value")
		case "call":
			n = v.field(n, "function")
		case "await", "parenthesized_expression":
			list := named(n)
			if len(list) == 0 {
				return ""
			}
			n = list[0]
		case "identifier":
			return v.text(n)
		default:
			return ""
		}
	}
	return ""
}

// forTypes reports whether an assert only tells a type checker what something is.
func (r *pyProtection) forTypes(cond *ts.Node) bool {
	text := r.text(cond)
	return strings.HasPrefix(text, "isinstance(") || strings.HasSuffix(text, "is not None") || r.kind(cond) == "identifier" || r.kind(cond) == "attribute" || text == "False"
}

// pyTells reports whether code says that something is wrong.
func (v *view) pyTells(n *ts.Node) bool {
	switch v.kind(n) {
	case "identifier":
		if tellsFail.MatchString(v.text(n)) {
			return true
		}
	case "integer":
		return badStatus.MatchString(v.text(n))
	case "pair":
		if key, _ := v.pyString(v.field(n, "key")); key == "error" || key == "errors" || key == "detail" {
			return true
		}
	case "call":
		if lastName(v.callee(n)) == "redirect" && strings.Contains(v.text(n), "login") {
			return true
		}
	}
	return slices.ContainsFunc(named(n), v.pyTells)
}

// fails reports whether a block leaves the function and says that something is wrong.
func (r *pyProtection) fails(list []*ts.Node, cond *ts.Node) bool {
	if len(list) == 0 {
		return false
	}
	switch last := list[len(list)-1]; r.kind(last) {
	case "raise_statement":
		return true
	case "call":
		text := r.callee(last)
		return pyLeaves[text] || pyEnds[lastName(text)]
	case "return_statement":
		if values := named(last); len(values) > 0 && r.kind(values[0]) != "none" {
			return r.kind(values[0]) == "false" || r.pyTells(values[0])
		}
		if len(list) == 1 {
			return r.asksNothing(cond)
		}
		return slices.ContainsFunc(list[:len(list)-1], r.pyTells)
	}
	return false
}

// asksNothing reports whether a condition asks for a missing value: "not x", "x is None".
func (r *pyProtection) asksNothing(cond *ts.Node) bool {
	list := named(cond)
	switch r.kind(cond) {
	case "not_operator":
		return len(list) == 1 && (r.kind(list[0]) == "identifier" || r.kind(list[0]) == "attribute")
	case "comparison_operator":
		return len(list) == 2 && r.kind(list[1]) == "none" && !strings.Contains(r.text(cond), "not") && !strings.Contains(r.text(cond), "!=")
	}
	return false
}

// check notes a condition after which the function ends with an error.
func (r *pyProtection) check(f *gone.Function, cond, at *ts.Node) {
	if cond == nil || r.test {
		return
	}
	var names []string
	root := ""
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch r.kind(n) {
		case "attribute":
			names = append(names, r.text(r.field(n, "attribute")))
			if root == "" {
				root = r.pyRoot(n)
			}
			if o := r.field(n, "object"); o != nil && r.kind(o) != "identifier" {
				walk(o)
			}
			return
		case "subscript":
			if key, whole := r.pyString(r.field(n, "subscript")); whole && key != "" {
				names = append(names, key)
				if root == "" {
					root = r.pyRoot(n)
				}
				return
			}
		case "identifier":
			if text := r.text(n); text != "self" && text != "cls" && !errorName.MatchString(text) {
				names = append(names, text)
				if root == "" && (r.kind(n.Parent()) != "call" || !pyPlain.MatchString(text)) { // len(x) is about x
					root = text
				}
			}
			return
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(cond)
	if len(names) > 0 && root != "" {
		r.add(f, gone.Thing{Kind: gone.Check, Text: r.short(cond), Root: root, Names: names}, at)
	}
}
