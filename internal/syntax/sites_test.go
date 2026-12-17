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
		name = name[:strings.IndexFunc(name, func(r rune) bool { return !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') })]
		got = append(got, fmt.Sprintf("%d:%d %s %s", s.Line, s.Col, name, s.When))
	}
	want := []string{"3:13 save if order.paid", "5:11 notify if not order.paid", "7:17 Store ", "8:11 Layout ", "8:26 List "}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
