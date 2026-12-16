package structure

import (
	"context"
	"path"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
)

type source struct{ base, head map[string]string }

func (source) Export(context.Context, string) error { return nil }

func (s source) Files(_ context.Context, want func(string) bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	for p, text := range s.head {
		if want(p) {
			out[p] = []byte(text)
		}
	}
	return out, nil
}

func (s source) BaseFiles(_ context.Context, dir string, want func(string) bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	for p, text := range s.base {
		if path.Dir(p) == dir && want(p) {
			out[p] = []byte(text)
		}
	}
	return out, nil
}

func load(t *testing.T, id string, s source) *Analyzer {
	t.Helper()
	for _, l := range lang.All() {
		if l.ID == id {
			a := New(l)
			st, err := a.Load(context.Background(), s, func(analyzer.Progress) {})
			if err != nil || st.Mode != analyzer.ModeStructure {
				t.Fatalf("%+v %v", st, err)
			}
			return a
		}
	}
	t.Fatalf("no language %s", id)
	return nil
}

const orders = `export class Orders {
  list() { return 1; }
  save(o) {
    if (o) { this.db.put(o); }
    return o;
  }
}
export function total(o) {
  return o.price;
}
`

func TestChangedSymbols(t *testing.T) {
	head := strings.Replace(orders, "this.db.put(o);", "this.db.put(o, 1);", 1)
	head = strings.Replace(head, "export function total(o) {\n  return o.price;\n}\n", "export function sum(o) {\n  return o.price;\n}\n", 1)
	s := source{base: map[string]string{"old/orders.ts": orders}, head: map[string]string{"web/orders.ts": head, "node_modules/x/i.ts": "function no() { return 1 }", "a.py": "def f(): pass"}}
	a := load(t, "ts", s)
	if len(a.Decls.Files) != 1 {
		t.Errorf("read %d files", len(a.Decls.Files))
	}
	files, err := diffparse.Parse([]byte(`diff --git a/old/orders.ts b/web/orders.ts
similarity index 80%
rename from old/orders.ts
rename to web/orders.ts
--- a/old/orders.ts
+++ b/web/orders.ts
@@ -4 +4 @@
-    if (o) { this.db.put(o); }
+    if (o) { this.db.put(o, 1); }
@@ -8 +8 @@
-export function total(o) {
+export function sum(o) {
`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.ChangedSymbols(context.Background(), files)
	if err != nil {
		t.Fatal(err)
	}
	var text []string
	for _, c := range got {
		text = append(text, string(c.Change)+" "+c.Name)
	}
	// The class itself is as it was: only its method has changed.
	if want := "modified Orders.save, deleted total, added sum"; strings.Join(text, ", ") != want && strings.Join(text, ", ") != "deleted total, modified Orders.save, added sum" {
		t.Errorf("%q", text)
	}
	m := a.Measures(got)
	if x := m["ts:web/orders.ts#Orders.save"]; x.Branches != 1 || x.Untested {
		t.Errorf("%+v", x)
	}
}

func TestNavigationWithoutCalls(t *testing.T) {
	a := load(t, "ts", source{head: map[string]string{"web/orders.ts": orders}})
	if s := a.Find("sav", 5); len(s) != 1 || s[0].Name != "Orders.save" {
		t.Errorf("%+v", s)
	}
	if s, ok := a.At("web/orders.ts", 4); !ok || s.Name != "Orders.save" {
		t.Errorf("%+v", s)
	}
	if s := a.Resolve("save", "ts:web/orders.ts#total"); len(s) != 1 || s[0].Name != "Orders.save" {
		t.Errorf("%+v", s)
	}
	for id := range a.Decls.Syms {
		if len(a.Callees(id))+len(a.Callers(id)) > 0 {
			t.Errorf("%s has edges", id)
		}
	}
}

func TestSimilar(t *testing.T) {
	const body = `(list) { let s = 0; for (const o of list) { if (o.paid) { s += o.price * 120; } } report("the sum", s); return s; }`
	a := load(t, "ts", source{head: map[string]string{"a.ts": "function sumOrders" + body, "b.ts": "function sumInvoices" + body, "c.ts": "function other(a) { while (a.next()) { a.skip('x9'); } return a.done; }"}})
	if s := a.Similar("ts:a.ts#sumOrders", 3); len(s) != 1 || s[0].Symbol.Name != "sumInvoices" {
		t.Errorf("%+v", s)
	}
}

func TestFileThatCannotBeRead(t *testing.T) {
	a := New(lang.All()[1])
	st, err := a.Load(context.Background(), source{head: map[string]string{"big.ts": strings.Repeat("f(1);\n", 200000), "ok.ts": "function ok() { return 1 }"}}, func(analyzer.Progress) {})
	if err != nil || len(st.Problems) != 1 || st.Problems[0].Package != "big.ts" || len(a.Decls.Files) != 1 {
		t.Errorf("%+v %v", st, err)
	}
}
