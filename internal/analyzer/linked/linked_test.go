package linked

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/lang"
	"github.com/igorrius/rabbithole/internal/modules"
	"github.com/igorrius/rabbithole/internal/routes"
	"github.com/igorrius/rabbithole/internal/tools"
)

type files map[string]string

func (f files) Export(_ context.Context, dir string) error {
	for p, text := range f {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (f files) Files(_ context.Context, want func(string) bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	for p, text := range f {
		if want(p) {
			out[p] = []byte(text)
		}
	}
	return out, nil
}

func (files) BaseFiles(context.Context, string, func(string) bool) (map[string][]byte, error) {
	return nil, nil
}

var shop = files{
	"tsconfig.json": `{"compilerOptions": {"jsx": "react-jsx", "strict": true}}`,
	"src/main.tsx":  "import { createRoot } from \"react-dom/client\";\nimport { App } from \"./App\";\n\ncreateRoot(document.body).render(<App />);\n",
	"src/App.tsx": `import { save, Store } from "./orders";

export function App() {
  const store: Store = { put(o: number) { console.log(o); } };
  return <button onClick={() => save(store, 1)}>Ї Save</button>;
}
`,
	"src/orders.ts": `export interface Store {
  put(o: number): void;
}

/** Saves an order. */
export function save(s: Store, o: number) {
  if (o > 0) {
    s.put(check(o));
  }
}

function check(o: number): number {
  return o;
}

export function unused(x: any) {
  return x.whatever();
}
`,
	"src/memory.ts":      "import { Store } from \"./orders\";\n\nexport class Memory implements Store {\n  put(o: number) {}\n}\n",
	"src/router.tsx":     "import { createBrowserRouter, Route } from \"react-router\";\nimport { App } from \"./App\";\n\nexport const router = createBrowserRouter([{ path: \"/orders\", element: <App />, children: [{ path: \"new\", Component: App }] }]);\nexport const old = <Route path=\"/old\" element={<App />} />;\nexport const lost = <Route path=\"/lost\" element={<Nowhere />} />;\n",
	"src/server.ts":      "import express from \"express\";\nimport { save } from \"./orders\";\n\nconst app = express();\napp.post(\"/api/orders\", (req: any, res: any) => {\n  save({ put() {} }, 1);\n});\n",
	"src/later.tsx":      "import { useEffect } from \"react\";\n\nexport async function load() {}\nexport function Later() {\n  load();\n  useEffect(() => { setInterval(load, 10); }, []);\n  void load();\n  return null;\n}\n",
	"src/orders.test.ts": "import { save } from \"./orders\";\n\nit(\"saves\", () => {\n  save({ put() {} }, 1);\n});\n",
}

// The real program; the test is skipped without it.
func load(t *testing.T) *Analyzer {
	t.Helper()
	ts, _ := lang.Of("a.ts")
	home := os.Getenv("RABBITHOLE_HOME")
	if _, err := tools.Find(t.Context(), ts.Server.Tool, home, os.Getenv("RABBITHOLE_TSC"), ""); err != nil {
		t.Skipf("TypeScript 7 is not there: %v", err)
	}
	a := New(ts, Config{Home: home, CacheDir: t.TempDir(), Program: os.Getenv("RABBITHOLE_TSC"), Modules: modules.Builtin()})
	t.Cleanup(a.Close)
	st, err := a.Load(t.Context(), shop, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode != analyzer.ModePartial || len(st.Problems) != 1 || !strings.Contains(st.Problems[0].Message, "could not be followed") || len(st.Unseen) != 1 || st.Unseen[0].Label != "/lost" {
		t.Errorf("%+v", st)
	}
	return a
}

func TestCallsAndRoutes(t *testing.T) {
	a := load(t)
	var calls []string
	for _, e := range a.Callees("ts:src/orders.ts#save") {
		calls = append(calls, string(e.To)+" "+e.When)
	}
	if want := []string{"ts:src/memory.ts#Memory.put if o > 0", "ts:src/orders.ts#check if o > 0"}; !slices.Equal(calls, want) {
		t.Errorf("%q", calls)
	}
	var uses []string
	for _, u := range a.Mentions("src/orders.ts", 6, 10) {
		uses = append(uses, fmt.Sprintf("%d %s", u.Line, u.Symbol.Name))
	}
	if want := []string{"8 Memory.put", "8 check"}; !slices.Equal(uses, want) {
		t.Errorf("uses for rules: %q", uses)
	}
	changed := []analyzer.ChangedSymbol{{Symbol: a.Decls.Syms["ts:src/orders.ts#check"].Sym, Change: analyzer.Modified, HunkIDs: []string{"h"}}}
	tree := routes.Build(a, changed, nil)
	var got []string
	for _, r := range append(tree.Routes, tree.Tests...) {
		got = append(got, string(r.Entry.Kind)+" "+r.Entry.Label)
	}
	slices.Sort(got)
	if want := []string{"main src/main.tsx", "node-http POST /api/orders", "react-router /old", "react-router /orders", "react-router /orders/new", "test saves"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	got = nil
	for _, e := range a.EntryPoints() {
		if e.Kind == "react-router" {
			got = append(got, e.Label+" "+string(e.Symbol)+" "+e.Tag)
		}
	}
	if want := []string{"/orders ts:src/App.tsx#App page", "/orders/new ts:src/App.tsx#App page", "/old ts:src/App.tsx#App page"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestMarkers(t *testing.T) {
	a := load(t)
	files, err := diffparse.Parse([]byte("diff --git a/src/later.tsx b/src/later.tsx\nnew file mode 100644\n--- /dev/null\n+++ b/src/later.tsx\n@@ -0,0 +1,9 @@\n+x\n+x\n+x\n+x\n+x\n+x\n+x\n+x\n+x\n"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Markers(t.Context(), files, nil)
	if err != nil {
		t.Fatal(err)
	}
	var text []string
	for _, m := range got {
		text = append(text, fmt.Sprintf("%s %d %.30s", m.Kind, m.Line, m.Text))
	}
	if want := []string{"errors 5 load returns a promise that no", "resources 6 useEffect calls setInterval an"}; !slices.Equal(text, want) {
		t.Errorf("%q", text)
	}
}

func TestNavigation(t *testing.T) {
	a := load(t)
	// "save" in <button onClick={() => save(store, 1)}>
	line := strings.Split(shop["src/App.tsx"], "\n")[4]
	s, ok := a.Definition("src/App.tsx", 5, strings.Index(line, "save(")+2)
	if !ok || s.ID != "ts:src/orders.ts#save" {
		t.Errorf("%+v", s)
	}
	if spans := a.Occurrences("src/orders.ts", 8, 12); len(spans) != 2 || spans[0] != (analyzer.Span{Line: 8, Col: 11, End: 16}) {
		t.Errorf("%+v", spans)
	}
	if locs, n := a.References("ts:src/orders.ts#save", 10); n != 3 || len(locs) != 3 || locs[0].Path != "src/App.tsx" || locs[0].Col != 33 {
		t.Errorf("%+v", locs)
	}
	a.Close()
	if _, ok := a.Definition("src/App.tsx", 5, 1); ok {
		t.Error("an answer after Close")
	}
}

// What implements an interface, asked live and noted while the calls were followed.
func TestImplementations(t *testing.T) {
	a := load(t)
	names := func(id analyzer.SymbolID) string {
		t.Helper()
		list, err := a.Implementations(id)
		if err != nil {
			t.Errorf("%s: %v", id, err)
		}
		var out []string
		for _, s := range list {
			out = append(out, fmt.Sprintf("%s:%d %s", s.Loc.Path, s.Loc.Line, s.Name))
		}
		return strings.Join(out, ", ")
	}
	put, ok := a.Definition("src/orders.ts", 8, 8) // s.put(…)
	if !ok || put.Loc.Line != 2 {
		t.Fatalf("%+v", put)
	}
	if got := names(put.ID); !strings.Contains(got, "src/memory.ts:4 Memory.put") || strings.Contains(got, "orders.ts:2 ") {
		t.Errorf("of the method: %q", got)
	}
	if got := names("ts:src/orders.ts#Store"); !strings.Contains(got, "src/memory.ts:3 Memory") {
		t.Errorf("of the interface: %q", got)
	}
	if got := names("ts:src/orders.ts#check"); got != "" {
		t.Errorf("of a function: %q", got)
	}
	var marks []string
	for _, x := range a.Implemented("src/orders.ts") {
		marks = append(marks, fmt.Sprintf("%d %s %s", x.Symbol.Loc.Line, x.Symbol.Name, x.By[0].Name))
	}
	if want := []string{"1 Store Memory", "2 put Memory.put"}; !slices.Equal(marks, want) {
		t.Errorf("marks %q", marks)
	}
	a.Close()
	if _, err := a.Implementations(put.ID); err == nil {
		t.Error("an answer after Close")
	}
}

type tree struct{ files }

func (tree) Tree(context.Context) (string, error) { return "t1", nil }

type memory map[string][]byte

func (m memory) Analysis(_ context.Context, key string) ([]byte, bool, error) {
	b, ok := m[key]
	return b, ok, nil
}

func (m memory) SaveAnalysis(_ context.Context, key string, data []byte) error {
	m[key] = data
	return nil
}

func TestSavedIndex(t *testing.T) {
	ts, _ := lang.Of("a.ts")
	home := os.Getenv("RABBITHOLE_HOME")
	if _, err := tools.Find(t.Context(), ts.Server.Tool, home, os.Getenv("RABBITHOLE_TSC"), ""); err != nil {
		t.Skipf("TypeScript 7 is not there: %v", err)
	}
	saved := memory{}
	open := func() (*Analyzer, analyzer.Status) {
		a := New(ts, Config{Home: home, CacheDir: t.TempDir(), Program: os.Getenv("RABBITHOLE_TSC"), Store: saved, Modules: modules.Builtin()})
		t.Cleanup(a.Close)
		st, err := a.Load(t.Context(), tree{shop}, nil)
		if err != nil {
			t.Fatal(err)
		}
		a.Keep(t.Context())
		return a, st
	}
	before, first := open()
	a, again := open()
	if first.Cached || !again.Cached || len(saved) != 1 || again.Mode != first.Mode {
		t.Fatalf("%+v %+v %d", first, again, len(saved))
	}
	if len(a.Callees("ts:src/orders.ts#save")) != 2 || len(a.EntryPoints()) != len(before.EntryPoints()) || len(a.EntryPoints()) < 6 {
		t.Errorf("the saved index lacks calls or entry points: %d %d %d", len(a.Callees("ts:src/orders.ts#save")), len(a.EntryPoints()), len(before.EntryPoints()))
	}
	if n := len(a.Implemented("src/orders.ts")); n != 2 {
		t.Errorf("the saved index has %d interfaces with implementations", n)
	}
	line := strings.Split(shop["src/App.tsx"], "\n")[4]
	if s, ok := a.Definition("src/App.tsx", 5, strings.Index(line, "save(")+2); !ok || s.ID != "ts:src/orders.ts#save" {
		t.Errorf("no navigation with a saved index: %+v", s)
	}
}

// withoutProgram is the language of a file whose server is not installed. It has a
// server of its own: the one of the language is shared by all tests.
func withoutProgram(path string) lang.Language {
	l, _ := lang.Of(path)
	server := *l.Server
	server.Tool.Command, server.Tool.ID = "no-such-program", "none"
	l.Server = &server
	return l
}

func TestWithoutTheProgram(t *testing.T) {
	ts := withoutProgram("a.ts")
	a := New(ts, Config{Home: t.TempDir(), CacheDir: t.TempDir()})
	t.Setenv("PATH", "")
	st, err := a.Load(t.Context(), shop, nil)
	if err != nil || st.Mode != analyzer.ModeStructure || len(st.Problems) != 1 || !strings.Contains(st.Problems[0].Message, "can be installed in the settings") {
		t.Fatalf("%+v %v", st, err)
	}
	if _, ok := a.Symbol("ts:src/orders.ts#save"); !ok {
		t.Error("the structure is lost")
	}
}
