package syntax

import (
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/igorrius/rabbithole/internal/entries"
)

// phpFacts finds static calls of imported classes, with those chained to them, and
// attributes. In Route::prefix('a')->group(function () { Route::get('b', …); }) the
// call of get is within prefix and group.
func (f *facter) phpFacts(calls map[entries.Func]bool) []entries.Fact {
	var out []entries.Fact
	var walk func(n *ts.Node, within []entries.Call)
	walk = func(n *ts.Node, within []entries.Call) {
		kind := f.kind(n)
		if isComment(kind) {
			return
		}
		if chain, class := f.chain(n); len(chain) > 0 {
			var made []entries.Call
			var asked []*ts.Node // of the calls of interest, those of made
			for _, c := range chain {
				if fn := (entries.Func{Pkg: class.Pkg, Recv: class.Name, Name: f.text(f.field(c, "name"))}); calls[fn] {
					made, asked = append(made, *f.call(fn, c)), append(asked, c)
				}
			}
			for i, c := range asked {
				fact := entries.Fact{ID: f.id(c), Kind: entries.FactCall, At: f.place(c), Within: join(within, made[:i])}
				if c != chain[0] { // all of the chain begin at the same place
					name := f.field(c, "name")
					fact.ID, fact.At = f.id(name), f.place(name)
				}
				call := made[i]
				call.Then = made[i+1:]
				fact.Call = &call
				out = append(out, fact)
			}
			before := 0
			for _, c := range chain {
				if before < len(asked) && asked[before] == c {
					before++
				}
				walk(f.field(c, "arguments"), join(within, made[:before]))
			}
			return
		}
		if kind == "attribute" { // #[Route('/x')] stands above a method
			if fn, ok := f.imports[f.text(f.field(n, "name"))]; ok && calls[fn] {
				fact := entries.Fact{ID: f.id(n), Kind: entries.FactCall, At: f.place(n), Call: f.call(fn, n)}
				if p := n.Parent(); p != nil && p.Parent() != nil && p.Parent().Parent() != nil {
					if name := f.field(p.Parent().Parent(), "name"); name != nil {
						fact.Decorates = &entries.Value{ID: f.id(name), Text: f.text(name)}
					}
				}
				out = append(out, fact)
			}
		}
		for _, c := range named(n) {
			walk(c, within)
		}
	}
	walk(f.root, nil)
	return out
}

func join(a, b []entries.Call) []entries.Call {
	if len(b) == 0 {
		return a
	}
	return append(a[:len(a):len(a)], b...)
}

// chain returns the calls of Route::a()->b()->c() in this order, if the class is an
// imported one.
func (f *facter) chain(n *ts.Node) ([]*ts.Node, entries.Func) {
	var out []*ts.Node
	for ; n != nil && f.kind(n) == "member_call_expression"; n = f.field(n, "object") {
		out = append(out, n)
	}
	if n == nil || f.kind(n) != "scoped_call_expression" {
		return nil, entries.Func{}
	}
	class, ok := f.imports[f.text(f.field(n, "scope"))]
	if !ok || class.Name == "*" {
		return nil, entries.Func{}
	}
	out = append(out, n)
	slices.Reverse(out)
	return out, class
}

// phpImports reads "use A\\B\\C as D;": D, or C, stands for class C of namespace A\\B.
func (v *view) phpImports(out map[string]entries.Func) {
	var walk func(n *ts.Node)
	walk = func(n *ts.Node) {
		for _, c := range named(n) {
			switch v.kind(c) {
			case "namespace_use_clause":
				list := named(c)
				if len(list) == 0 {
					continue
				}
				full := strings.TrimPrefix(v.text(list[0]), "\\")
				i := strings.LastIndexByte(full, '\\')
				local := full[i+1:]
				if len(list) > 1 {
					local = v.text(list[len(list)-1])
				}
				out[local] = entries.Func{Pkg: full[:max(i, 0)], Name: full[i+1:]}
			case "namespace_use_declaration", "namespace_definition", "compound_statement", "namespace_use_group":
				walk(c)
			}
		}
	}
	walk(v.root)
}
