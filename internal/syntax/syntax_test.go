package syntax

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/analyzer"
	"github.com/igorrius/rabbithole/internal/codeindex"
)

func read(t *testing.T, path, src string) *codeindex.File {
	t.Helper()
	g, ok := For(path)
	if !ok {
		t.Fatalf("no grammar for %s", path)
	}
	f, err := g.Read(path, path, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// list writes declarations as "kind name first-last signature".
func list(f *codeindex.File) string {
	var b strings.Builder
	for _, d := range f.Decls {
		test := ""
		if d.Sym.Test {
			test = " test"
		}
		fmt.Fprintf(&b, "%s %s %d-%d%s | %s\n", d.Sym.Kind, d.Sym.Name, d.Sym.Loc.StartLine, d.Sym.Loc.EndLine, test, d.Sym.Signature)
	}
	return b.String()
}

func TestRead(t *testing.T) {
	for _, tt := range []struct{ path, src, want string }{
		{"a/orders.ts", `import { x } from "./x";

/** Makes an order. */
export async function createOrder(input: Order, n = 1): Promise<string> {
  return save(input);
}
export const total = (o: Order): number => o.price * 100;
export const Row = memo(function Row({ o }: Props) {
  return o.id;
});
const LIMIT = 5;
export interface Order { id: string; run(): void }
type Id = string | number;
enum Color { Red }
function over(a: string): void;
function over(a: unknown) { x(a); }

export default class Service extends Base {
  private n = 1;
  handler = async () => { await x(); };
  // Why.
  @Get("/a")
  get size(): number { return 1; }
  async create(o: Order) { this.db.save(o); }
}
namespace N { export function inner() {} }
`, `func createOrder 3-6 | createOrder(input: Order, n = 1): Promise<string>
func total 7-7 | total = (o: Order): number =>
func Row 8-10 | Row = memo(function Row({ o }: Props)
const LIMIT 11-11 | const LIMIT = 5
type Order 12-12 | interface Order
type Id 13-13 | type Id = string | number
type Color 14-14 | enum Color
func over 16-16 | over(a: unknown)
type Service 18-25 | class Service extends Base
method Service.handler 20-20 | handler = async () =>
method Service.size 21-23 | size(): number
method Service.create 24-24 | create(o: Order)
func N.inner 26-26 | inner()
`},
		{"a/Page.tsx", `export function Page() {
  return <Layout title="a"><Order id={1} /></Layout>;
}
`, "func Page 1-3 | Page()\n"},
		{"a/old.js", "var a = 1, b = 2;\nfunction go(x) { return x }\n", "var a 1-1 | var a = 1\nvar b 1-1 | var b = 2\nfunc go 2-2 | go(x)\n"},
		{"a/orders.py", `import os
LIMIT = 5
name: str = "a"

# Makes an order.
@app.post("/orders")
async def create_order(order: Order, n=1) -> str:
    """Doc."""
    return save(order)


class Service(Base):
    size: int = 1

    def __init__(self, db):
        self.db = db

    @property
    def total(self): return self.db.sum()
`, `const LIMIT 2-2 | LIMIT = 5
var name 3-3 | name: str = "a"
func create_order 5-9 | create_order(order: Order, n=1) -> str
type Service 12-19 | class Service(Base)
method Service.__init__ 15-16 | __init__(self, db)
method Service.total 18-19 | total(self)
`},
		{"a/orders.rs", `/// Makes an order.
#[post("/orders")]
pub async fn create_order(order: Order) -> Result<String, Error> {
    save(order)?
}
const LIMIT: u32 = 5;
pub struct Service { db: Db }
pub trait Repo { fn save(&self, o: Order); fn all(&self) { } }
impl Repo for Service {
    fn save(&self, o: Order) { self.db.put(o); }
}
impl<T> Box<T> { pub fn get(&self) -> T { self.0 } }
enum Color { Red }
#[cfg(test)]
mod tests {
    #[test]
    fn works() {}
}
`, `func create_order 1-5 | create_order(order: Order) -> Result<String, Error>
const LIMIT 6-6 | const LIMIT: u32 = 5
type Service 7-7 | struct Service
type Repo 8-8 | trait Repo
method Repo.all 8-8 | all(&self)
method Service.save 10-10 | save(&self, o: Order)
method Box.get 12-12 | get(&self) -> T
type Color 13-13 | enum Color
func tests.works 16-17 test | works()
`},
		{"a/Orders.java", `package a.b;

/** Orders. */
@Service
public class Orders extends Base {
  private static final int LIMIT = 5;
  public Orders(Db db) { this.db = db; }
  /** Makes. */
  @Post("/orders")
  public String create(Order o, int n) throws E { return save(o); }
  String create(Order o) { return null; }
  interface Repo { void save(Order o); }
  enum Color { RED }
  record P(int x) { }
}
`, `type Orders 3-15 | class Orders extends Base
method Orders.Orders 7-7 | Orders(Db db)
method Orders.create 8-10 | String create(Order o, int n) throws E
method Orders.create 11-11 | String create(Order o)
type Orders.Repo 12-12 | interface Repo
type Orders.Color 13-13 | enum Color
type Orders.P 14-14 | record P(int x)
`},
		{"a/Orders.cs", `namespace A.B;

/// <summary>Orders.</summary>
[Service]
public class Orders : Base {
  public int Size { get; set; }
  public int Total { get { return 1; } }
  public Orders(Db db) { this.db = db; }
  [HttpPost("/orders")]
  public async Task<string> Create(Order o, int n = 1) { return Save(o); }
  public string Create(Order o) => null;
  interface IRepo { void Save(Order o); }
  record P(int X);
  struct S { }
}
`, `type Orders 3-15 | class Orders : Base
method Orders.Total 7-7 | int Total
method Orders.Orders 8-8 | Orders(Db db)
method Orders.Create 9-10 | Task<string> Create(Order o, int n = 1)
method Orders.Create 11-11 | string Create(Order o)
type Orders.IRepo 12-12 | interface IRepo
type Orders.P 13-13 | record P(int X)
type Orders.S 14-14 | struct S
`},
		{"a/Orders.php", `<?php
namespace A\B;
const LIMIT = 5;
/** Makes. */
function create_order(Order $o, int $n = 1): string { return save($o); }
#[Service]
final class Orders extends Base {
  const MAX = 1;
  public function __construct(private Db $db) {}
  /** Saves. */
  public function save(Order $o): void { $this->db->put($o); }
}
interface Repo { public function save(Order $o): void; }
trait T { function t() {} }
enum Color { case Red; }
`, `const LIMIT 3-3 | const LIMIT = 5
func create_order 4-5 | create_order(Order $o, int $n = 1): string
type Orders 6-12 | class Orders extends Base
method Orders.__construct 9-9 | __construct(private Db $db)
method Orders.save 10-11 | save(Order $o): void
type Repo 13-13 | interface Repo
type T 14-14 | trait T
method T.t 14-14 | t()
type Color 15-15 | enum Color
`},
		{"a/plugin.php", "<?php\nif ( ! class_exists( 'Old' ) ) :\nclass Old {\n  function go() { return 1; }\n}\nendif;\n", "type Old 3-5 | class Old\nmethod Old.go 4-4 | go()\n"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			if got := list(read(t, tt.path, tt.src)); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestIDs(t *testing.T) {
	f := read(t, "a/Orders.java", "class Orders {\n  void put(Order o) { }\n  void put(Order o, int n) { }\n  /* ї */ void їжак() { }\n}\n")
	var ids []string
	for _, d := range f.Decls {
		ids = append(ids, string(d.Sym.ID))
	}
	if want := []string{"java:a/Orders.java#Orders", "java:a/Orders.java#Orders.put", "java:a/Orders.java#Orders.put(Order o, int n)", "java:a/Orders.java#Orders.їжак"}; !slices.Equal(ids, want) {
		t.Errorf("%q", ids)
	}
	if l := f.Decls[3].Sym.Loc; l.Line != 4 || l.Col != len("  /* ї */ void ")+1 {
		t.Errorf("columns are not bytes: %+v", l)
	}
	if f.Pkg != "a" {
		t.Error(f.Pkg)
	}

	// A moved file keeps its declarations.
	g, _ := For("b/x.py")
	moved, err := g.Read("b/x.py", "c/y.py", []byte("def f():\n    pass\n"))
	if err != nil || moved.Decls[0].Sym.ID != "py:c/y.py#f" || moved.Decls[0].Sym.Loc.Path != "b/x.py" {
		t.Errorf("%+v %v", moved.Decls[0], err)
	}
}

func TestSignatureHasNoComments(t *testing.T) {
	for path, src := range map[string]string{
		"a.py": "def f(  # noqa: C901\n    a: int,  # first\n    b='#',\n):\n    pass\n",
		"a.ts": "function f(a: number, /* second */ b: string) {}\n",
	} {
		want := map[string]string{"a.py": "f(a: int, b='#')", "a.ts": "f(a: number, b: string)"}[path]
		if got := read(t, path, src).Decls[0].Sym.Signature; got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}

func TestTests(t *testing.T) {
	if f := read(t, "a/orders.test.ts", "function helper() { x(); }\n"); !f.Test || !f.Decls[0].Sym.Test {
		t.Error("not seen as test code")
	}
}

func TestFacts(t *testing.T) {
	for path, src := range map[string]string{
		"a.ts":   "function f(a) { if (a && b) { for (const x of a) { x(); } } return a ? 1 : 2; }",
		"a.py":   "def f(a):\n    if a and b:\n        for x in a:\n            x()\n    return 1 if a else 2\n",
		"a.rs":   "fn f(a: u32) { if a && b { for x in a { x(); } } while a { g() } }",
		"A.java": "class A { int f(int a) { if (a && b) { for (int x : a) { x(); } } return a ? 1 : 2; } }",
		"A.cs":   "class A { int f(int a) { if (a && b) { foreach (var x in a) { x(); } } return a ? 1 : 2; } }",
		"a.php":  "<?php function f($a) { if ($a && $b) { foreach ($a as $x) { $x(); } } return $a ? 1 : 2; }",
	} {
		f := read(t, path, src)
		if got := codeindex.Texts(f.Decls[len(f.Decls)-1].FactsOf(codeindex.FactBranches)); !slices.Equal(got, []string{"4"}) {
			t.Errorf("%s: branches %v", path, got)
		}
	}
}

func TestFeaturesIgnoreNamesOfVariables(t *testing.T) {
	one := read(t, "a.ts", `function sumOrders(list: Order[]) { let s = 0; for (const o of list) { if (o.paid) { s += o.price * 120; } } log("sum", s); return s; }`).Decls[0].Features
	two := read(t, "b.ts", `function sumOrders(all: Order[]) { let t = 0; for (const x of all) { if (x.paid) { t += x.price * 120; } } log("sum", t); return t; }`).Decls[0].Features
	if len(one) < 9 || !slices.Equal(one, two) {
		t.Errorf("%v\n%v", one, two)
	}
}

func TestBrokenAndHugeFiles(t *testing.T) {
	f := read(t, "a.ts", "function ok() { return 1; }\nfunction broken( { if (((\n")
	if len(f.Decls) == 0 || f.Decls[0].Sym.Name != "ok" {
		t.Errorf("%s", list(f))
	}
	g, _ := For("a.ts")
	if _, err := g.Read("a.ts", "a.ts", []byte(strings.Repeat("f(1);\n", MaxSize/6+1))); err == nil {
		t.Error("a huge file has been read")
	}
	start := time.Now()
	_, _ = g.Read("a.ts", "a.ts", []byte(strings.Repeat("a<(", 20000)))
	if d := time.Since(start); d > 2*parseTimeout {
		t.Errorf("took %s", d)
	}
	for _, src := range []string{"", "\n", "\x00\xff"} {
		read(t, "a.py", src)
	}
}

// place finds the only occurrence of a marked text: "app.|Service" is the place of "|".
func place(t *testing.T, src, marked string) analyzer.Place {
	t.Helper()
	text := strings.ReplaceAll(marked, "|", "")
	if strings.Count(src, text) != 1 {
		t.Fatalf("%q is there %d times", text, strings.Count(src, text))
	}
	off := strings.Index(src, text) + strings.Index(marked, "|")
	return analyzer.Place{Line: strings.Count(src[:off], "\n") + 1, Col: off - strings.LastIndexByte(src[:off], '\n')}
}

func TestFragments(t *testing.T) {
	const src = `// Why it is.
export function run(name: string) {
  const a = this.d.store.load("їжак", name);
  const b = a + 1;
  if (b > 2) {
    stop();
  }
}
`
	g, _ := For("a.ts")
	cut := func(f analyzer.Fragment) string {
		at := func(p analyzer.Place) int {
			return len(strings.Join(strings.SplitAfter(src, "\n")[:p.Line-1], "")) + p.Col - 1
		}
		return src[at(f.From):at(f.To)]
	}
	for _, tt := range []struct {
		from, to string
		want     []string
	}{
		{"this.d.sto|re.load", "", []string{"name this.d.store", "name this.d.store.load", `call this.d.store.load("їжак", name)`}},
		{`"їж|ак"`, "", []string{`expression "їжак"`, `call this.d.store.load("їжак", name)`}},
		{"i|f (b", "", []string{"statement if (b > 2) {\n    stop();\n  }"}},
		{"const a = th|is", "const b = a |+ 1", []string{"statements const a = this.d.store.load(\"їжак\", name);\n  const b = a + 1;"}},
		{"// Why |it", "", nil},
	} {
		from := place(t, src, tt.from)
		to := from
		if tt.to != "" {
			to = place(t, src, tt.to)
		}
		var got []string
		for _, f := range g.Fragments("a.ts", []byte(src), from, to) {
			got = append(got, f.Kind+" "+cut(f))
		}
		if len(got) < len(tt.want) || !slices.Equal(got[:len(tt.want)], tt.want) || (tt.want == nil && got != nil) {
			t.Errorf("%s: %q", tt.from, got)
		}
		if tt.want != nil && !strings.HasPrefix(got[len(got)-1], "function export function run") {
			t.Errorf("%s: the function is missing: %q", tt.from, got[len(got)-1])
		}
	}
	f := g.Fragments("a.ts", []byte(src), place(t, src, "lo|ad("), place(t, src, "lo|ad("))
	if want := place(t, src, "|load("); f[0].Name != want {
		t.Errorf("name at %v, not %v", f[0].Name, want)
	}
}

func TestDeclared(t *testing.T) {
	g, _ := For("a.ts")
	src := []byte("// One.\n// Two.\nexport function f() {\n  return 1;\n}\n")
	if d, ok := g.Declared("a.ts", src, 3); !ok || d.From != 1 || d.To != 5 || d.Doc != "One.\nTwo." {
		t.Errorf("%+v %v", d, ok)
	}
	if _, ok := g.Declared("a.ts", src, 4); ok {
		t.Error("there is no declaration on line 4")
	}
}

func TestTestsOfVitest(t *testing.T) {
	src := "import { save } from './orders';\n\ndescribe('orders', () => {\n  describe(`saving`, () => {\n    it('keeps the total', async () => {\n      if (x) { save(1); }\n    });\n  });\n  test.each([1])('works %i', (n) => save(n));\n});\nit('alone', () => {});\n"
	f := read(t, "a/orders.test.ts", src)
	want := "handler orders › saving › keeps the total 5-7 test | it('keeps the total')\nhandler orders › works %i 9-9 test | test('works %i')\nhandler alone 11-11 test | it('alone')\n"
	if got := list(f); got != want {
		t.Errorf("got\n%s", got)
	}
	if f.Decls[0].Sym.ID != "ts:a/orders.test.ts#$orders › saving › keeps the total" {
		t.Error(f.Decls[0].Sym.ID)
	}
	if read(t, "a/orders.ts", src).Decls != nil {
		t.Error("code that is no test")
	}
}

func TestEffectsOfTypeScript(t *testing.T) {
	src := "import axios from 'axios';\nimport { fetch as mine } from './x';\n\nexport async function load(id: string) {\n  await fetch(`/api/orders/${id}`, { method: \"post\" });\n  await fetch(\"/api/stock\");\n  await axios.delete(`/api/orders/${ id }/items`);\n  await axios({ method: 'patch', url: '/api/x' });\n  localStorage.setItem(\"cart\", \"1\");\n  window.sessionStorage.getItem(key);\n  mine('/no');\n}\n"
	f := read(t, "a/api.ts", src)
	got := codeindex.Texts(f.Decls[0].FactsOf(codeindex.FactEffect))
	want := []string{"service POST /api/orders/{id}", "service GET /api/stock", "service DELETE /api/orders/{id}/items", "service PATCH /api/x", "cache writes localStorage cart", "cache reads window.sessionStorage key"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestFindings(t *testing.T) {
	src := `export async function save() {}
export function Page() {
  save();
  void save();
  await save();
  await save<number>();
  save().catch(log);
  useEffect(() => {
    const id = setInterval(tick, 1000);
  }, []);
  useEffect(() => {
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, []);
  useEffect(() => { if (x) { socket.subscribe(on); } });
  useEffect(() => fetchIt(), []);
}
`
	g, _ := For("a.tsx")
	list, err := g.Findings("a.tsx", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range list {
		got = append(got, fmt.Sprintf("%s %d:%d %.40s", f.Kind, f.Line, f.Col, f.Text))
	}
	// Whether a dropped result is a promise is for the analyzer to tell.
	want := []string{"floating 3:3 save", "floating 7:10 catch", "floating 8:3 useEffect", "resources 8:0 useEffect calls setInterval and returns ", "floating 11:3 useEffect",
		"floating 12:12 addEventListener", "floating 15:3 useEffect", "resources 15:0 useEffect calls subscribe and returns no", "floating 15:37 subscribe", "floating 16:3 useEffect"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if f := read(t, "a.tsx", src); len(f.Decls[0].FactsOf(codeindex.FactAsync)) != 1 || len(f.Decls[1].FactsOf(codeindex.FactAsync)) != 0 {
		t.Error("async is not told")
	}
}

func TestStubsOfPython(t *testing.T) {
	f := read(t, "a.py", "class P(Protocol):\n    def put(self) -> None: ...\n    def get(self):\n        \"\"\"Doc.\"\"\"\n        ...\n    def real(self):\n        pass\n")
	if got := list(f); got != "type P 1-7 | class P(Protocol)\nmethod P.real 6-7 | real(self)\n" {
		t.Errorf("%s", got)
	}
}

func TestEffectsOfPython(t *testing.T) {
	src := "import requests\nimport httpx as h\n\ndef load(id):\n    requests.get(f\"/api/orders/{id}\")\n    h.post('/api/stock', json={})\n    requests.request(\"delete\", \"/api/x\")\n    other.get('/no')\n"
	got := codeindex.Texts(read(t, "a/api.py", src).Decls[0].FactsOf(codeindex.FactEffect))
	if want := []string{"service GET /api/orders/{id}", "service POST /api/stock", "service DELETE /api/x"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestRustEntriesAndMacros(t *testing.T) {
	src := "fn main() { println!(\"{}\", check(one::<u8>(2))); store.put(1) }\n\n#[cfg(test)]\nmod tests {\n    #[tokio::test(flavor = \"x\")]\n    async fn saves() { assert_eq!(super::save(1), Some(2)); }\n    #[test_only]\n    fn helper() {}\n    #[test]\n    fn plain() {}\n}\n"
	got := map[string]string{}
	for _, d := range read(t, "src/main.rs", src).Decls {
		for _, f := range d.FactsOf(codeindex.FactEntry) {
			got[d.Sym.Name] = f.Text
		}
	}
	if want := map[string]string{"main": "main", "tests.saves": "test", "tests.plain": "test"}; !maps.Equal(got, want) {
		t.Errorf("%v", got)
	}
	g, _ := For("a.rs")
	list, err := g.Sites("a.rs", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range list {
		rest := src[s.Off:]
		names = append(names, rest[:strings.IndexAny(rest, "!(:")])
	}
	if want := []string{"println", "check", "put", "assert_eq", "save", "Some"}; !slices.Equal(names, want) {
		t.Errorf("%q", names)
	}
}
