package gone

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/diffparse"
)

// find compares two versions of files, given as name and source in turn.
func find(t *testing.T, old, now map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) []byte {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-C", dir}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return out
	}
	git("init", "-q")
	base := map[string][]byte{}
	for i, files := range []map[string]string{old, now} {
		if i == 1 {
			git("rm", "-q", "-r", ".")
		}
		for name, src := range files {
			if i == 0 {
				base[name] = []byte(src)
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("commit", "-q", "-m", "x")
	}
	files, err := diffparse.Parse(git("diff", "-M", "--no-color", "--full-index", "HEAD^", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range Find(files, base) {
		out = append(out, fmt.Sprintf("%s:%d %s", f.Path, f.Line, f.Text))
	}
	return strings.Join(out, "\n")
}

func TestGone(t *testing.T) {
	// {{…}} is what only the base has; <<…>> only the head.
	for _, tt := range []struct{ name, src, want string }{
		{"check", `func create(r *req) error {
	{{if r.Qty <= 0 {
		return errQty
	}}}
	return save(r)
}`, "a.go:4 create does not check r.Qty <= 0 any more"},
		{"check that is a call", `func create(r *req) error {
	{{if !authorize(r) {
		return errDenied
	}}}
	return save(r)
}`, "a.go:4 create does not call authorize any more"},
		{"check of more than a call", `func create(r *req) error {
	{{if r.Qty <= 0 || !authorize(r) {
		return errDenied
	}}}
	return save(r)
}`, "a.go:4 create does not call authorize any more\na.go:4 create does not check r.Qty <= 0 || !authorize(r) any more"},
		{"check of a handler", `func create(w http.ResponseWriter, r *http.Request) {
	{{if r.Method != "POST" {
		http.Error(w, "no", 405)
		return
	}}}
	serve(w, r)
}`, `a.go:4 create does not check r.Method != "POST" any more`},
		{"several checks are one marker", `func create(r *req) error {
	{{if r.Qty <= 0 {
		return errQty
	}
	if r.Name == "" {
		return errName
	}
	if r.User == nil {
		return errUser
	}}}
	return save(r)
}`, `a.go:4 create has lost 3 checks: r.Qty <= 0, r.Name == "", r.User == nil`},
		{"check written in another way", `func create(r *req) error {
	{{if r.Qty <= 0 {}}<<if r.Qty < 1 {>>
		return errQty
	}
	return save(r)
}`, ""},
		{"another check in its place", `func create(r *req) error {
	{{if !r.Public {}}<<if r.Visibility != all {>>
		return errNotFound
	}
	return save(r)
}`, ""},
		{"check moved", `func create(r *req) error {
	{{if r.Qty <= 0 {
		return errQty
	}}}<<if err := valid(r); err != nil {
		return err
	}>>
	return save(r)
}
<<
func valid(o *req) error {
	if o.Qty <= 0 {
		return errQty
	}
	return nil
}>>`, ""},
		{"check moved to code outside the change", `func create(r *req) error {
	{{if r.Qty <= 0 {
		return errQty
	}}}<<if err := r.Validate(); err != nil {
		return err
	}>>
	return save(r)
}`, ""},
		{"what was checked is gone too", `func create({{r *req, }}n int) error {
	{{if r.Qty <= 0 {
		return errQty
	}}}
	return save(n)
}`, ""},
		{"early exit that is not a check", `func create(r *req) error {
	{{if r.Cached {
		return r.saved
	}}}
	return save(r)
}`, ""},
		{"plain error after a call that is gone", `func create(r *req) (err error) {
	{{if err = load(r); err != nil {
		return err
	}}}
	if err = save(r); err != nil {
		return err
	}
	return nil
}`, ""},
		{"call that protects", `func create(r *req) error {
	{{if err := checkAccess(r.User); err != nil {
		return err
	}}}
	return save(r)
}`, "a.go:4 create does not call checkAccess any more"},
		{"middleware", `func routes(m *mux) {
	m.Handle("/a", {{auth(list)}}<<list>>)
	m.Handle("/b", create)
}`, "a.go:4 routes does not call auth any more"},
		{"lock", `func (c *cache) get(k string) int {
	{{c.mu.Lock()
	defer c.mu.Unlock()}}
	return c.m[k]
}`, "a.go:4 cache.get does not lock c.mu any more"},
		{"another lock", `func (c *cache) get(k string) int {
	{{c.mu.Lock()
	defer c.mu.Unlock()}}<<c.mu.RLock()
	defer c.mu.RUnlock()>>
	return c.m[k]
}`, ""},
		{"cleanup", `func list(db *DB) error {
	rows, err := db.Query()
	if err != nil {
		return err
	}
	{{defer rows.Close()}}
	return scan(rows)
}`, "a.go:8 list does not call rows.Close() at the end any more"},
		{"cleanup without defer", `func list(db *DB) error {
	rows := db.Query()
	{{defer rows.Close()}}
	err := scan(rows)
	<<rows.Close()>>
	return err
}`, ""},
		{"recover", `func run(f func()) {
	{{defer func() {
		if r := recover(); r != nil {
			log(r)
		}
	}()}}
	f()
}`, "a.go:4 run does not recover from a panic any more"},
		{"time limit", `func call(ctx context.Context) error {
	{{ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()}}
	return do(ctx)
}`, "a.go:4 call has no time limit any more: context.WithTimeout is gone"},
		{"only moved inside the function", `func create(r *req) error {
	{{if r.Qty <= 0 {
		return errQty
	}}}
	prepare(r)
	<<if r.Qty <= 0 {
		return errQty
	}>>
	return save(r)
}`, ""},
		{"function is gone", `{{func create(r *req) error {
	if r.Qty <= 0 {
		return errQty
	}
	return save(r)
}}}
func other() {}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old, now := versions("package a\n\n" + tt.src + "\n")
			if got := find(t, map[string]string{"a.go": old}, map[string]string{"a.go": now}); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestGoneFromTests(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"assertions", `func TestA(t *testing.T) {
	got := f()
	if got != 1 {
		t.Error(got)
	}
	{{if g() != 2 {
		t.Error("g")
	}}}
}`, "a_test.go:8 TestA checks less than before: 1 of 2 checks is gone"},
		{"assertions of a library", `func TestA(t *testing.T) {
	{{require.NoError(t, f())
	assert.Equal(t, 1, g())}}
	assert.Equal(t, 1, h())
}`, "a_test.go:4 TestA checks less than before: 2 of 3 checks are gone"},
		{"one of many", "func TestA(t *testing.T) {\n" + strings.Repeat("\tassert.Equal(t, 1, h())\n", 10) + "\t{{assert.Equal(t, 1, g())}}\n}", ""},
		{"replaced", `func TestA(t *testing.T) {
	{{assert.Equal(t, 1, g())
	assert.Equal(t, 1, h())}}<<check(t, g(), h())>>
}`, ""},
		{"became a table", `func TestA(t *testing.T) {
	{{assert.Equal(t, 1, g(1))
	assert.Equal(t, 2, g(2))}}<<for _, n := range []int{1, 2} {
		assert.Equal(t, n, g(n))
	}>>
}`, ""},
		{"whole test", `{{func TestA(t *testing.T) { check(t, f()) }
}}
func TestB(t *testing.T) { check(t, g()) }`, "a_test.go:3 TestA is gone, and no new test has come for it"},
		{"several tests", `{{func TestA(t *testing.T) { check(t, f()) }
func TestC(t *testing.T) { check(t, h()) }
func TestD(t *testing.T) { check(t, i()) }
}}
func TestB(t *testing.T) { check(t, g()) }`, "a_test.go:3 TestA and 2 more tests are gone, and fewer new ones have come"},
		{"renamed test", `{{func TestA(t *testing.T) { check(t, f()) }}}<<func TestF(t *testing.T) { check(t, f()) }>>
func TestB(t *testing.T) { check(t, g()) }`, ""},
		{"checks of a test are not protection", `func TestA(t *testing.T) {
	r := f()
	{{if r == nil {
		return
	}
	defer r.Close()}}
	check(t, r)
}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old, now := versions("package a\n\n" + tt.src + "\n")
			if got := find(t, map[string]string{"a_test.go": old}, map[string]string{"a_test.go": now}); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
	t.Run("together with the code", func(t *testing.T) {
		old := map[string]string{"a.go": "package a\n\nfunc f() {}\n\nfunc g() {}\n", "a_test.go": "package a\n\nfunc TestA(t *testing.T) { check(t, f()) }\n\nfunc TestB(t *testing.T) { check(t, g()) }\n"}
		now := map[string]string{"a.go": "package a\n\nfunc g() {}\n", "a_test.go": "package a\n\nfunc TestB(t *testing.T) { check(t, g()) }\n"}
		if got := find(t, old, now); got != "" {
			t.Errorf("got %q", got)
		}
	})
}

func TestGoneInOtherFiles(t *testing.T) {
	const gone = "\tif n <= 0 {\n\t\tpanic(n)\n\t}\n"
	src := func(head, body string) string {
		return head + "package a\n\nfunc a(n int) {\n" + body + "\tuse(n)\n\tuse(n + 1)\n\tuse(n + 2)\n}\n"
	}
	t.Run("generated", func(t *testing.T) {
		const head = "// Code generated by x. DO NOT EDIT.\n\n"
		if got := find(t, map[string]string{"a.go": src(head, gone)}, map[string]string{"a.go": src(head, "")}); got != "" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("renamed file", func(t *testing.T) {
		if got, want := find(t, map[string]string{"a.go": src("", gone)}, map[string]string{"b.go": src("", "")}), "b.go:4 a does not check n <= 0 any more"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("moved to another file", func(t *testing.T) {
		old := map[string]string{"a.go": src("", gone), "b.go": "package a\n"}
		now := map[string]string{"a.go": "package a\n", "b.go": src("", gone)}
		if got := find(t, old, now); got != "" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("does not parse", func(t *testing.T) {
		if got := find(t, map[string]string{"a.go": src("", gone)}, map[string]string{"a.go": "package a\n\nfunc a(n int) {\n\tuse(n\n"}); strings.Contains(got, "panic") {
			t.Errorf("got %q", got)
		}
	})
}

func versions(src string) (old, now string) {
	cut := func(s, open, end string, keep bool) string {
		var b strings.Builder
		for {
			before, rest, ok := strings.Cut(s, open)
			b.WriteString(before)
			if !ok {
				return b.String()
			}
			i := strings.Index(rest, end)
			for strings.HasPrefix(rest[i+1:], end) { // "}}}": the first brace is code
				i++
			}
			if keep {
				b.WriteString(rest[:i])
			}
			s = rest[i+len(end):]
		}
	}
	old = cut(cut(src, "<<", ">>", false), "{{", "}}", true)
	now = cut(cut(src, "<<", ">>", true), "{{", "}}", false)
	return old, now
}
