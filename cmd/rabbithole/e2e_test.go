//go:build e2e

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func sh(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

type app struct {
	cmd         *exec.Cmd
	base, token string
	cache       string
	stderr      *bytes.Buffer
}

// buildRepo commits base files on main and head files on feat.
func buildRepo(t *testing.T, base, head map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	write := func(files map[string]string) {
		for name, src := range files {
			p := filepath.Join(repo, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		sh(t, repo, "git", "add", "-A")
		sh(t, repo, "git", "commit", "-qm", "x")
	}
	sh(t, repo, "git", "init", "-q", "-b", "main")
	sh(t, repo, "git", "config", "user.email", "t@e")
	sh(t, repo, "git", "config", "user.name", "t")
	write(base)
	sh(t, repo, "git", "checkout", "-q", "-b", "feat")
	write(head)
	return repo
}

func start(t *testing.T, repo string, prepare ...func(cache string)) *app {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "rabbithole")
	sh(t, ".", "go", "build", "-o", bin, ".")
	cache := t.TempDir()
	for _, f := range prepare {
		f(cache)
	}
	return launch(t, bin, cache, repo)
}

// launch starts a built program with its files in cache; without args it reviews feat.
func launch(t *testing.T, bin, cache, repo string, args ...string) *app {
	t.Helper()
	a := &app{cache: cache, stderr: &bytes.Buffer{}}
	if args == nil {
		args = []string{"main..feat"}
	}
	a.cmd = exec.Command(bin, append([]string{"--no-open", "--repo", repo}, args...)...)
	a.cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+a.cache, "RABBITHOLE_HOME="+filepath.Join(a.cache, "home"), "GOCACHE="+goCache(t))
	stdout, err := a.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	a.cmd.Stderr = a.stderr
	if err := a.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.cmd.Process.Kill() })
	lines := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			lines <- sc.Text()
		}
	}()
	select {
	case l := <-lines:
		m := regexp.MustCompile(`(http://127\.0\.0\.1:\d+)/\?t=([0-9a-f]{32})`).FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("unexpected first line %q", l)
		}
		a.base, a.token = m[1], m[2]
	case <-time.After(20 * time.Second):
		t.Fatal("no URL printed")
	}
	return a
}

func (a *app) do(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, a.base+path, strings.NewReader(body))
	req.Header.Set("X-Rabbithole-Token", a.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// interrupt sends SIGINT and expects a clean exit in time.
func (a *app) interrupt(t *testing.T, limit time.Duration) {
	t.Helper()
	if err := a.cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v; stderr %s", err, a.stderr)
		}
	case <-time.After(limit):
		t.Fatalf("still running %s after SIGINT", limit)
	}
}

func (a *app) exports(t *testing.T) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(a.cache, "rabbithole", "*", "export", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestE2E(t *testing.T) {
	a := start(t, buildRepo(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "package a\n\nfunc A() {}\n"}))
	if code, body := a.do(t, "GET", "/api/review", ""); code != 200 || !strings.Contains(body, `"a.go"`) || !strings.Contains(body, `"version":"dev"`) {
		t.Fatalf("review %d %s", code, body)
	}
	if code, body := a.do(t, "POST", "/api/comments", `{"path":"a.go","side":"new","line":3,"hunkId":"x","kind":"question","body":"why empty?"}`); code != 201 {
		t.Fatalf("comment %d %s", code, body)
	}
	if _, body := a.do(t, "GET", "/api/report.md", ""); !strings.Contains(body, "why empty?") {
		t.Fatalf("report %s", body)
	}
	if res, err := http.Get(a.base + "/"); err != nil || res.StatusCode != 200 {
		t.Fatalf("index: %v %v", res, err)
	}
	a.interrupt(t, 10*time.Second)
}

var service = map[string]string{
	"go.mod": "module example.com/orders\n\ngo 1.24\n",
	"cmd/orders/main.go": `package main

import (
	"net/http"

	"example.com/orders/repo"
	"example.com/orders/svc"
)

func main() {
	s := &svc.Service{Store: &repo.Repo{}}
	http.HandleFunc("POST /order", s.Create)
	http.ListenAndServe(":0", nil)
}
`,
	"svc/svc.go": `package svc

import "net/http"

type Store interface{ Save(qty int) error }

type Service struct{ Store Store }

func (s *Service) Create(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Save(1); err != nil {
		w.WriteHeader(500)
	}
}
`,
	"repo/repo.go": "package repo\n\ntype Repo struct{}\n\nfunc (r *Repo) Save(qty int) error {\n\treturn nil\n}\n",
}

func TestE2ERoutes(t *testing.T) {
	repo := buildRepo(t, service, map[string]string{
		"repo/repo.go": "package repo\n\nimport \"errors\"\n\ntype Repo struct{}\n\nfunc (r *Repo) Save(qty int) error {\n\tif qty < 1 {\n\t\treturn errors.New(\"qty\")\n\t}\n\treturn nil\n}\n",
	})
	a := start(t, repo)
	var state string
	for range 600 {
		if _, state = a.do(t, "GET", "/api/analysis", ""); !strings.Contains(state, `"running"`) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(state, `"ready"`) || !strings.Contains(state, `"full"`) {
		t.Fatalf("analysis: %s", state)
	}

	type node struct {
		Symbol   struct{ ID string }
		Change   string
		Children []node
	}
	var tree struct {
		Routes []struct {
			Entry struct{ Label string }
			Root  node
		}
	}
	_, body := a.do(t, "GET", "/api/routes", "")
	if err := json.Unmarshal([]byte(body), &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Routes) != 1 || tree.Routes[0].Entry.Label != "POST /order" {
		t.Fatalf("routes: %s", body)
	}
	root := tree.Routes[0].Root
	if root.Symbol.ID != "example.com/orders/svc.(Service).Create" || len(root.Children) != 1 ||
		root.Children[0].Symbol.ID != "example.com/orders/repo.(Repo).Save" || root.Children[0].Change != "modified" {
		t.Fatalf("route: %s", body)
	}

	// The type named in main.go leads to its declaration.
	if code, body := a.do(t, "GET", "/api/definition?path=cmd/orders/main.go&line=11&col=33", ""); code != 200 || !strings.Contains(body, `"example.com/orders/repo.Repo"`) {
		t.Errorf("definition: %d %s", code, body)
	}
	if out, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output(); err != nil || len(out) > 0 {
		t.Errorf("repository changed: %s %v", out, err)
	}
	// The code before the change is analyzed after that; both do the same.
	if code, body := a.do(t, "GET", "/api/behavior", ""); code != 200 || !strings.Contains(body, `"routes":[]`) || !strings.Contains(body, `"partial":false`) {
		t.Errorf("behavior: %d %s", code, body)
	}
	if left := a.exports(t); len(left) != 0 {
		t.Errorf("exports left: %v", left)
	}
	a.interrupt(t, 5*time.Second)
}

func TestInterruptDuringAnalysis(t *testing.T) {
	a := start(t, buildRepo(t, service, map[string]string{"repo/new.go": "package repo\n\nfunc New() *Repo { return &Repo{} }\n"}))
	// An open event stream must not delay the exit either.
	res, err := http.Get(a.base + "/api/analysis/events?t=" + a.token)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	a.interrupt(t, 5*time.Second)
	if left := a.exports(t); len(left) != 0 {
		t.Errorf("exports left: %v", left)
	}
}

func TestSecondLaunchIsIndexedAlready(t *testing.T) {
	repo := buildRepo(t, map[string]string{"go.mod": "module m\n\ngo 1.24\n", "a.go": "package main\n\nfunc main() { a() }\n\nfunc a() {}\n"},
		map[string]string{"a.go": "package main\n\nfunc main() { a() }\n\nfunc a() { println() }\n"})
	bin, cache := filepath.Join(t.TempDir(), "rabbithole"), t.TempDir()
	sh(t, ".", "go", "build", "-o", bin, ".")
	var routes [3]string
	for i := range routes {
		if i == 2 { // the same files in another commit
			sh(t, repo, "git", "commit", "-q", "--amend", "-m", "y")
		}
		a := launch(t, bin, cache, repo)
		var st struct {
			State  string
			Cached bool
		}
		for deadline := time.Now().Add(time.Minute); st.State != "ready"; time.Sleep(20 * time.Millisecond) {
			_, body := a.do(t, "GET", "/api/analysis", "")
			if err := json.Unmarshal([]byte(body), &st); err != nil || st.State == "failed" || time.Now().After(deadline) {
				t.Fatalf("launch %d: %s, %v", i, body, err)
			}
		}
		if st.Cached != (i > 0) {
			t.Errorf("launch %d: cached is %v", i, st.Cached)
		}
		_, routes[i] = a.do(t, "GET", "/api/routes", "")
		a.interrupt(t, 5*time.Second)
		if said := strings.Contains(a.stderr.String(), "already indexed"); said != (i > 0) {
			t.Errorf("launch %d said: %s", i, a.stderr)
		}
	}
	if !strings.Contains(routes[0], "m.a") || routes[1] != routes[0] || routes[2] != routes[0] {
		t.Errorf("routes differ: %v", routes)
	}
}

// goCache keeps the build cache of Go out of the temporary directories: a process
// of the go command may still write to it when a test has ended.
var goCache = func() func(*testing.T) string {
	find := sync.OnceValues(func() ([]byte, error) { return exec.Command("go", "env", "GOCACHE").Output() })
	return func(t *testing.T) string {
		t.Helper()
		dir, err := find()
		if err != nil {
			t.Fatalf("go env GOCACHE: %v", err)
		}
		return strings.TrimSpace(string(dir))
	}
}()

// An editor that has crashed cannot stop the program it has started.
func TestAttachedStopsWithTheEditor(t *testing.T) {
	repo := buildRepo(t, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "package a\n\nfunc A() {}\n"})
	bin := filepath.Join(t.TempDir(), "rabbithole")
	sh(t, ".", "go", "build", "-o", bin, ".")
	home := t.TempDir()
	cmd := exec.Command(bin, "--no-open", "--no-analysis", "--attached", "--repo", repo, "--", "main..feat")
	cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+home, "RABBITHOLE_HOME="+filepath.Join(home, "home"))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") {
		t.Fatalf("first line %q: %v", line, err)
	}
	if res, err := http.Get(strings.TrimSpace(line)); err != nil || res.StatusCode != 200 {
		t.Fatalf("not running while attached: %v %v", res, err)
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still running without the editor")
	}
}

func TestUncommittedChangesE2E(t *testing.T) {
	repo := buildRepo(t, map[string]string{"go.mod": "module m\n\ngo 1.24\n", "a.go": "package a\n"}, map[string]string{"b.go": "package a\n\nfunc B() {}\n"})
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "new.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package a\n\nfunc New() { B() }\n")
	bin, cache := filepath.Join(t.TempDir(), "rabbithole"), t.TempDir()
	sh(t, ".", "go", "build", "-o", bin, ".")
	type review struct {
		Head, Commit          string
		Worktree, Uncommitted bool
		Files                 []struct{ Path string }
	}
	read := func(a *app) (r review, paths string) {
		t.Helper()
		_, body := a.do(t, "GET", "/api/review", "")
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatal(err)
		}
		for _, f := range r.Files {
			paths += f.Path + " "
		}
		return r, paths
	}

	a := launch(t, bin, cache, repo, "--uncommitted")
	if r, paths := read(a); paths != "new.go " || !r.Uncommitted {
		t.Errorf("only what is not committed: %q, %+v", paths, r)
	}
	a.interrupt(t, 10*time.Second)

	a = launch(t, bin, cache, repo, "--no-fetch")
	r, paths := read(a)
	if paths != "b.go new.go " || !r.Worktree || !r.Uncommitted || r.Head == r.Commit {
		t.Fatalf("the branch and what is not committed: %q, %+v", paths, r)
	}
	if code, body := a.do(t, "POST", "/api/comments", `{"path":"new.go","side":"new","line":3,"hunkId":"x","kind":"question","body":"why?"}`); code != 201 {
		t.Fatalf("comment %d %s", code, body)
	}
	write("package a\n\n// New is new.\nfunc New() { B() }\n")
	var news struct {
		Next *struct {
			Head         string
			Files, Ready bool
		}
	}
	for deadline := time.Now().Add(60 * time.Second); news.Next == nil || !news.Next.Ready; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the changed file is not offered: %+v; %s", news, a.stderr)
		}
		_, body := a.do(t, "GET", "/api/news", "")
		if err := json.Unmarshal([]byte(body), &news); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := a.do(t, "POST", "/api/news", `{"head":"`+news.Next.Head+`"}`); code != 204 || !news.Next.Files {
		t.Fatalf("%d %s, %+v", code, body, news.Next)
	}
	if _, body := a.do(t, "GET", "/api/comments", ""); !strings.Contains(body, `"line":4`) || !strings.Contains(body, `"outdated":false`) {
		t.Errorf("the comment did not follow its line: %s", body)
	}
	a.interrupt(t, 10*time.Second)
	if out, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output(); err != nil || string(out) != "?? new.go\n" {
		t.Errorf("the working copy: %q, %v", out, err)
	}
}
