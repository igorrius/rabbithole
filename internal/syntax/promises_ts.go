package syntax

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// What callers of a function in TypeScript and JavaScript rely on: its parameters, what
// it returns, whether it returns a promise, and whether it throws.

var promiseOf = regexp.MustCompile(`^Promise(?:Like)?<(.*)>$`)

func promisesTS(r *reader, name string, fn, body *ts.Node) []codeindex.Fact {
	var out []codeindex.Fact
	add := func(kind, text string, at *ts.Node) {
		out = append(out, codeindex.Fact{Kind: kind, Text: text, Line: firstRow(at) + 1})
	}
	for _, p := range r.parameters(fn) {
		text := p.name
		if p.optional {
			text += "?"
		}
		add(codeindex.FactParam, text+" "+p.typ, p.at)
	}

	result := codeindex.Unknown
	if t := r.field(fn, "return_type"); t != nil {
		result = oneLine(strings.TrimLeft(r.text(t), ": "))
		if m := promiseOf.FindStringSubmatch(result); m != nil {
			result = m[1]
			add(codeindex.FactAsync, "", t)
		}
		rest, had := codeindex.WithoutAlternatives(result, "null", "undefined")
		if result = rest; rest != "" {
			for _, h := range had {
				add(codeindex.FactNil, h, t)
			}
		}
	}
	add(codeindex.FactResult, result, fn)

	// An element is what a component returns; null is an element that shows nothing.
	component := name != "" && unicode.IsUpper([]rune(name)[0])
	told := map[string]bool{}
	once := func(kind, text string, at *ts.Node) {
		if !told[kind+text] {
			told[kind+text] = true
			add(kind, text, at)
		}
	}
	var empty []*ts.Node // returns without a value
	values := false
	var walk func(n *ts.Node, caught bool)
	walk = func(n *ts.Node, caught bool) {
		if r.function(n) == n || r.g.decls[r.kind(n)].holds {
			return // it runs on its own
		}
		switch r.kind(n) {
		case "throw_statement":
			if !caught {
				once(codeindex.FactStop, "throw an error", n)
			}
		case "return_statement":
			list := named(n)
			switch {
			case result != codeindex.Unknown || component:
			case len(list) == 0:
				empty = append(empty, n)
			case r.text(list[0]) == "null" || r.text(list[0]) == "undefined":
				once(codeindex.FactNil, r.text(list[0]), n)
				values = true
			default:
				values = true
			}
		case "try_statement":
			for _, c := range named(n) {
				walk(c, caught || r.field(n, "handler") != nil && same(c, r.field(n, "body")))
			}
			return
		case "function_declaration", "generator_function_declaration", "method_definition":
			return
		}
		for _, c := range named(n) {
			walk(c, caught)
		}
	}
	if body != nil && r.function(body) != body {
		walk(body, false)
	}
	if values && len(empty) > 0 {
		once(codeindex.FactNil, "undefined", empty[0])
	}
	return out
}

type parameter struct {
	name, typ string
	optional  bool
	at        *ts.Node
}

func (r *reader) parameters(fn *ts.Node) []parameter {
	if p := r.field(fn, "parameter"); p != nil { // x => …
		return []parameter{{name: r.text(p), typ: codeindex.Unknown, at: p}}
	}
	var out []parameter
	for _, c := range named(r.field(fn, "parameters")) {
		kind := r.kind(c)
		if kind != "required_parameter" && kind != "optional_parameter" {
			continue
		}
		pattern := r.field(c, "pattern")
		if pattern == nil {
			continue
		}
		p := parameter{name: strings.Join(strings.Fields(r.text(pattern)), ""), typ: codeindex.Unknown, at: c}
		if p.name == "this" {
			continue
		}
		p.optional = kind == "optional_parameter" || r.field(c, "value") != nil || r.kind(pattern) == "rest_pattern"
		if strings.ContainsAny(p.name, "{[") {
			p.name = "{}" // what is taken out of it is no business of the caller
		}
		if t := r.field(c, "type"); t != nil {
			p.typ = oneLine(strings.TrimLeft(r.text(t), ": "))
		}
		out = append(out, p)
	}
	return out
}

// Touched returns the lines with the names of the calls that a change has written in
// part: a call may take many lines, and its place is that of its name.
func (g *Grammar) Touched(path string, src []byte, added map[int]bool) []int {
	var out []int
	_ = g.parse(path, src, func(v *view) { // a file that cannot be read has no calls
		var touched func(n *ts.Node) bool
		touched = func(n *ts.Node) bool {
			if v.function(n) == n {
				n = v.headOf(n)
			}
			list := named(n)
			if len(list) == 0 || firstRow(n) == lastRow(n) {
				for row := firstRow(n); row <= lastRow(n); row++ {
					if added[row+1] {
						return true
					}
				}
				return false
			}
			return slices.ContainsFunc(list, touched)
		}
		var walk func(n *ts.Node)
		walk = func(n *ts.Node) {
			if f, ok := v.g.calls[v.kind(n)]; ok {
				called, args := v.field(n, f), v.field(n, "arguments")
				if list := named(n); f == "" && len(list) > 0 { // "new" of PHP
					called = list[0]
					if last := list[len(list)-1]; v.kind(last) == "arguments" {
						args = last
					}
				}
				if name := v.calledName(called); name != nil && !added[firstRow(name)+1] {
					if args == nil && strings.HasPrefix(v.kind(n), "jsx_") {
						args = n
					}
					if args != nil && touched(args) {
						out = append(out, firstRow(name)+1)
					}
				}
			}
			for _, c := range named(n) {
				walk(c)
			}
		}
		walk(v.root)
	})
	return out
}

// headOf returns the parameters of a function, which stand for it: what is in its body
// is no part of the call it is given to.
func (v *view) headOf(fn *ts.Node) *ts.Node {
	if p := cmpNode(v.field(fn, "parameters"), v.field(fn, "parameter")); p != nil {
		return p
	}
	return fn
}

// callAt returns the call with its name at a place, or nil.
func (v *view) callAt(line, col int) *ts.Node {
	var find func(n *ts.Node) *ts.Node
	find = func(n *ts.Node) *ts.Node {
		if firstRow(n) > line-1 || lastRow(n) < line-1 {
			return nil
		}
		for _, c := range named(n) {
			if found := find(c); found != nil {
				return found
			}
		}
		if f, ok := v.g.calls[v.kind(n)]; ok && (f == "function" || v.g.typed) {
			if name := v.calledName(v.field(n, f)); name != nil && firstRow(name) == line-1 && int(name.StartPoint().Column) == col-1 {
				return n
			}
		}
		return nil
	}
	return find(v.root)
}

// Unwaited reports whether the code uses the result of the call with its name at a place
// as if it were no promise.
func (g *Grammar) Unwaited(path string, src []byte, line, col int) bool {
	unwaited := false
	_ = g.parse(path, src, func(v *view) { // nothing is said of a file that cannot be read
		call := v.callAt(line, col)
		if call == nil {
			return
		}
		at, p := call, call.Parent()
		for p != nil && (v.kind(p) == "parenthesized_expression" || v.kind(p) == "non_null_expression" || v.kind(p) == "as_expression") {
			if up := p.Parent(); up != nil && strings.HasSuffix(v.kind(up), "_statement") && v.kind(up) != "expression_statement" && v.kind(up) != "return_statement" {
				unwaited = true // if (check(x))
				return
			}
			at, p = p, p.Parent()
		}
		if p == nil {
			return
		}
		switch {
		case v.g.typed: // the compiler finds every other use
			unwaited = v.kind(p) == "expression_statement" || v.rustDrops(p)
			return
		case v.g.id == "py":
			unwaited = v.unwaitedPY(at, p)
			return
		}
		switch v.kind(p) {
		case "expression_statement", "binary_expression", "subscript_expression", "template_substitution", "spread_element", "for_in_statement":
			unwaited = true
		case "unary_expression":
			unwaited = !strings.HasPrefix(v.text(p), "void")
		case "ternary_expression":
			unwaited = same(at, v.field(p, "condition"))
		case "member_expression":
			switch v.text(v.field(p, "property")) {
			case "then", "catch", "finally":
			default:
				unwaited = true
			}
		case "variable_declarator":
			name := v.field(p, "name")
			if name == nil {
				return
			}
			if v.kind(name) != "identifier" {
				unwaited = true // { id } of a promise
				return
			}
			// It may be waited for later, or handed on.
			later := regexp.MustCompile(`\b(await|return|yield)\s+` + regexp.QuoteMeta(v.text(name)) + `\b|\b` + regexp.QuoteMeta(v.text(name)) + `\s*(\??\.(then|catch|finally)\b|[,)\]}])`)
			unwaited = !later.Match(v.src[p.EndByte():])
		}
	})
	return unwaited
}

func same(a, b *ts.Node) bool {
	return a != nil && b != nil && a.StartByte() == b.StartByte() && a.EndByte() == b.EndByte()
}
