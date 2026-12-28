package syntax

import (
	"strconv"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/inputs"
)

// Code returns a file in the form in which values are followed through it; nil for
// languages where they are not.
func (g *Grammar) Code(path string, src []byte) (*inputs.File, error) {
	if g.lower == nil {
		return nil, nil
	}
	out := &inputs.File{Path: path, Globals: map[string]*inputs.Node{}, Parents: map[string]string{}, Types: map[string]*inputs.Type{}}
	err := g.parse(path, src, func(v *view) {
		l := &lowerer{view: v, out: out}
		l.scan(v.root)
	})
	return out, err
}

// lowerer turns the tree of a file into nodes of inputs. What it does not know becomes a
// node of its parts, whose result is of no interest.
type lowerer struct {
	*view
	out   *inputs.File
	class string // the function at hand is in
	names map[string]entries.Func
}

// imported are the imports of the file.
func (l *lowerer) imported() map[string]entries.Func {
	if l.names == nil {
		l.names = l.imports()
	}
	return l.names
}

const maxShown = 80 // runes of a condition

// shown is the source of a node in one line.
func (l *lowerer) shown(n *ts.Node) string {
	text := strings.Join(strings.Fields(l.text(n)), " ")
	if r := []rune(text); len(r) > maxShown {
		return string(r[:maxShown]) + "…"
	}
	return text
}

func (l *lowerer) at(n *ts.Node, op inputs.Op, x ...*inputs.Node) *inputs.Node {
	p := n.StartPoint()
	return &inputs.Node{Op: op, X: x, Line: int(p.Row) + 1, Col: int(p.Column) + 1, Off: int(n.StartByte())}
}

func (l *lowerer) named(n *ts.Node, op inputs.Op, name string, x ...*inputs.Node) *inputs.Node {
	out := l.at(n, op, x...)
	out.Name = name
	return out
}

func (l *lowerer) constant(n *ts.Node, text string) *inputs.Node {
	out := l.at(n, inputs.Const)
	out.Text = text
	return out
}

func (l *lowerer) compare(n *ts.Node, weak bool, x ...*inputs.Node) *inputs.Node {
	out := l.at(n, inputs.Compare, x...)
	out.Text, out.Weak = l.shown(n), weak
	return out
}

func (l *lowerer) convert(n *ts.Node, kind string, x *inputs.Node) *inputs.Node {
	out := l.at(n, inputs.Convert, x)
	out.Kind = kind
	return out
}

// node lowers an expression or a statement.
func (l *lowerer) node(n *ts.Node) *inputs.Node {
	if n == nil {
		return nil
	}
	if isComment(l.kind(n)) {
		return l.at(n, inputs.Nothing)
	}
	return l.g.lower(l, n)
}

func (l *lowerer) nodes(list []*ts.Node) []*inputs.Node {
	out := make([]*inputs.Node, 0, len(list))
	for _, n := range list {
		if !isComment(l.kind(n)) {
			out = append(out, l.node(n))
		}
	}
	return out
}

// parts lowers what is in a node that means nothing by itself.
func (l *lowerer) parts(n *ts.Node) *inputs.Node {
	return l.at(n, inputs.Nothing, l.nodes(named(n))...)
}

func (l *lowerer) block(n *ts.Node, list []*ts.Node) *inputs.Node {
	return l.at(n, inputs.Block, l.nodes(list)...)
}

// condition is an expression of which only matters whether it holds.
func (l *lowerer) condition(n *ts.Node) *inputs.Node {
	for n != nil && l.kind(n) == "parenthesized_expression" {
		list := named(n)
		if len(list) == 0 {
			return nil
		}
		n = list[0]
	}
	if n == nil {
		return nil
	}
	switch l.kind(n) {
	case "binary_expression":
		switch l.operator(n) {
		case "&&", "||", "and", "or", "xor":
			return l.at(n, inputs.Nothing, l.condition(l.field(n, "left")), l.condition(l.field(n, "right")))
		}
	case "unary_expression", "unary_op_expression":
		if l.operator(n) == "!" {
			return l.condition(l.field(n, "argument"))
		}
	case "identifier", "member_expression", "subscript_expression", "variable_name", "member_access_expression":
		return l.compare(n, true, l.node(n))
	case "assignment_expression":
		return l.node(n)
	}
	return l.node(n)
}

// comparison of two values. That with nothing says only whether there is something.
func (l *lowerer) comparison(n *ts.Node, op string) *inputs.Node {
	a, b := l.field(n, "left"), l.field(n, "right")
	weak := l.nothing(a, op) || l.nothing(b, op)
	return l.compare(n, weak, l.node(a), l.node(b))
}

func (l *lowerer) nothing(n *ts.Node, op string) bool {
	if n == nil {
		return false
	}
	switch strings.ToLower(l.text(n)) {
	case "null", "undefined", "''", `""`, "``", "0", "false", "true", "[]", "'undefined'", `"undefined"`, `"string"`, "'string'", `"object"`, "'object'", "string.empty":
		return true
	case "1":
		return op == "<" || op == ">="
	}
	return false
}

// scan finds the functions, constants and classes of a file.
func (l *lowerer) scan(n *ts.Node) {
	for _, c := range named(n) {
		l.g.found(l, c)
	}
}

// functionNode is a function that is written as a value.
func (l *lowerer) functionNode(n *ts.Node) *inputs.Node {
	out := l.at(n, inputs.Function)
	out.Fn = l.g.takes(l, n)
	return out
}

// function lowers one with its parameters.
func (l *lowerer) function(n *ts.Node, name string, params []inputs.Param) *inputs.Func {
	return &inputs.Func{Path: l.out.Path, Class: l.class, Name: name, Params: params, Body: l.node(l.field(n, "body")), Start: int(n.StartByte()), End: int(n.EndByte())}
}

// element is a part of a list by its place.
func element(i int) string { return "#" + strconv.Itoa(i) }
