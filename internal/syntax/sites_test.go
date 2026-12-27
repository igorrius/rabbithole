package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestSites(t *testing.T) {
	const src = `export function Page({ order }: Props) {
  if (order.paid) {
    this.db.save(order);
  } else {
    await notify<Order>(order)!;
  }
  const s = new Store();
  return <Layout><Orders.List items={x} /></Layout>;
}
`
	g, _ := For("a.tsx")
	sites, err := g.Sites("a.tsx", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sites {
		name := src[s.Off:]
		name = name[:strings.IndexFunc(name, func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') })]
		got = append(got, fmt.Sprintf("%d:%d %s %s", s.Line, s.Col, name, s.When))
	}
	want := []string{"3:13 save if order.paid", "5:11 notify if not order.paid", "7:17 Store ", "8:11 Layout ", "8:26 List "}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Names of what is called, in the ways only one language has.
func TestCalledNames(t *testing.T) {
	for path, c := range map[string]struct{ src, want string }{
		"A.java": {"class A { void f() { this.svc.<String>find(x).trim(); new shop.Orders<String>(1); super.c(); list.map(Orders::save).map(this::own); } }", "map map trim find Orders c save own"},
		"a.php":  {"<?php\nnew Shop (1); new \\App\\Orders (2); new static (); new class (1) {}; \\App\\save (1); $x->put (1); X::of (1);\n", "Shop Orders static save put of"},
		"A.cs":   {"class A { async Task F() { await store?.Find<int>(id)!; new Shop.Order<int>(1); base.Add(); a.B().C(); } }", "Find Order Add C B"},
	} {
		g, _ := For(path)
		sites, err := g.Sites(path, []byte(c.src))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range sites {
			got = append(got, c.src[s.Off:s.Off+strings.IndexAny(c.src[s.Off:], "(<) ")])
		}
		slices.Sort(got)
		want := strings.Fields(c.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, not %q", path, got, want)
		}
	}
}

func TestFunctionAt(t *testing.T) {
	src := "app.get('/a', (req) => 1);\napp.get('/b', wrap(async (req) => 2));\napp.get('/c', pipe((a) => 3, (b) => 4));\napp.get('/d', named);\n"
	g, _ := For("a.ts")
	for at, want := range map[string]string{"(req) => 1": "(req) => 1", "wrap(": "async (req) => 2", "pipe(": "", "named": ""} {
		span, ok := g.FunctionAt("a.ts", []byte(src), strings.Index(src, at))
		if got := src[span.Start:span.End]; ok != (want != "") || got != want {
			t.Errorf("%s: %q %v", at, got, ok)
		}
	}
}
