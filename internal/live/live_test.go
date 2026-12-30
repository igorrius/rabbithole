package live

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igorrius/rabbithole/internal/gitx"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commit(t *testing.T, dir, message string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, "a.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(f, message)
	_ = f.Close()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", message)
}

// page is a review that shows its head and gets prepared on demand.
type page struct {
	head  string
	ready chan struct{}
	ctx   context.Context
}

func (p *page) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, p.head) })
}
func (p *page) Start(ctx context.Context) { p.ctx = ctx }
func (p *page) Prepared(ctx context.Context) {
	select {
	case <-p.ready:
	case <-p.ctx.Done():
	case <-ctx.Done():
	}
}
func (p *page) Wait() { <-p.ctx.Done() }

type fixture struct {
	*Host
	mu    sync.Mutex
	pages []*page
}

func (f *fixture) page(i int) *page {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.pages) {
		return nil
	}
	return f.pages[i]
}

func follow(t *testing.T, dir string, rg gitx.Range, change ...func(*gitx.Resolved, *Config)) *fixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	g, err := gitx.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := gitx.Resolve(ctx, g, rg, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{}
	c := Config{Git: g, Token: "secret", Fetch: true, Every: 10 * time.Millisecond, FetchEvery: 20 * time.Millisecond, Log: t.Logf,
		Open: func(r gitx.Resolved) (Review, error) {
			p := &page{head: r.HeadSHA, ready: make(chan struct{})}
			f.mu.Lock()
			f.pages = append(f.pages, p)
			f.mu.Unlock()
			return p, nil
		}}
	for _, f := range change {
		f(&res, &c)
	}
	f.Host, err = New(ctx, res, c)
	if err != nil {
		t.Fatal(err)
	}
	f.Start()
	t.Cleanup(func() { cancel(); f.Wait() })
	return f
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "start")
	git(t, dir, "switch", "-qc", "work")
	commit(t, dir, "first")
	return dir
}

func (f *fixture) call(method, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/news", strings.NewReader(body))
	r.Header.Set("X-Rabbithole-Token", token)
	w := httptest.NewRecorder()
	f.Handler().ServeHTTP(w, r)
	return w
}

func (f *fixture) served() string {
	w := httptest.NewRecorder()
	f.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	return w.Body.String()
}

func TestNewCommitsArePreparedAndShownOnRequest(t *testing.T) {
	dir := repo(t)
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "work"})
	first := f.served()
	if n := f.News(); n.Next != nil || n.Head != first {
		t.Fatalf("%+v", n)
	}
	commit(t, dir, "second")
	commit(t, dir, "third")
	eventually(t, "both commits", func() bool { n := f.News().Next; return n != nil && n.Total == 2 })
	n := f.News().Next
	if n.Ready || !slices.Equal(n.Commits, []string{"third", "second"}) || f.served() != first {
		t.Errorf("%+v", n)
	}
	if f.Switch(n.Head) {
		t.Error("switched to a version that is not ready")
	}
	f.mu.Lock()
	last := f.pages[len(f.pages)-1]
	f.mu.Unlock()
	close(last.ready)
	eventually(t, "ready", func() bool { n := f.News().Next; return n != nil && n.Ready })
	if f.served() != first {
		t.Error("the code has moved under the eyes of the reviewer")
	}
	if w := f.call("POST", `{"head":"`+n.Head+`"}`, "wrong"); w.Code != 401 {
		t.Errorf("without the token: %d", w.Code)
	}
	if w := f.call("POST", `{"head":"`+n.Head+`"}`, "secret"); w.Code != 204 || f.served() != n.Head || f.News().Next != nil {
		t.Errorf("%d, served %s", w.Code, f.served())
	}
	eventually(t, "the old version ends", func() bool { return f.page(0).ctx.Err() != nil })
	if w := f.call("POST", `{"head":"`+first+`"}`, "secret"); w.Code != 409 {
		t.Errorf("back to an old version: %d", w.Code)
	}
	if w := f.call("POST", `{"head":"`+n.Head+`"}`, "secret"); w.Code != 204 {
		t.Errorf("from a second window: %d", w.Code)
	}
}

func TestNewerCommitsReplaceThoseBeingPrepared(t *testing.T) {
	dir := repo(t)
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "work"})
	commit(t, dir, "second")
	eventually(t, "second", func() bool { return f.News().Next != nil })
	commit(t, dir, "third")
	eventually(t, "third", func() bool { n := f.News().Next; return n != nil && n.Total == 2 })
	eventually(t, "the skipped version ends", func() bool { return f.page(1).ctx.Err() != nil })
	git(t, dir, "reset", "-q", "--hard", "HEAD~2")
	eventually(t, "back to what is shown", func() bool { return f.News().Next == nil })
}

func TestFollowsTheRemote(t *testing.T) {
	origin := repo(t)
	dir := t.TempDir()
	git(t, dir, "clone", "-q", origin, ".")
	f := follow(t, dir, gitx.Range{BaseRef: "origin/main", HeadRef: "origin/work"})
	commit(t, origin, "pushed")
	eventually(t, "the pushed commit", func() bool { n := f.News().Next; return n != nil && n.Total == 1 && n.Commits[0] == "pushed" })
}

func TestAnotherBranchIsAnotherReview(t *testing.T) {
	dir := repo(t)
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "HEAD"})
	if err := f.SameBranch(); err != nil {
		t.Error(err)
	}
	git(t, dir, "switch", "-qc", "other")
	if err := f.SameBranch(); err == nil || !strings.Contains(err.Error(), "go back to work,") {
		t.Errorf("got %v", err)
	}
	commit(t, dir, "elsewhere")
	time.Sleep(150 * time.Millisecond)
	if n := f.News().Next; n != nil {
		t.Errorf("%+v", n)
	}
	git(t, dir, "switch", "-q", "work")
	commit(t, dir, "here")
	eventually(t, "the commit in the branch", func() bool { n := f.News().Next; return n != nil && n.Commits[0] == "here" })
}

func TestMovedBaseAloneIsNoNews(t *testing.T) {
	dir := repo(t)
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "work"})
	git(t, dir, "switch", "-q", "main")
	commit(t, dir, "other work")
	git(t, dir, "switch", "-q", "work")
	time.Sleep(200 * time.Millisecond)
	if f.News().Next != nil || f.page(1) != nil {
		t.Errorf("the change is the same: %+v", f.News().Next)
	}
}

func TestReopen(t *testing.T) {
	dir := repo(t)
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "work"})
	commit(t, dir, "second")
	eventually(t, "news", func() bool { return f.News().Next != nil })
	head := f.served()
	done := make(chan error, 1)
	go func() { done <- f.Reopen(t.Context()) }()
	eventually(t, "the same commit opened again", func() bool { p := f.page(2); return p != nil && p.head == head })
	if f.page(0).ctx.Err() != nil {
		t.Error("the old version must work until the new one is ready")
	}
	close(f.page(2).ready)
	if err := <-done; err != nil || f.served() != head {
		t.Fatalf("%v, served %s", err, f.served())
	}
	eventually(t, "the old versions end", func() bool { return f.page(0).ctx.Err() != nil && f.page(1).ctx.Err() != nil })
	eventually(t, "the new commit is prepared with the new settings", func() bool { return f.page(3) != nil && f.News().Next != nil })

	ctx, cancel := context.WithCancel(t.Context())
	go func() { done <- f.Reopen(ctx) }()
	eventually(t, "once more", func() bool { return f.page(4) != nil })
	cancel()
	if err := <-done; err == nil || f.page(2).ctx.Err() != nil {
		t.Errorf("given up: %v", err)
	}
}

func TestFollowsWhatIsPulled(t *testing.T) {
	remote := repo(t)
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, remote, "update-ref", "refs/merge-requests/5/head", "work")
	git(t, filepath.Dir(clone), "clone", "-q", "--branch", "main", remote, clone)
	g, err := gitx.Open(t.Context(), clone)
	if err != nil {
		t.Fatal(err)
	}
	const ref = "refs/rabbithole/origin/merge-requests/5"
	pull := func(ctx context.Context) error { return g.FetchRef(ctx, "origin", "refs/merge-requests/5/head", ref) }
	if err := pull(t.Context()); err != nil {
		t.Fatal(err)
	}
	var names []string
	f := follow(t, clone, gitx.Range{BaseRef: "origin/main", HeadRef: ref}, func(res *gitx.Resolved, c *Config) {
		res.About.Name = "shop!5"
		c.Pull = pull
		open := c.Open
		c.Open = func(r gitx.Resolved) (Review, error) { names = append(names, r.HeadName()); return open(r) }
	})
	commit(t, remote, "second")
	git(t, remote, "update-ref", "refs/merge-requests/5/head", "work")
	eventually(t, "the next version", func() bool { return f.News().Next != nil })
	if n := f.News().Next; !slices.Equal(n.Commits, []string{"second"}) || !slices.Equal(names, []string{"shop!5", "shop!5"}) {
		t.Errorf("next %+v, names %v", n, names)
	}
	close(f.page(1).ready)
}

// A merged pull request is compared with the base before the merge, and stays so.
func TestKeepsTheBaseBeforeTheMerge(t *testing.T) {
	dir := repo(t)
	git(t, dir, "update-ref", "refs/rabbithole/base", "main")
	git(t, dir, "branch", "-f", "main", "work") // merged
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "work", BaseAt: "refs/rabbithole/base"}, func(res *gitx.Resolved, _ *Config) {
		if res.BaseRef != "main" || res.MergeBaseSHA == res.HeadSHA {
			t.Errorf("got %+v", res)
		}
	})
	time.Sleep(100 * time.Millisecond)
	if n := f.News().Next; n != nil {
		t.Errorf("a new version without new commits: %+v", n)
	}
}

func TestFollowsTheWorkingCopy(t *testing.T) {
	dir := repo(t)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, err := gitx.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.KeepObjects(filepath.Join(t.TempDir(), "objects")); err != nil {
		t.Fatal(err)
	}
	write("one")
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "HEAD"}, func(res *gitx.Resolved, c *Config) {
		c.Git = g
		if *res, err = gitx.Resolve(t.Context(), g, gitx.Range{Uncommitted: true}, false, nil); err != nil || !res.HasUncommitted() {
			t.Fatalf("%+v, %v", res, err)
		}
	})
	time.Sleep(200 * time.Millisecond)
	if n := f.News().Next; n != nil {
		t.Fatalf("nothing has changed, but %+v", n)
	}
	write("two")
	eventually(t, "the changed file", func() bool { return f.News().Next != nil })
	n := f.News().Next
	if !n.Files || n.Total != 0 || len(n.Commits) != 0 {
		t.Errorf("%+v", n)
	}
	write("one")
	eventually(t, "back to what is shown", func() bool { return f.News().Next == nil })
	commit(t, dir, "all of it")
	eventually(t, "the commit", func() bool {
		n := f.News().Next
		return n != nil && !n.Files && n.Total == 1 && n.Commits[0] == "all of it"
	})
}

func TestWaitsUntilFilesAreWritten(t *testing.T) {
	dir := repo(t)
	g, err := gitx.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.KeepObjects(filepath.Join(t.TempDir(), "objects")); err != nil {
		t.Fatal(err)
	}
	f := follow(t, dir, gitx.Range{BaseRef: "main", HeadRef: "HEAD"}, func(res *gitx.Resolved, c *Config) {
		c.Git, c.Every = g, 100*time.Millisecond
		if *res, err = gitx.Resolve(t.Context(), g, gitx.Range{Uncommitted: true}, false, nil); err != nil {
			t.Fatal(err)
		}
	})
	for i := range 60 { // much more often than it looks
		if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte(strings.Repeat("x", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if f.page(1) != nil {
		t.Error("a version was prepared while the file was being written")
	}
	eventually(t, "the last state", func() bool { return f.News().Next != nil })
}
