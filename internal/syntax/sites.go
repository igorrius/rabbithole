package syntax

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"
)

// Site is a place where code calls something by name: a call, "new", or an element
// such as <OrderForm/>. Line and Col are those of the name, Off its byte offset.
type Site struct {
	Line, Col, Off int
	// When says under which conditions it runs, such as "if (order.paid)".
	When string
}

// Sites lists the calls of a file in source order.
func (g *Grammar) Sites(path string, src []byte) ([]Site, error) {
	var out []Site
	err := g.parse(path, src, func(v *view) {
		var walk func(n *ts.Node, when []string)
		walk = func(n *ts.Node, when []string) {
			kind := v.kind(n)
			if isComment(kind) {
				return
			}
			if f, ok := v.g.calls[kind]; ok {
				called := v.field(n, f)
				if list := named(n); f == "" && len(list) > 0 {
					called = list[0]
				}
				if name := v.calledName(called); name != nil {
					p := name.StartPoint()
					out = append(out, Site{Line: int(p.Row) + 1, Col: int(p.Column) + 1, Off: int(name.StartByte()), When: strings.Join(when, ", ")})
				}
			}
			if list := named(n); kind == "method_reference" && len(list) > 1 { // Orders::save of Java
				name := list[len(list)-1]
				p := name.StartPoint()
				out = append(out, Site{Line: int(p.Row) + 1, Col: int(p.Column) + 1, Off: int(name.StartByte()), When: strings.Join(when, ", ")})
			}
			if kind == "token_tree" { // what a macro of Rust is given is not read as code
				for _, name := range v.macroCalls(n) {
					p := name.StartPoint()
					out = append(out, Site{Line: int(p.Row) + 1, Col: int(p.Column) + 1, Off: int(name.StartByte()), When: strings.Join(when, ", ")})
				}
			}
			for _, c := range named(n) {
				walk(c, v.condition(n, c, when))
			}
		}
		walk(v.root, nil)
	})
	return out, err
}

// macroCalls finds "name(" among the tokens a macro is given.
func (v *view) macroCalls(n *ts.Node) []*ts.Node {
	var out []*ts.Node
	var before *ts.Node
	for _, c := range n.Children() {
		if c == nil {
			continue
		}
		if before != nil && v.kind(before) == "identifier" && v.kind(c) == "token_tree" && strings.HasPrefix(v.text(c), "(") {
			out = append(out, before)
		}
		before = c
	}
	return out
}

// calledName returns the name in what is called: "save" of this.db.save.
func (v *view) calledName(n *ts.Node) *ts.Node {
	for n != nil {
		kind := v.kind(n)
		if m, ok := v.g.members[kind]; ok {
			n = v.field(n, m[1])
			continue
		}
		switch {
		// "await f<T>()" is read as a call of "await f".
		case kind == "parenthesized_expression" || kind == "non_null_expression" || kind == "await_expression" || kind == "generic_name" || kind == "generic_function" || kind == "generic_type" || kind == "instantiation_expression":
			list := named(n)
			if len(list) == 0 {
				return nil
			}
			n = list[0]
		case kind == "conditional_access_expression": // store?.Find of C#
			list := named(n)
			if len(list) == 0 {
				return nil
			}
			n = list[len(list)-1]
		case kind == "scoped_type_identifier" || kind == "qualified_name": // shop.Orders of Java and \Shop\Orders of PHP have no fields
			list := named(n)
			if len(list) == 0 {
				return nil
			}
			n = list[len(list)-1]
		case v.pieceOf(n) == "name" && kind != "this" && kind != "self":
			return n
		default:
			return nil
		}
	}
	return nil
}

// condition is what holds for a child: within the consequence of an if, the
// condition of it.
func (v *view) condition(parent, child *ts.Node, when []string) []string {
	kind := v.kind(parent)
	if !strings.HasPrefix(kind, "if_") && kind != "if_statement" {
		return when
	}
	cond := v.field(parent, "condition")
	if cond == nil || child == cond || child.StartByte() < cond.EndByte() {
		return when
	}
	text := strings.Trim(oneLine(v.text(cond)), "()")
	if alt := v.field(parent, "alternative"); alt != nil && child.StartByte() >= alt.StartByte() {
		text = "not " + text
	}
	if len(text) > maxWhen {
		return when
	}
	return append(when[:len(when):len(when)], "if "+text)
}

const maxWhen = 120

// Span of code in a file; lines and columns from 1, offsets in bytes.
type Span struct {
	Start, End          int
	Line, Col, LastLine int
}

// wrapped returns the only function a call is given, as in asyncHandler(async (req, res)
// => {…}): that is what handles the request, and the call only adds to it.
func (v *view) wrapped(n *ts.Node) *ts.Node {
	if v.kind(n) != "call_expression" {
		return nil
	}
	var out *ts.Node
	for _, a := range named(v.field(n, "arguments")) {
		if f := v.function(a); f == a {
			if out != nil {
				return nil
			}
			out = a
		}
	}
	return out
}

// FunctionAt returns the function written at an offset, such as a handler given as
// an arrow function.
func (g *Grammar) FunctionAt(path string, src []byte, off int) (Span, bool) {
	var out Span
	found := false
	if off < 0 || off >= len(src) || len(src) > MaxSize {
		return out, false
	}
	err := g.parse(path, src, func(v *view) {
		n := v.root.NamedDescendantForByteRange(uint32(off), uint32(off))
		for ; n != nil; n = n.Parent() {
			if int(n.StartByte()) != off {
				return
			}
			fn := v.function(n)
			if fn == nil {
				fn = v.wrapped(n)
			} else if fn != n {
				fn = nil
			}
			if fn != nil {
				n, off := fn, int(fn.StartByte())
				p := n.StartPoint()
				out, found = Span{Start: off, End: int(n.EndByte()), Line: int(p.Row) + 1, Col: int(p.Column) + 1, LastLine: lastRow(n) + 1}, true
				return
			}
		}
	})
	return out, err == nil && found
}
