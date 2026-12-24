package syntax

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/gone"
)

// lostIn compares two versions of a file and tells what protection is gone.
func lostIn(t *testing.T, name, old, now string) string {
	t.Helper()
	dir := t.TempDir()
	for i, src := range []string{old, now} {
		p := filepath.Join(dir, []string{"a", "b"}[i], name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "diff", "--no-index", "--no-color", "--full-index", "a/"+name, "b/"+name)
	cmd.Dir = dir
	diff, _ := cmd.Output() // it fails when there is a difference
	files, err := diffparse.Parse(diff)
	if err != nil {
		t.Fatal(err)
	}
	for i := range files { // both names have the directory in them
		files[i].OldPath, files[i].NewPath = name, name
	}
	g, _ := For(name)
	var out []string
	for _, f := range gone.Find(files, map[string][]byte{name: []byte(old)}, g.Protection) {
		out = append(out, fmt.Sprintf("%d %s", f.Line, f.Text))
	}
	return strings.Join(out, "\n")
}

var (
	onlyOld = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)
	onlyNew = regexp.MustCompile(`(?s)<<(.*?)>>`)
)

// {{…}} is what only the old version has; <<…>> only the new one.
func TestProtectionOfTypeScript(t *testing.T) {
	for _, tt := range []struct{ name, file, src, want string }{
		{"check", "a.ts", `export function create(o: Order) {
  {{if (o.qty <= 0) {
    throw new Error("qty");
  }}}
  return save(o);
}`, "2 create does not check o.qty <= 0 any more"},
		{"check of a status", "a.ts", `app.post("/orders", (req, res) => {
  {{if (!req.user.canBuy) return res.status(403).end();}}
  save(req.body, req.user);
});`, `2 app.post("/orders") does not check !req.user.canBuy any more`},
		{"another check instead", "a.ts", `function create(o: Order) {
  {{if (o.qty <= 0) throw new Error("qty");}}<<if (!(o.qty > 0)) throw new Error("qty");>>
  return save(o);
}`, ""},
		{"what was checked is gone too", "a.ts", `function create({{o: Order, }}n: number) {
  {{if (o.qty <= 0) throw new Error("qty");}}
  return save(n);
}`, ""},
		{"what is shown instead is no check", "a.tsx", `function List({ loading, rows }) {
  {{if (loading) return <Spinner error />;}}
  return <Table rows={rows} loading={loading} />;
}`, ""},
		{"call", "a.ts", `export async function remove(user: User, id: string) {
  {{await checkAccess(user, "remove");}}
  await db.remove(id);
}`, "2 remove does not call checkAccess any more"},
		{"call has moved", "a.ts", `export async function remove(user: User, id: string) {
  {{await checkAccess(user, "remove");}}
  await db.remove(id);
}
export async function handle(user: User) {
  <<await rights.checkAccess(user, "remove");>>
  await remove(user, "1");
}`, ""},
		{"loading a module is no check", "a.js", `{{const fs = require("fs");
}}function read() { return z.require(1); }`, ""},
		{"route", "a.ts", `router.delete("/orders/:id", {{requireAdmin, }}async (req, res) => { await remove(req.params.id); });`, `1 router.delete("/orders/:id") does not call requireAdmin any more`},
		{"middleware", "a.ts", `const app = express();
{{app.use(helmet());
}}app.use(json());`, "2 a.ts does not call helmet any more"},
		{"option of a route", "a.ts", `app.get("/me", {{{ preHandler: [app.authenticate] }, }}async (req) => me(req));`, `1 app.get("/me") does not call app.authenticate any more`},
		{"element", "a.tsx", `export function App() {
  return (
    {{<RequireAuth>}}<<<>>>
      <Orders />
    {{</RequireAuth>}}<<</>>>
  );
}`, "3 App does not call RequireAuth any more"},
		{"finally", "a.ts", `async function sync(db: Pool) {
  const c = await db.connect();
  {{try {
    await copy(c);
  } finally {
    c.release();
  }}}<<await copy(c);>>
}`, "3 sync does not call c.release() at the end any more"},
		{"effect", "a.tsx", `function Clock() {
  useEffect(() => {
    const timer = setInterval(tick, 1000);
    {{return () => clearInterval(timer);}}
  }, []);
}`, "4 Clock does not call clearInterval() at the end any more"},
		{"effect with a block", "a.tsx", `function Clock() {
  useEffect(() => {
    const timer = setInterval(tick, 1000);
    {{return () => {
      clearInterval(timer);
    };}}
  }, []);
}`, "4 Clock does not call clearInterval() at the end any more"},
		{"catch", "a.ts", `async function load() {
  {{try {
    return await api.load();
  } catch (e) {
    report(e);
  }}}<<return await api.load();>>
}`, "2 load does not catch errors any more"},
		{"catch that only throws", "a.ts", `async function load() {
  {{try {
    return await api.load();
  } catch (e) {
    throw new Failure(e);
  }}}<<return await api.load();>>
}`, ""},
		{"catch of a promise", "a.ts", `function load() {
  return api.load(){{.catch(report)}};
}`, "2 load does not catch errors any more"},
		{"long call that is caught", "a.ts", "function send(id: string) {\n  post({{id}}<<\n    `/v1/some/long/path/of/the/api/${id}/that/does/not/fit`,\n    { signal: later, more: true },\n  >>).catch((e) => log(e));\n}", ""},
		{"all are settled instead", "a.ts", "async function f(xs: X[]) {\n  {{try { await send(xs[0]); } catch (e) { tell(e); }}}<<tell(await Promise.allSettled(xs.map((x) => send(x))));>>\n}", ""},
		{"time limit", "a.ts", `const load = () => fetch(url, { {{signal: AbortSignal.timeout(5000)}} });`, "1 load has no time limit any more: AbortSignal.timeout is gone"},
		{"option with a time limit", "a.ts", `const client = axios.create({ baseURL: url{{, timeout: 5000}} });`, "1 client has no time limit any more: timeout is gone"},
		{"lock", "a.ts", `async function add(n: number) {
  {{await mutex.acquire();}}
  total += n;
}`, "2 add does not lock mutex any more"},
		{"handler in a component", "a.tsx", `function Form({ user }) {
  const submit = async () => {
    {{if (!user) return;}}
    await save(user);
  };
  return <button onClick={submit} />;
}`, "3 Form.submit does not check !user any more"},
		{"generated", "a.ts", `// Code generated by openapi. DO NOT EDIT.
function create(o) {
  {{if (!o) throw new Error();}}
  save(o);
}`, ""},
		{"weaker test", "a.test.ts", `describe("cart", () => {
  it("adds", () => {
    expect(add(1)).toBe(1);
    {{expect(add(2)).toBe(2);}}
  });
});`, "4 cart › adds checks less than before: 1 of 2 checks is gone"},
		{"check of another kind in a test", "a.test.tsx", `it("shows", async () => {
  {{expect(screen.getByText("x")).toBeVisible();}}<<await screen.findByText("x");>>
});`, ""},
		{"lost test", "a.test.ts", `it("adds", () => { expect(add(1)).toBe(1); });
{{it("subtracts", () => { expect(sub(1)).toBe(1); });
}}`, "2 subtracts is gone, and no new test has come for it"},
		{"renamed test", "a.test.ts", `it("{{adds}}<<adds one>>", () => { expect(add(1)).toBe(1); });`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old := onlyNew.ReplaceAllString(onlyOld.ReplaceAllString(tt.src, "$1"), "")
			now := onlyOld.ReplaceAllString(onlyNew.ReplaceAllString(tt.src, "$1"), "")
			if got := lostIn(t, tt.file, old+"\n", now+"\n"); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
