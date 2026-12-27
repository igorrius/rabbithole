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

// How PHP writes protection, with the ways of Laravel, Symfony and WordPress. A function
// is anything with a name, also a route or a test that is given as a call with a string.

type phpProtection struct {
	*view
	as         string
	test       bool
	controller bool
	made       bool // nobody has written the file
	seen       map[string]int
	out        []*gone.Function
}

func protectionPHP(v *view, p, as string) []*gone.Function {
	if isBlade(p) {
		return protectionBlade(v, p, as)
	}
	return protectionOfPHP(v, p, as)
}

func protectionOfPHP(v *view, p, as string) []*gone.Function {
	r := &phpProtection{view: v, as: as, test: lang.IsTest(p), controller: strings.Contains(as, "Controller"), made: v.generated(), seen: map[string]int{}}
	r.children(v.root, r.function(path.Base(as), v.root, false))
	return r.out
}

func (r *phpProtection) function(name string, n *ts.Node, test bool) *gone.Function {
	scope := r.as
	if r.seen[name]++; r.seen[name] > 1 {
		scope += "~" + strconv.Itoa(r.seen[name])
	}
	f := &gone.Function{Scope: scope, Group: path.Dir(r.as), Name: name, From: firstRow(n) + 1, To: lastRow(n) + 1,
		Test: r.test, Case: test, Generated: r.made, Names: map[string]bool{}}
	r.out = append(r.out, f)
	return f
}

func (r *phpProtection) within(f *gone.Function, name string) string {
	if f == r.out[0] {
		return name
	}
	return f.Name + "." + name
}

func (r *phpProtection) add(f *gone.Function, t gone.Thing, at *ts.Node) {
	t.Line = firstRow(at) + 1
	f.Things = append(f.Things, t)
}

func (r *phpProtection) children(n *ts.Node, f *gone.Function) {
	for _, c := range named(n) {
		r.walk(c, f)
	}
}

func (r *phpProtection) walk(n *ts.Node, f *gone.Function) {
	switch kind := r.kind(n); kind {
	case "comment":
		return
	case "function_definition", "method_declaration", "class_declaration", "trait_declaration", "enum_declaration", "interface_declaration":
		if name := r.field(n, "name"); name != nil {
			r.children(n, r.function(r.within(f, r.text(name)), n, r.test && r.phpTest(n)))
			return
		}
	case "name", "variable_name":
		f.Names[r.text(n)] = true
	case "for_statement", "foreach_statement", "while_statement", "do_statement":
		f.Loops++
	case "if_statement", "else_if_clause":
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
		if cond := r.inner(r.field(n, "condition")); cond != nil && r.fails(r.field(n, "body"), cond) {
			r.check(f, cond, n)
		}
	case "switch_statement", "match_expression":
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
	case "binary_expression": // $user ?? throw …, $ok or die()
		if right := r.inner(r.field(n, "right")); right != nil && r.ends(right) {
			r.add(f, gone.Thing{Kind: gone.Branch}, n)
			r.check(f, r.inner(r.field(n, "left")), n)
		}
	case "try_statement":
		r.try(f, n)
	case "attribute":
		if name := r.phpLast(r.text(named(n)[0])); !r.test && phpGuardAttribute.MatchString(name) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: "#[" + name + "]", Verb: "have"}, n)
		} else if strings.HasSuffix(name, "DataProvider") || strings.HasPrefix(name, "TestWith") {
			f.Loops++
		}
	case "simple_parameter":
		// A request with a type of its own is checked before the function runs.
		if t := r.field(n, "type"); t != nil && r.controller && !r.test {
			if name := r.phpLast(r.text(t)); strings.HasSuffix(name, "Request") && !phpPlainRequest[name] {
				r.add(f, gone.Thing{Kind: gone.Call, Text: name, Verb: "take"}, n)
			}
		}
	case "array_element_initializer":
		r.option(f, n)
	case "function_call_expression", "member_call_expression", "nullsafe_member_call_expression", "scoped_call_expression":
		if inner := r.given(n, f); inner != nil {
			r.call(inner, n)
			r.children(n, inner)
			return
		}
		r.call(f, n)
	}
	r.children(n, f)
}

var (
	phpProtects = regexp.MustCompile(`^(?i:check|verify|validate|ensure|authori[sz]e|authenticate|sanitize|escape|esc|assert)(d|r)?([A-Z_0-9].*)?$` +
		`|^(can|cannot|cant|canAny|allows|denies|has(Any|All)?(Permission|Role|Access|Scope|Abilit)\w*|is(Admin|Allowed|Authori[sz]ed|Granted|Authenticated)|hasValidSignature|denyAccessUnlessGranted|isCsrfTokenValid` +
		`|htmlspecialchars|htmlentities|strip_tags|escapeshellarg|escapeshellcmd|hash_equals|password_verify|filter_var|filter_input|current_user_can|user_can|wp_verify_nonce|wp_kses\w*|absint|tooManyAttempts)$`)
	phpGuardAttribute = regexp.MustCompile(`^(IsGranted|Security|IsCsrfTokenValid|Middleware|Authorize|RateLimiter)$`)
	phpMiddleware     = regexp.MustCompile(`(?i)auth|\bcan\b|permission|role|abilit|scope|verif|signed|throttle|csrf|admin|ensure|check|limit|restrict|guard|password|tenant`)
	phpPlainRequest   = of("Request", "ServerRequest", "HttpRequest")
	phpTimeOption     = regexp.MustCompile(`^(timeout|connect_timeout|read_timeout|max_duration)$|^CURLOPT_(CONNECT)?TIMEOUT(_MS)?$`)
	phpLocks          = of("lockForUpdate", "sharedLock")
	phpRoutes         = of("get", "post", "put", "patch", "delete", "options", "any", "match", "view", "redirect", "resource", "apiResource", "resources", "apiResources", "singleton")
)

// phpCalls are the nodes of a call that has a name.
var phpCalls = of("function_call_expression", "member_call_expression", "nullsafe_member_call_expression", "scoped_call_expression")

// phpLast is a name without its namespace.
func (v *view) phpLast(s string) string {
	return strings.TrimLeft(s[strings.LastIndexByte(s, '\\')+1:], "?")
}

// phpCall splits a call into what it is called on, "$this->" or "DB::", and the name.
func (v *view) phpCall(n *ts.Node) (on, name string) {
	switch v.kind(n) {
	case "function_call_expression":
		if fn := v.field(n, "function"); fn != nil && strings.HasSuffix(v.kind(fn), "name") && v.kind(fn) != "variable_name" {
			return "", v.phpLast(v.text(fn))
		}
	case "member_call_expression", "nullsafe_member_call_expression":
		if name := v.field(n, "name"); name != nil && v.kind(name) == "name" {
			return v.short(v.field(n, "object")) + "->", v.text(name)
		}
	case "scoped_call_expression":
		if name := v.field(n, "name"); name != nil && v.kind(name) == "name" {
			return v.phpLast(v.text(v.field(n, "scope"))) + "::", v.text(name)
		}
	}
	return "", ""
}

// phpArgs are the values a call, "new" or an attribute is given.
func (v *view) phpArgs(n *ts.Node) []*ts.Node {
	args := cmpNode(v.field(n, "arguments"), v.field(n, "parameters"))
	if args == nil {
		for _, c := range named(n) {
			if v.kind(c) == "arguments" {
				args = c
			}
		}
	}
	var out []*ts.Node
	for _, a := range named(args) {
		if list := named(a); v.kind(a) == "argument" && len(list) > 0 {
			out = append(out, list[len(list)-1]) // the name of a named one comes first
		}
	}
	return out
}

// phpString is the text of a string up to its first value; whole: it has none.
func (v *view) phpString(n *ts.Node) (s string, whole bool) {
	if n == nil {
		return "", false
	}
	switch v.kind(n) {
	case "string":
		return strings.Trim(v.text(n), `'"`), true
	case "encapsed_string":
		for _, c := range named(n) {
			if kind := v.kind(c); kind != "string_content" && kind != "escape_sequence" {
				return s, false
			}
			s += v.text(c)
		}
		return s, true
	}
	return "", false
}

// phpTest reports whether a method of a test file is a test.
func (v *view) phpTest(n *ts.Node) bool {
	if v.kind(n) != "method_declaration" {
		return false
	}
	if strings.HasPrefix(v.text(v.field(n, "name")), "test") {
		return true
	}
	if a := v.field(n, "attributes"); a != nil && phpTestAttribute.MatchString(v.text(a)) {
		return true
	}
	above := n.PrevSibling()
	return above != nil && isComment(v.kind(above)) && phpTestComment.MatchString(v.text(above))
}

var (
	phpTestAttribute = regexp.MustCompile(`#\[(\\?PHPUnit\\Framework\\Attributes\\)?Test\]`)
	phpTestComment   = regexp.MustCompile(`@test\b`)
)

// given returns the function for a route, and for code a call is given together with a
// string: Route::post('/orders', …), it('saves', …).
func (r *phpProtection) given(n *ts.Node, f *gone.Function) *gone.Function {
	if p := n.Parent(); p != nil && phpCalls[r.kind(p)] && same(r.field(p, "object"), n) {
		if route := r.route(n); route != "" {
			return nil // what is chained to it was seen with the last call
		}
	}
	if route := r.route(n); route != "" {
		return r.function(r.within(f, route), n, false)
	}
	args := r.phpArgs(n)
	if len(args) < 2 || !slices.ContainsFunc(args[1:], func(a *ts.Node) bool { return r.view.function(a) != nil }) {
		return nil
	}
	title, _ := r.phpString(args[0])
	on, name := r.phpCall(n)
	if title == "" || name == "" {
		return nil
	}
	if test := name == "it" || name == "test"; r.test && on == "" && (test || name == "describe") {
		if f != r.out[0] {
			title = f.Name + " › " + title
		}
		return r.function(title, n, test)
	}
	return r.function(r.within(f, on+name+"("+r.text(args[0])+")"), n, false)
}

// route is the name of a route of Laravel, whatever is chained to it, or "".
func (r *phpProtection) route(n *ts.Node) string {
	for n != nil {
		on, name := r.phpCall(n)
		if args := r.phpArgs(n); phpRoutes[name] && len(args) > 0 && (on == "Route::" || strings.HasPrefix(on, "Route::")) {
			if s, _ := r.phpString(args[0]); s != "" {
				return "Route::" + name + "(" + r.text(args[0]) + ")"
			}
		}
		if n = r.field(n, "object"); n != nil && !phpCalls[r.kind(n)] {
			return ""
		}
	}
	return ""
}

func (r *phpProtection) call(f *gone.Function, n *ts.Node) {
	on, name := r.phpCall(n)
	if name == "" {
		return
	}
	text := on + name
	if name == "each" {
		f.Loops++
	}
	args := r.phpArgs(n)
	if r.test {
		switch {
		case strings.HasPrefix(name, "assert"), strings.HasPrefix(name, "expectException"), on == "" && name == "expect":
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		case phpChecks.MatchString(name):
			f.Helpers++
		}
		return
	}
	r.add(f, gone.Thing{Kind: gone.Plain, Text: text}, n)
	switch {
	case name == "middleware":
		for _, a := range args {
			r.middleware(f, a)
		}
	case on == "" && phpAsks[name] && len(args) > 0:
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
		r.check(f, r.inner(args[0]), n)
	case phpLocks[name]:
		r.add(f, gone.Thing{Kind: gone.Lock, Text: name, Verb: "call"}, n)
	case name == "flock" && on == "", name == "lock" && on == "Cache::", name == "acquire" && on != "":
		r.add(f, gone.Thing{Kind: gone.Lock, Text: text, Verb: "call"}, n)
	case name == "transaction" && on != "", name == "beginTransaction", name == "wrapInTransaction":
		r.add(f, gone.Thing{Kind: gone.Lock, Text: text, Verb: "run in"}, n)
	case name == "rescue" && on == "":
		r.add(f, gone.Thing{Kind: gone.Rescue, Text: "does not catch errors"}, n)
	case (name == "timeout" || name == "connectTimeout") && on != "":
		r.add(f, gone.Thing{Kind: gone.Limit, Text: name}, n)
	case name == "curl_setopt" && len(args) > 1 && phpTimeOption.MatchString(r.text(args[1])):
		r.add(f, gone.Thing{Kind: gone.Limit, Text: r.text(args[1])}, n)
	case phpProtects.MatchString(name), text == "Validator::make", text == "$wpdb->prepare":
		r.add(f, gone.Thing{Kind: gone.Call, Text: text}, n)
	}
}

// phpAsks are functions of Laravel that end a request when their first argument says so.
var phpAsks = of("abort_if", "abort_unless", "throw_if", "throw_unless")

// middleware notes one that lets only some requests through: a name, a class, or a list.
func (r *phpProtection) middleware(f *gone.Function, n *ts.Node) {
	text := ""
	switch r.kind(n) {
	case "array_creation_expression", "array_element_initializer":
		for _, c := range named(n) {
			r.middleware(f, c)
		}
	case "string", "encapsed_string":
		text, _ = r.phpString(n)
	case "class_constant_access_expression":
		text = r.phpLast(strings.TrimSuffix(r.text(n), "::class"))
	}
	if phpMiddleware.MatchString(text) {
		r.add(f, gone.Thing{Kind: gone.Call, Text: "middleware('" + text + "')", Verb: "have"}, n)
	}
}

// option notes 'timeout' => 5 and 'middleware' => 'auth'.
func (r *phpProtection) option(f *gone.Function, n *ts.Node) {
	list := named(n)
	if r.test || len(list) != 2 {
		return
	}
	key, _ := r.phpString(list[0])
	if r.kind(list[0]) == "name" {
		key = r.text(list[0])
	}
	switch {
	case key == "middleware":
		r.middleware(f, list[1])
	case phpTimeOption.MatchString(key):
		r.add(f, gone.Thing{Kind: gone.Limit, Text: key}, n)
	}
}

func (r *phpProtection) try(f *gone.Function, n *ts.Node) {
	if r.test {
		return
	}
	catches, keeps := 0, false
	for _, c := range named(n) {
		switch r.kind(c) {
		case "catch_clause":
			catches++
			// One that only throws another error has not kept anything from the caller.
			list := r.phpBlock(r.field(c, "body"))
			keeps = keeps || len(list) == 0 || !r.throws(list[len(list)-1])
		case "finally_clause":
			r.cleanups(f, r.field(c, "body"))
		}
	}
	if done := r.firstCall(r.field(n, "body")); catches > 0 && keeps && done != "" {
		r.add(f, gone.Thing{Kind: gone.Rescue, Text: "does not catch errors", Root: done}, n)
	}
}

func (r *phpProtection) firstCall(n *ts.Node) string {
	if n == nil {
		return ""
	}
	if _, name := r.phpCall(n); name != "" {
		return name
	}
	for _, c := range named(n) {
		if name := r.firstCall(c); name != "" {
			return name
		}
	}
	return ""
}

// phpEnding are functions that end something, by their names.
var phpEnding = regexp.MustCompile(`(?i)close|unlink|rmdir|free|flock|release|delete|remove|restore|reset|destroy|clean|clear|forget|stop|end`)

// cleanups notes the calls in code that runs at the end in any case.
func (r *phpProtection) cleanups(f *gone.Function, n *ts.Node) {
	if n == nil || r.view.function(n) == n {
		return
	}
	if on, name := r.phpCall(n); name != "" {
		root := r.phpRoot(n)
		if on == "" && phpEnding.MatchString(name) {
			for _, a := range r.phpArgs(n) {
				if root = r.phpRoot(a); root != "" {
					break
				}
			}
		}
		if root != "" {
			r.add(f, gone.Thing{Kind: gone.Cleanup, Text: on + name, Root: root}, n)
		}
		return
	}
	for _, c := range named(n) {
		r.cleanups(f, c)
	}
}

// phpRoot is the variable an expression begins with. That of $this->orders is "orders",
// as $this is there in any case.
func (v *view) phpRoot(n *ts.Node) string {
	for n != nil {
		switch v.kind(n) {
		case "variable_name":
			return v.text(n)
		case "member_access_expression", "nullsafe_member_access_expression", "member_call_expression", "nullsafe_member_call_expression":
			o := v.field(n, "object")
			if o != nil && v.text(o) == "$this" {
				return v.text(v.field(n, "name"))
			}
			n = o
		case "subscript_expression", "parenthesized_expression", "cast_expression", "unary_op_expression":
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

// phpBlock returns the statements of a block, or a statement without one.
func (v *view) phpBlock(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	if kind := v.kind(n); kind == "compound_statement" || kind == "colon_block" {
		return slices.DeleteFunc(named(n), func(c *ts.Node) bool { return isComment(v.kind(c)) })
	}
	return []*ts.Node{n}
}

// throws reports whether a statement or an expression throws.
func (v *view) throws(n *ts.Node) bool {
	if list := named(n); v.kind(n) == "expression_statement" && len(list) == 1 {
		n = list[0]
	}
	return v.kind(n) == "throw_expression"
}

var phpEnds = of("abort", "wp_die", "wp_send_json_error")

// leaves reports whether a statement or an expression ends the program or the request.
func (v *view) leaves(n *ts.Node) bool {
	if list := named(n); v.kind(n) == "expression_statement" && len(list) == 1 {
		n = list[0]
	}
	switch v.kind(n) {
	case "exit_statement":
		return true
	case "name": // "die" and "exit" without parentheses
		return strings.EqualFold(v.text(n), "die") || strings.EqualFold(v.text(n), "exit")
	case "function_call_expression":
		_, name := v.phpCall(n)
		return phpEnds[name] || name == "die" || name == "exit"
	}
	return false
}

func (v *view) ends(n *ts.Node) bool { return v.throws(n) || v.leaves(n) }

// phpTells reports whether code says that something is wrong.
func (v *view) phpTells(n *ts.Node) bool {
	switch kind := v.kind(n); {
	case kind == "name" && tellsFail.MatchString(v.text(n)), kind == "integer" && badStatus.MatchString(v.text(n)):
		return true
	}
	return slices.ContainsFunc(named(n), v.phpTells)
}

// fails reports whether a block leaves the function and says that something is wrong.
func (r *phpProtection) fails(block, cond *ts.Node) bool {
	list := r.phpBlock(block)
	if len(list) == 0 {
		return false
	}
	last := list[len(list)-1]
	if r.ends(last) {
		return true
	}
	if r.kind(last) != "return_statement" {
		return false
	}
	if values := named(last); len(values) > 0 && !strings.EqualFold(r.text(values[0]), "null") {
		return strings.EqualFold(r.text(values[0]), "false") || r.phpTells(values[0])
	}
	if len(list) == 1 {
		return r.asksNothing(cond)
	}
	return slices.ContainsFunc(list[:len(list)-1], r.phpTells)
}

// asksNothing reports whether a condition asks for a missing value: !$x, empty($x), $x === null.
func (r *phpProtection) asksNothing(cond *ts.Node) bool {
	list := named(cond)
	switch r.kind(cond) {
	case "unary_op_expression":
		if !strings.HasPrefix(r.text(cond), "!") || len(list) != 1 {
			return false
		}
		_, name := r.phpCall(list[0])
		return r.kind(list[0]) == "variable_name" || r.kind(list[0]) == "member_access_expression" || name == "isset"
	case "function_call_expression":
		_, name := r.phpCall(cond)
		return name == "empty" || name == "is_null"
	case "binary_expression":
		return len(list) == 2 && strings.HasPrefix(r.operator(cond), "==") && (r.kind(list[0]) == "null" || r.kind(list[1]) == "null")
	}
	return false
}

// check notes a condition after which the function ends with an error.
func (r *phpProtection) check(f *gone.Function, cond, at *ts.Node) {
	if cond == nil || r.test {
		return
	}
	var names []string
	root, first := "", ""
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch r.kind(n) {
		case "variable_name":
			if text := r.text(n); text != "$this" && !errorName.MatchString(text[1:]) {
				names = append(names, text)
				if root == "" {
					root = text
				}
			}
			return
		case "member_access_expression", "nullsafe_member_access_expression":
			if name := r.field(n, "name"); name != nil {
				names = append(names, r.text(name))
			}
			if root == "" {
				root = r.phpRoot(n)
			}
			if o := r.field(n, "object"); o != nil && r.kind(o) != "variable_name" {
				walk(o)
			}
			return
		case "subscript_expression":
			if list := named(n); len(list) == 2 {
				if key, whole := r.phpString(list[1]); whole && key != "" {
					names = append(names, key)
					if root == "" {
						root = r.phpRoot(n)
					}
					return
				}
			}
		case "name":
			names = append(names, r.text(n))
			if first == "" {
				first = r.text(n)
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(cond)
	if root == "" {
		root = first
	}
	if len(names) > 0 {
		r.add(f, gone.Thing{Kind: gone.Check, Text: r.short(cond), Root: root, Names: names}, at)
	}
}
