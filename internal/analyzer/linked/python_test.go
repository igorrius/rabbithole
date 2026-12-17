package linked

import (
	"os"
	"slices"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/tools"
)

var service = files{
	"pyproject.toml":   "[project]\nname = \"shop\"\n",
	"shop/__init__.py": "",
	"shop/orders.py": `from typing import Protocol


class Store(Protocol):
    def put(self, o: int) -> None: ...


class Memory:
    def put(self, o: int) -> None:
        pass


def save(s: Store, o: int) -> None:
    if o > 0:
        s.put(check(o))


def check(o: int) -> int:
    return o
`,
	"shop/main.py":         "from shop.orders import Memory, save\n\n\ndef main() -> None:\n    save(Memory(), 1)\n\n\nif __name__ == \"__main__\":\n    main()\n",
	"tests/test_orders.py": "from shop.orders import Memory, save\n\n\ndef test_saves():\n    save(Memory(), 1)\n",
}

func TestPython(t *testing.T) {
	py, _ := lang.Of("a.py")
	home := os.Getenv("RABBITHOLE_HOME")
	if _, err := tools.Find(t.Context(), py.Server.Tool, home, os.Getenv("RABBITHOLE_TY"), ""); err != nil {
		t.Skipf("ty is not there: %v", err)
	}
	a := New(py, Config{Home: home, CacheDir: t.TempDir(), Program: os.Getenv("RABBITHOLE_TY"), Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	st, err := a.Load(t.Context(), service, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", st)
	var calls []string
	for _, e := range a.Callees("py:shop/orders.py#save") {
		calls = append(calls, string(e.To)+" "+string(e.Kind)+" "+e.When)
	}
	t.Logf("%q", calls)
	if !slices.Contains(calls, "py:shop/orders.py#check call if o > 0") {
		t.Errorf("%q", calls)
	}
	var callers []string
	for _, e := range a.Callers("py:shop/orders.py#save") {
		callers = append(callers, string(e.From))
	}
	if !slices.Contains(callers, "py:shop/main.py#main") {
		t.Errorf("%q", callers)
	}
	if want := []string{"py:shop/orders.py#check call if o > 0"}; !slices.Equal(calls, want) {
		t.Errorf("a method of a Protocol is no code: %q", calls)
	}
	var entries []string
	for _, e := range a.EntryPoints() {
		entries = append(entries, string(e.Kind)+" "+e.Label)
	}
	slices.Sort(entries)
	if want := []string{"main shop/main.py", "test test_saves"}; !slices.Equal(entries, want) {
		t.Errorf("%q", entries)
	}
	if s, ok := a.Definition("shop/main.py", 5, 6); !ok || s.ID != "py:shop/orders.py#save" {
		t.Errorf("%+v", s)
	}
	_ = analyzer.EdgeCall
}
