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

// How Rust writes protection, with the ways of axum, actix-web, Rocket, sqlx and Diesel. A
// function is anything with a name, a type and its fields included; the attributes above
// belong to it.

type rustProtection struct {
	*view
	as   string
	test bool
	made bool // nobody has written the file
	out  []*gone.Function
}

func protectionRust(v *view, p, as string) []*gone.Function {
	r := &rustProtection{view: v, as: as, test: lang.IsTest(p), made: v.generated()}
	r.children(v.root, r.function(path.Base(as), "", v.root, false), "")
	return r.out
}

func (r *rustProtection) function(name, params string, n *ts.Node, test bool) *gone.Function {
	f := &gone.Function{Scope: r.as, Group: path.Dir(r.as), Name: name, Params: params, From: firstRow(n) + 1, To: lastRow(n) + 1,
		Test: r.test, Case: test, Generated: r.made, Names: map[string]bool{}}
	r.out = append(r.out, f)
	return f
}

func (r *rustProtection) add(f *gone.Function, t gone.Thing, at *ts.Node) {
	t.Line = firstRow(at) + 1
	f.Things = append(f.Things, t)
}

// children reads the code in a node; within is the name of what it is in.
func (r *rustProtection) children(n *ts.Node, f *gone.Function, within string) {
	var lead []*ts.Node
	for _, c := range named(n) {
		kind := r.kind(c)
		switch {
		case isComment(kind):
			continue
		case kind == "attribute_item":
			lead = append(lead, c)
			continue
		}
		was := r.test
		r.test = was || r.rustTested(lead)
		r.node(c, lead, f, within)
		r.test, lead = was, nil
	}
}

func (r *rustProtection) node(n *ts.Node, lead []*ts.Node, f *gone.Function, within string) {
	inside := func(name string) string {
		if within != "" {
			return within + "." + name
		}
		return name
	}
	switch kind := r.kind(n); kind {
	case "mod_item":
		if id := r.field(n, "name"); id != nil {
			r.children(n, f, inside(r.text(id)))
			return
		}
	case "impl_item":
		if t := r.field(n, "type"); t != nil {
			name, _, _ := strings.Cut(rustTyped(r.text(t)), "<")
			r.children(n, f, inside(name))
			return
		}
	case "function_item", "struct_item", "enum_item", "field_declaration", "trait_item":
		id := r.field(n, "name")
		if id == nil {
			break
		}
		params := ""
		if p := n.Parent(); p != nil && r.kind(p.Parent()) == "impl_item" {
			if t := r.field(p.Parent(), "trait"); t != nil { // From<A> and From<B> both have from
				params = r.text(t) + " "
			}
		}
		for _, p := range named(r.field(n, "parameters")) {
			if t := r.field(p, "type"); t != nil {
				params += r.text(t) + ","
			}
		}
		name := inside(r.text(id))
		start := n
		if len(lead) > 0 {
			start = lead[0]
		}
		inner := r.function(name, params, n, r.test && slices.ContainsFunc(lead, func(a *ts.Node) bool { return rustTest.MatchString(r.text(a)) }))
		inner.From = firstRow(start) + 1
		r.attributes(inner, lead)
		r.children(n, inner, name)
		return
	}
	r.walk(n, f)
	r.children(n, f, within)
}

var (
	rustProtects = regexp.MustCompile(`^(check|verify|validate|ensure|authori[sz]e|authenticate|saniti[sz]e|escape|assert)(d|s)?(_\w+)?$|^require(_\w+)?$` +
		`|^(has_(role|permission|access|scope|any_role|privilege)s?|checked_(add|sub|mul|div)|is_(admin|allowed|authori[sz]ed|granted|permitted)|can_\w+|constant_time_eq|ct_eq|fixed_time_eq)$`)
	rustGuards = regexp.MustCompile(`(?i)authori[sz]|auth$|authenticated|permission|(^|_)roles?$|^protect|guard|^validate$|^garde$|^require|rate_?limit|csrf`)
	rustHides  = regexp.MustCompile(`\b(deny_unknown_fields|skip_serializing|skip_deserializing|skip)\b\s*[,)]`)
	// rustTakes are types that a handler can only have if the request is allowed.
	rustTakes   = regexp.MustCompile(`^(\w*(Auth|Authenticated|Authori[sz]ed)(User|Session|Context|Guard|Claims|Token|Account)?|\w*(Admin|Permission|Claims|CurrentUser|LoggedIn\w*|LoggedInUser)|Require\w*|Valid|Validated\w*|ValidJson|Garde|Csrf\w*|BearerAuth|BasicAuth)$`)
	rustLayers  = of("layer", "route_layer", "wrap", "wrap_fn", "guard", "attach", "with")
	rustLayer   = regexp.MustCompile(`(?i)auth|csrf|limit|permission|require|guard|cors|timeout|session|validat|security|admin`)
	rustLimits  = regexp.MustCompile(`^(timeout|timeout_at|connect_timeout|read_timeout|write_timeout|set_read_timeout|set_write_timeout|acquire_timeout|request_timeout|wait_timeout|recv_timeout)$`)
	rustAsserts = regexp.MustCompile(`^(debug_)?assert\w*!$|snapshot!$|^prop_assert\w*!$`)
	rustRefuses = of("ensure!", "assert!", "bail_on!")
	rustEnds    = of("bail!", "panic!", "return_err!", "todo!", "unreachable!")
	rustElse    = of("ok", "unwrap_or", "unwrap_or_else", "unwrap_or_default", "or_else", "is_ok", "is_err", "inspect_err", "map_or", "map_or_else", "catch_unwind", "unwrap_err")
	rustWrong   = regexp.MustCompile(`(?i)err|fail|abort|reject|forbid|denied|unauthori[sz]ed|not_?found|bad_?request|conflict|unprocessable|too_?many|internal_?server`)
)

// attributes notes those that let only some calls or values through.
func (r *rustProtection) attributes(f *gone.Function, lead []*ts.Node) {
	for _, a := range lead {
		m := rustOneAttribute.FindStringSubmatch(r.text(a))
		if m == nil {
			continue
		}
		name := rustLast(m[1])
		switch {
		case r.test:
			if name == "test_case" || name == "case" || name == "rstest" {
				f.Loops++
			}
		case name == "serde":
			if h := rustHides.FindStringSubmatch(m[2]); h != nil {
				r.add(f, gone.Thing{Kind: gone.Call, Text: "#[serde(" + h[1] + ")]", Verb: "have"}, a)
			}
		case rustGuards.MatchString(name):
			r.add(f, gone.Thing{Kind: gone.Call, Text: "#[" + name + "]", Verb: "have"}, a)
		}
	}
}

func (r *rustProtection) walk(n *ts.Node, f *gone.Function) {
	switch kind := r.kind(n); kind {
	case "identifier", "field_identifier", "type_identifier", "shorthand_field_identifier":
		f.Names[r.text(n)] = true
	case "for_expression", "while_expression":
		f.Loops++
	case "parameter":
		if t := r.field(n, "type"); t != nil && !r.test {
			for _, c := range rustWords.FindAllString(r.text(t), -1) {
				if rustTakes.MatchString(c) {
					r.add(f, gone.Thing{Kind: gone.Call, Text: c, Verb: "take"}, n)
					break
				}
			}
		}
	case "if_expression":
		cond := r.inner(r.field(n, "condition"))
		if cond == nil {
			return
		}
		r.add(f, gone.Thing{Kind: gone.Branch, Text: r.short(cond)}, n)
		if on := r.errorOf(cond); on != "" {
			// One that only hands the error on is another way to write "?".
			if strings.Contains(on, "Err") && !r.fails(r.field(n, "consequence"), cond) {
				r.rescue(f, r.field(cond, "value"), n)
			} else {
				r.add(f, rustOther, n)
			}
			return
		}
		if r.fails(r.field(n, "consequence"), cond) {
			r.check(f, cond, r.short(cond), n)
		}
	case "match_expression":
		r.add(f, gone.Thing{Kind: gone.Branch}, n)
		for _, arm := range named(r.field(n, "body")) {
			if p := r.field(arm, "pattern"); p != nil && strings.HasPrefix(r.text(p), "Err(") {
				if !r.fails(r.field(arm, "value"), nil) {
					r.rescue(f, r.field(n, "value"), n)
				}
				break
			}
		}
	case "let_declaration":
		if other := r.field(n, "alternative"); other != nil {
			r.add(f, gone.Thing{Kind: gone.Branch}, n)
			if strings.HasPrefix(r.text(r.field(n, "pattern")), "Ok(") {
				r.add(f, rustOther, n)
			}
			if r.fails(other, nil) {
				r.check(f, n, "let "+r.short(r.field(n, "pattern"))+" = "+r.short(r.field(n, "value")), n)
			}
		}
	case "macro_invocation":
		r.macro(f, n)
	case "call_expression":
		r.call(f, n)
	}
}

var rustWords = regexp.MustCompile(`\w+`)

// rustOther is another way to handle an error. Its root is no name, so nothing is said when
// it is gone.
var rustOther = gone.Thing{Kind: gone.Rescue, Root: "?"}

// errorOf is "Err" or "Ok" where a condition looks at a result with "if let".
func (r *rustProtection) errorOf(cond *ts.Node) string {
	if p := r.field(cond, "pattern"); r.kind(cond) == "let_condition" && p != nil {
		if m := rustResults.FindString(r.text(p)); m != "" {
			return m
		}
	}
	return ""
}

var rustResults = regexp.MustCompile(`^(Err|Ok)\(`)

func (r *rustProtection) rescue(f *gone.Function, tried, at *ts.Node) {
	if steps := r.rustSteps(tried); len(steps) > 0 && !r.test {
		r.add(f, gone.Thing{Kind: gone.Rescue, Text: "does not handle errors itself", Root: rustLast(r.rustCalled(steps[0]))}, at)
		return
	}
	r.add(f, rustOther, at)
}

func (r *rustProtection) macro(f *gone.Function, n *ts.Node) {
	name := rustLast(r.rustCalled(n))
	if r.test {
		if rustAsserts.MatchString(name) {
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		}
		if strings.HasSuffix(name, "snapshot!") {
			f.Helpers++ // it checks more than one thing
		}
		return
	}
	if !rustRefuses[name] && name != "assert_eq!" && name != "assert_ne!" {
		return
	}
	for _, c := range named(n) {
		if r.kind(c) == "token_tree" {
			end := c.EndByte() - 1
			for _, x := range c.Children() { // the condition ends at the first comma
				if !x.IsNamed() && r.text(x) == "," && x.StartByte() < end && !strings.HasPrefix(name, "assert_") {
					end = x.StartByte()
				}
			}
			r.check(f, c, strings.Join(strings.Fields(string(r.src[c.StartByte()+1:end])), " "), n)
		}
	}
}

func (r *rustProtection) call(f *gone.Function, n *ts.Node) {
	name, args, on := r.rustCalled(n), r.rustArgs(n), r.rustOn(n)
	last := rustLast(name)
	text := name
	if on != nil {
		text = last
		if s := r.short(on); !strings.ContainsAny(s, "({\"… ") {
			text = s + "." + last
		}
	}
	if r.test {
		switch {
		case last == "unwrap_err" || last == "expect_err":
			f.Asserts++
			r.add(f, gone.Thing{Kind: gone.Assert}, n)
		case last != "expect" && last != "unwrap" && rustChecks.MatchString(last):
			f.Helpers++
		}
		return
	}
	at := n
	if on != nil { // a chain has a line for each step
		at = r.field(r.rustFunction(n), "field")
	}
	r.add(f, gone.Thing{Kind: gone.Plain, Text: text}, at)
	parent := n.Parent()
	switch {
	case on != nil && rustLayers[last] && len(args) == 1:
		if what := r.short(args[0]); rustLayer.MatchString(what) {
			r.add(f, gone.Thing{Kind: gone.Call, Text: last + "(" + what + ")"}, at)
		}
	case on != nil && (last == "ok_or" || last == "ok_or_else"):
		if r.kind(parent) == "try_expression" {
			r.check(f, on, r.short(on)+"."+last+"()", at)
		}
	case on != nil && (last == "begin" && len(args) == 0 || last == "transaction"):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: "a transaction", Verb: "run in"}, at)
	case on != nil && last == "for_update":
		r.add(f, gone.Thing{Kind: gone.Lock, Text: "for_update", Verb: "call"}, at)
	case on != nil && len(args) == 0 && (last == "lock" || last == "write") && !strings.Contains(r.text(on), "std"):
		r.add(f, gone.Thing{Kind: gone.Lock, Text: "a lock on " + r.short(on), Verb: "hold"}, at)
	case rustLimits.MatchString(last):
		root := ""
		if on == nil && len(args) == 2 {
			if steps := r.rustSteps(args[1]); len(steps) > 0 {
				root = rustLast(r.rustCalled(steps[0]))
			}
		}
		r.add(f, gone.Thing{Kind: gone.Limit, Text: last, Root: root}, at)
	case last == "error_for_status":
		root := ""
		if steps := r.rustSteps(on); len(steps) > 0 {
			root = rustLast(r.rustCalled(steps[0]))
		} else {
			root = r.short(on)
		}
		r.add(f, gone.Thing{Kind: gone.Care, Text: last, Verb: "call", Root: root, Names: []string{text, last}}, at)
	case on != nil && rustElse[last], last == "catch_unwind":
		r.add(f, rustOther, n)
	case rustProtects.MatchString(last):
		r.add(f, gone.Thing{Kind: gone.Call, Text: text}, at)
	}
}

// fails reports whether a block leaves the function and says that something is wrong.
func (r *rustProtection) fails(block, cond *ts.Node) bool {
	list := r.rustStatements(block)
	if len(list) == 0 {
		return false
	}
	last := list[len(list)-1]
	switch r.kind(last) {
	case "macro_invocation":
		return rustEnds[rustLast(r.rustCalled(last))]
	case "call_expression":
		name := r.rustCalled(last)
		return name == "Err" || strings.HasSuffix(name, "process::exit") || strings.HasSuffix(name, "process::abort")
	case "return_expression":
		values := named(last)
		if len(values) > 0 && r.text(values[0]) != "None" {
			return r.text(values[0]) == "false" || r.wrong(values[0])
		}
		if len(list) == 1 {
			return cond != nil && rustMissing.MatchString(r.text(cond))
		}
		return slices.ContainsFunc(list[:len(list)-1], r.wrong)
	}
	return false
}

// rustMissing are conditions that ask for a missing value.
var rustMissing = regexp.MustCompile(`^(![\w.]+|[\w.]+\.is_none\(\))$`)

// wrong reports whether code says that something is wrong.
func (r *rustProtection) wrong(n *ts.Node) bool {
	switch kind := r.kind(n); {
	case strings.HasSuffix(kind, "identifier") && len(named(n)) == 0 && rustWrong.MatchString(r.text(n)), kind == "integer_literal" && badStatus.MatchString(r.text(n)):
		return true
	}
	return slices.ContainsFunc(named(n), r.wrong)
}

// check notes a condition after which the function ends with an error. on is the code it is
// in: a condition, a value that has to be there, or what a macro is given.
func (r *rustProtection) check(f *gone.Function, on *ts.Node, text string, at *ts.Node) {
	if r.test {
		return
	}
	var names []string
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		switch r.kind(n) {
		case "string_literal", "block", "match_block":
			return
		case "identifier", "field_identifier":
			if s := r.text(n); !rustNoName[s] && !errorName.MatchString(s) {
				names = append(names, s)
			}
		}
		for _, c := range named(n) {
			walk(c)
		}
	}
	walk(on)
	if len(names) == 0 {
		return
	}
	root := names[0]
	if r.kind(on) == "let_declaration" || r.kind(on) == "let_condition" { // the names in the pattern are new
		if value := r.field(on, "value"); value != nil {
			names = nil
			walk(value)
			if len(names) == 0 {
				return
			}
			root = names[0]
		}
	}
	text = strings.ReplaceAll(text, " .", ".") // a chain over some lines
	const longest = 80
	if s := []rune(text); len(s) > longest {
		text = string(s[:longest]) + "…"
	}
	r.add(f, gone.Thing{Kind: gone.Check, Text: text, Root: root, Names: names}, at)
}

var rustNoName = of("Some", "None", "Ok", "Err", "self", "Self")
