package syntax

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/codeindex"
)

// Finding is something in a file that may be a mistake, as far as the syntax tells.
type Finding struct {
	// Kind is that of the marker, or "floating": a call whose result is dropped. Whether
	// that is a promise is for the caller to find out.
	Kind string
	Line int
	// Col is that of the called name, for "floating".
	Col  int
	Text string
	// Helped: it is no news if the code calls a helper of tests, which may do what is missing.
	Helped bool
	// Unless is the name of a class: it is no news if the repository has it.
	Unless string
}

// Findings lists calls whose result is dropped, effects of hooks that are not undone, and
// what else the language knows to look for.
func (g *Grammar) Findings(path string, src []byte) ([]Finding, error) {
	var out []Finding
	err := g.parse(path, src, func(v *view) {
		var walk func(n *ts.Node)
		walk = func(n *ts.Node) {
			kind := v.kind(n)
			// A call that is a statement of its own: some grammars wrap it, some do not.
			if field, ok := v.g.calls[kind]; ok && v.dropped(n) && v.kind(v.field(n, field)) != "await_expression" {
				if name := v.calledName(v.field(n, field)); name != nil {
					p := name.StartPoint()
					out = append(out, Finding{Kind: "floating", Line: int(p.Row) + 1, Col: int(p.Column) + 1, Text: v.text(name)})
				}
			}
			if f, ok := v.g.calls[kind]; ok && len(v.g.hooks) > 0 {
				if name := v.calledName(v.field(n, f)); name != nil && v.g.hooks[v.text(name)] {
					if started := v.unstopped(n); started != "" {
						p := n.StartPoint()
						out = append(out, Finding{Kind: codeindex.ResourcesKind.ID, Line: int(p.Row) + 1, Text: v.text(name) + " calls " + started + " and returns nothing that undoes it: it runs again after every change of its dependencies, and on unmount it keeps going"})
					}
				}
			}
			for _, c := range named(n) {
				walk(c)
			}
		}
		walk(v.root)
		if v.g.marks != nil {
			out = append(out, v.g.marks(v, path)...)
		}
	})
	return out, err
}

// statement reports whether an expression stands as a statement of its own.
func (v *view) statement(n *ts.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	switch v.kind(p) {
	case "expression_statement":
		return len(named(p)) == 1
	case "block", "module":
		return true
	}
	return false
}

// dropped reports whether nothing uses the value of a call.
func (v *view) dropped(n *ts.Node) bool {
	if p := n.Parent(); v.g.id == "rs" { // the last expression of a block is its value
		return p != nil && (v.kind(p) == "expression_statement" || v.rustDrops(p))
	}
	return v.statement(n)
}

// unstopped returns what a hook starts in its function, if that function returns
// nothing.
func (v *view) unstopped(call *ts.Node) string {
	args := named(v.field(call, "arguments"))
	if len(args) == 0 {
		return ""
	}
	fn := v.function(args[0])
	body := v.body(fn)
	if body == nil || v.kind(body) != "statement_block" {
		return "" // an arrow with an expression returns that
	}
	started := ""
	var walk func(n *ts.Node, top bool)
	walk = func(n *ts.Node, top bool) {
		kind := v.kind(n)
		if top && kind == "return_statement" && len(named(n)) > 0 {
			started = "-"
			return
		}
		if v.function(n) == n {
			return // a function of its own
		}
		if f, ok := v.g.calls[kind]; ok && started == "" {
			if name := v.calledName(v.field(n, f)); name != nil && v.g.starts[v.text(name)] {
				started = v.text(name)
			}
		}
		for _, c := range named(n) {
			walk(c, top && (kind == "statement_block" || strings.HasSuffix(kind, "_statement") && kind != "expression_statement"))
		}
	}
	for _, c := range named(body) {
		walk(c, true)
		if started == "-" {
			return ""
		}
	}
	return started
}
