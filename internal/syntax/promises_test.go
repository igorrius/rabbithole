package syntax

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPromises(t *testing.T) {
	for src, want := range map[string]string{
		`function f(a: string, b?: number, c = 1, ...d: X[]): A {}`:                  `param ...d? X[]|param a string|param b? number|param c? ?|result A`,
		`function f({ id }: P, x) {}`:                                                `param x ?|param {} P|result ?`,
		`const f = x => x + 1;`:                                                      `param x ?|result ?`,
		`async function f(): Promise<A | null> {}`:                                   `async|nil null|result A`,
		`function f(): Promise<A> { return g(); }`:                                   `async|result A`,
		`function f(): void | undefined {}`:                                          `nil undefined|result void`,
		`function f() { if (a) return null; return b; }`:                             `nil null|result ?`,
		`function f() { if (a) return; return b; }`:                                  `nil undefined|result ?`,
		`function f() { if (a) return; b(); }`:                                       `result ?`,
		`function F() { if (a) return null; return <A/>; }`:                          `result ?`, // a component
		`function f(): A { throw new E(); }`:                                         `result A|stop throw an error`,
		`function f(): A { try { throw new E(); } catch { return b; } }`:             `result A`,
		`function f(): A { try { b(); } finally { c(); } throw e; }`:                 `result A|stop throw an error`,
		`function f(): A { g(() => { throw new E(); }); function h() { throw 1; } }`: `result A`,
	} {
		g, _ := For("a.tsx")
		file, err := g.Read("a.tsx", "a.tsx", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range file.Decls[0].Facts {
			if slices.Contains([]string{"param", "result", "nil", "stop", "async"}, f.Kind) {
				got = append(got, strings.TrimSpace(f.Kind+" "+f.Text))
			}
		}
		slices.Sort(got)
		if s := strings.Join(slices.Compact(got), "|"); s != want {
			t.Errorf("%s\ngot  %s\nwant %s", src, s, want)
		}
	}
}

func TestUnwaited(t *testing.T) {
	g, _ := For("a.ts")
	for src, want := range map[string]bool{
		`f();`: true, `await f();`: false, `void f();`: false, `if (f()) {}`: true, `if (!f()) {}`: true, `while (f()) {}`: true,
		`f().then(x);`: false, `f().id;`: true, `f().catch(x);`: false, `g(f());`: false, `[f()];`: false,
		`const a = f(); await a;`: false, `const a = f(); return a;`: false, `const a = f(); g(a);`: false, `const a = f(); a.id;`: true, `const { id } = f();`: true,
		`const x = f() ? 1 : 2;`: true, `const x = a ? f() : 2;`: false, `const g = () => f();`: false, `f() + 1;`: true, "`${f()}`;": true,
	} {
		col := strings.Index(src, "f()") + 1
		if got := g.Unwaited("a.ts", []byte(src), 1, col); got != want {
			t.Errorf("%s: %v", src, got)
		}
	}
}

func TestTouched(t *testing.T) {
	const src = `save(
  a,
  b,
);
run(() => {
  inner();
});
one(a);
`
	g, _ := For("a.ts")
	for line, want := range map[int]string{3: "[1]", 6: "[]", 8: "[]"} {
		if got := fmt.Sprint(g.Touched("a.ts", []byte(src), map[int]bool{line: true})); got != want {
			t.Errorf("line %d: %s", line, got)
		}
	}
}

func TestOutside(t *testing.T) {
	g, _ := For("a.ts")
	for _, tt := range []struct {
		path, name, text string
		want             bool
	}{
		{"src/a.ts", "help", "export function help() {}", false},
		{"src/a.tsx", "default", "export default function A() {}", true},
		{"app/orders.tsx", "loader", "export async function loader() {}", true},
		{"src/a.ts", "loader", "function loader() {}", false},
		{"vite.config.ts", "x", "export const x = 1", true},
		{"src/a.ts", "same", "export const same: Same<A, B> = true;", true},
		{"src/a.ts", "on", "export const on = true;", false},
	} {
		if got := g.Outside(tt.path, tt.name, tt.text); got != tt.want {
			t.Errorf("%s %s: %v", tt.path, tt.text, got)
		}
	}
}
