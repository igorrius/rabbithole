package detect

import (
	"strings"
	"testing"
)

func TestConcurrency(t *testing.T) {
	check(t, "concurrency", "sync context net/http os time", "func work() {}\nfunc with(ctx context.Context) {}", []example{
		{"defer in a loop", "func f(names []string) {\nfor _, n := range names {\nx, _ := os.Open(n)\ndefer x.Close()\n}\n}", "defer x.Close() => piles up"},
		{"defer in a literal", "func f() {\nfor range 3 {\nfunc() {\ndefer work()\n}()\n}\n}", ""},
		{"map", "func f() {\nm := map[int]int{}\nvar wg sync.WaitGroup\nfor i := range 3 {\nwg.Go(func() {\nm[i] = i\n})\n}\nwg.Wait()\n}", "m[i] = i => the map m without a lock"},
		{"append", "func f() {\nvar out []int\nfor i := range 3 {\ngo func() {\nout = append(out, i)\n}()\n}\n}", "out = append => write to out"},
		{"locked", "func f() {\nvar mu sync.Mutex\nm := map[int]int{}\nfor i := range 3 {\ngo func() {\nmu.Lock()\nm[i] = i\nmu.Unlock()\n}()\n}\n}", ""},
		{"own element", "func f() {\nout := make([]int, 3)\nfor i := range 3 {\ngo func() {\nout[i] = i\n}()\n}\n}", ""},
		{"own variable", "func f() {\nfor range 3 {\nn := 0\ngo func() {\nn++\n}()\n}\n}", ""},
		{"endless", "func f() {\ngo func() {\nfor {\nwork()\n}\n}()\n}", "go func() => has no way out"},
		{"endless by name", "func loop() {\nfor {\nwork()\n}\n}\nfunc f() {\ngo loop()\n}", "go loop() => has no way out"},
		{"ends", "func f(ctx context.Context) {\ngo func() {\nfor {\nselect {\ncase <-ctx.Done():\nreturn\ndefault:\n}\n}\n}()\n}", ""},
		{"add inside", "func f() {\nvar wg sync.WaitGroup\ngo func() {\nwg.Add(1)\ndefer wg.Done()\n}()\nwg.Wait()\n}", "wg.Add(1) => before it has started"},
		{"new context", "func f(ctx context.Context) {\nwith(context.Background())\n}", "with(context.Background()) => instead of ctx"},
		{"new context in a handler", "func f(w http.ResponseWriter, r *http.Request) {\nwith(context.TODO())\n}", "with(context.TODO()) => instead of r.Context()"},
		{"no context to use", "func f() { with(context.Background()) }", ""},
		{"cleanup", "func f(ctx context.Context) { defer with(context.Background()) }", ""},
		{"shutdown", "func f(ctx context.Context) {\nc, cancel := context.WithTimeout(context.Background(), time.Second)\ndefer cancel()\nwith(c)\n}", ""},
	})
}

func TestUnused(t *testing.T) {
	check(t, "unused", "os", "func work() bool { return true }\nconst debug = false", []example{
		{"after return", "func f() int {\nreturn 1\nwork()\nreturn 2\n}", "work() => never runs"},
		{"after panic", "func f() {\npanic(1)\nwork()\n}", "work() => never runs"},
		{"label", "func f() {\ngoto end\nend:\nwork()\n}", ""},
		{"always", "func f() {\nif 1 > 2 {\nwork()\n}\n}", "if 1 > 2 => always false"},
		{"build switch", "func f() {\nif debug {\nwork()\n}\n}", ""},
		{"asked twice", "func f(n int) {\nif n > 1 {\nwork()\n} else if n > 0 {\n} else if n > 1 {\nwork()\n}\n}", "} else if n > 1 => asked above"},
		{"a call can change", "func f() {\nif work() {\n} else if work() {\n}\n}", ""},
	})
}

func TestHardcoded(t *testing.T) {
	check(t, "hardcode", "time flag net/http", "func call(x any) {}", []example{
		{"address", "func f() {\ncall(\"https://api.shop.io/v1\")\n}", "call( => api.shop.io is fixed"},
		{"named address", "const api = \"https://api.shop.io/v1\"", ""},
		{"local address", "func f() { call(\"http://localhost:80\"); call(\"https://example.com\") }", ""},
		{"setting", "func f() { call(flag.String(\"api\", \"https://api.shop.io\", \"\")) }", ""},
		{"duration", "func f() {\ntime.Sleep(5 * time.Second)\n}", "time.Sleep => 5 * time.Second has no name"},
		{"named duration", "func f() { c := http.Client{Timeout: 5 * time.Second}; call(c) }", ""},
		{"limit", "func f(n int) bool {\nreturn n > 250\n}", "return n > 250 => The limit 250"},
		{"small number", "func f(n int) bool { return n > 2 }", ""},
		{"status", "func f(r *http.Response) bool { return r.StatusCode >= 400 }", ""},
		{"letters", "func f(r rune) bool { return r < 128 }", ""},
		{"explained limit", "func f(n int) bool {\nreturn n > 250 // the limit of their API\n}", ""},
		{"secret", "const apiKey = \"a8f5f167f44f4964\"", "const apiKey => The value of apiKey looks like a secret"},
		{"secret in a field", "type c struct{ Password string }\nvar x = c{Password: \"hunter2hunter2\"}", "var x => The value of Password looks like a secret"},
		{"known form", "var x = \"AKIAIOSFODNN7ABCDEFG\"", "var x => looks like a secret"},
		{"password in an address", "var x = \"postgres://shop:s3cret@db.shop.io/shop\"", "var x => has a password in it"},
		{"name of a header", "const token = \"X-Shop-Token\"", ""},
		{"placeholder", "const password = \"your-password-1\"", ""},
	})
	for _, f := range find(t, "p.go", "package p\n\nconst apiKey = \"a8f5f167f44f4964\"\n\nvar x = \"AKIAIOSFODNN7ABCDEFG\"\n") {
		if _, text, _ := strings.Cut(f, " | "); strings.Contains(text, "a8f5") || strings.Contains(text, "AKIA") {
			t.Errorf("shows the secret: %s", text)
		}
	}
}

func TestEmptyTests(t *testing.T) {
	const head = "package p\n\nimport \"testing\"\n\nfunc work() int { return 1 }\nfunc check(t *testing.T, n int) {}\n"
	for name, tt := range map[string]struct{ body, want string }{
		"checks nothing":   {"work()\nt.Log(1)", "checks nothing"},
		"checks":           {"if work() != 1 {\nt.Fatal(1)\n}", ""},
		"helper":           {"check(t, work())", ""},
		"empty subtest":    {"t.Run(\"a\", func(t *testing.T) { work() })", "checks nothing"},
		"subtest":          {"t.Run(\"a\", func(t *testing.T) { t.Error(1) })", ""},
		"skipped":          {"t.Skip(\"later\")\ncheck(t, 1)", "always skipped"},
		"skipped at times": {"if work() == 2 {\nt.Skip()\n}\ncheck(t, 1)", ""},
	} {
		got := find(t, "p_test.go", head+"func TestX(t *testing.T) {\n"+tt.body+"\n}\n")
		if tt.want == "" && len(got) > 0 || tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
