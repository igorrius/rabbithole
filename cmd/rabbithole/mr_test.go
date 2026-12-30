package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/appdir"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/gitlab"
	"github.com/igorrius/rabbithole/internal/gitx"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// codeServer is a project team/shop of GitLab or GitHub with request 7 into develop, whose
// default branch is main, and a clone of it.
type codeServer struct {
	remote, clone, head string
	opts                mrOptions
	link                string
	svc                 *codeHost
}

func newGitLab(t *testing.T) *codeServer {
	t.Helper()
	home := t.TempDir()
	t.Setenv("RABBITHOLE_HOME", home)
	dir := t.TempDir()
	s := &codeServer{remote: filepath.Join(dir, "remote"), clone: filepath.Join(dir, "clone")}
	gitIn(t, dir, "init", "-q", "-b", "main", s.remote)
	gitIn(t, s.remote, "commit", "-q", "--allow-empty", "-m", "start")
	gitIn(t, s.remote, "branch", "develop")
	gitIn(t, s.remote, "switch", "-q", "--detach")
	gitIn(t, s.remote, "commit", "-q", "--allow-empty", "-m", "change")
	before := gitIn(t, s.remote, "rev-parse", "develop")
	s.head = gitIn(t, s.remote, "rev-parse", "HEAD")
	gitIn(t, s.remote, "update-ref", "refs/merge-requests/8/head", s.head)
	gitIn(t, s.remote, "update-ref", "refs/merge-requests/7/head", s.head)
	gitIn(t, s.remote, "switch", "-q", "main")
	gitIn(t, dir, "clone", "-q", s.remote, s.clone)
	// The address is that of GitLab; git is told to read the folder instead.
	gitIn(t, s.clone, "remote", "set-url", "origin", "git@git.corp.example:team/shop.git")
	gitIn(t, s.clone, "config", "url."+s.remote+".insteadOf", "git@git.corp.example:team/shop.git")

	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token := r.Header.Get("PRIVATE-TOKEN"); token != "good" && token != "writes" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/v4/user" {
			_, _ = w.Write([]byte(`{"username":"ann"}`))
			return
		}
		if r.URL.Path == "/api/v4/personal_access_tokens/self" {
			_, _ = w.Write([]byte(map[string]string{"good": `{"scopes":["read_api"]}`, "writes": `{"scopes":["api"]}`}[r.Header.Get("PRIVATE-TOKEN")]))
			return
		}
		if r.Method == http.MethodPost {
			if r.Header.Get("PRIVATE-TOKEN") != "writes" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":5}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/discussions") {
			_, _ = w.Write([]byte(`[{"id":"d","notes":[{"id":1,"body":"Why?","author":{"username":"bob"}}]}]`))
			return
		}
		state := "opened"
		if strings.HasSuffix(r.URL.Path, "/8") {
			state = "merged"
		}
		_, _ = w.Write([]byte(`{"title":"Fix the total","description":"SHOP-1","target_branch":"develop","state":"` + state + `","diff_refs":{"base_sha":"` + before + `"}}`))
	}))
	t.Cleanup(api.Close)
	s.link = "https://git.corp.example/team/shop/-/merge_requests/7/diffs"
	s.opts = mrOptions{repo: s.clone, fetch: true, home: home, progress: func(string, ...any) {}}
	s.svc = gitLab()
	s.svc.client = func(_, token string) client { return gitlab.Client{Site: api.URL, Token: token, HTTP: api.Client()} }
	return s
}

func (s *codeServer) try(t *testing.T) (*mergeRequest, error) {
	t.Helper()
	mr, svc, err := parseLink(s.link)
	if err != nil || svc.id != s.svc.id {
		t.Fatalf("parseLink(%q): %+v, %v", s.link, svc, err)
	}
	return openMergeRequest(t.Context(), mr, s.svc, s.opts)
}

func (s *codeServer) open(t *testing.T) (*mergeRequest, gitx.Resolved) {
	t.Helper()
	m, err := s.try(t)
	if err != nil {
		t.Fatal(err)
	}
	res, err := gitx.Resolve(t.Context(), m.git, m.rg, s.opts.fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m, res
}

func TestMergeRequestWithoutAToken(t *testing.T) {
	s := newGitLab(t)
	before := gitIn(t, s.clone, "branch", "-a") + gitIn(t, s.clone, "status", "--porcelain")
	m, res := s.open(t)
	if res.HeadSHA != s.head || res.BaseRef != "origin/main" || m.task != "" || m.about.Name != "shop!7" || m.about.Service != "GitLab" || m.about.Link != "https://git.corp.example/team/shop/-/merge_requests/7" {
		t.Errorf("got %+v, %+v", res, m)
	}
	if len(m.about.Notes) != 1 || !strings.Contains(m.about.Notes[0], "--base") {
		t.Errorf("the guess is not mentioned: %q", m.about.Notes)
	}
	if after := gitIn(t, s.clone, "branch", "-a") + gitIn(t, s.clone, "status", "--porcelain"); after != before {
		t.Errorf("the clone has changed:\n%s\n%s", before, after)
	}

	s.opts.base = "develop"
	if m, res := s.open(t); res.BaseRef != "origin/develop" || len(m.about.Notes) != 0 {
		t.Errorf("--base: %+v, notes %q", res, m.about.Notes)
	}
}

func TestMergeRequestWithAToken(t *testing.T) {
	s := newGitLab(t)
	if err := config.SaveSecret(s.opts.home, gitLab().secret("https://git.corp.example"), "good"); err != nil {
		t.Fatal(err)
	}
	if m, res := s.open(t); res.BaseRef != "origin/develop" || m.task != "Fix the total\n\nSHOP-1" || len(m.about.Notes) != 0 {
		t.Errorf("got %+v, task %q, notes %q", res, m.task, m.about.Notes)
	}
	if err := config.SaveSecret(s.opts.home, gitLab().secret("https://git.corp.example"), "expired"); err != nil {
		t.Fatal(err)
	}
	if m, res := s.open(t); res.BaseRef != "origin/main" || len(m.about.Notes) != 2 {
		t.Errorf("a token that does not work: %+v, notes %q", res, m.about.Notes)
	}
}

func TestMergeRequestFindsTheClone(t *testing.T) {
	s := newGitLab(t)
	s.opts.repo = t.TempDir() // not a repository
	if _, err := s.try(t); err == nil || !strings.Contains(err.Error(), "--repo") {
		t.Errorf("no clone is known: %v", err)
	}
	for _, root := range []string{filepath.Join(t.TempDir(), "deleted"), s.clone} {
		if err := appdir.Remember(root); err != nil {
			t.Fatal(err)
		}
	}
	if m, _ := s.open(t); m.git.Root != realPath(t, s.clone) {
		t.Errorf("opened %s", m.git.Root)
	}
	other := t.TempDir()
	gitIn(t, other, "init", "-q")
	s.opts.repo, s.opts.repoGiven = other, true
	if _, err := s.try(t); err == nil || !strings.Contains(err.Error(), "team/shop") {
		t.Errorf("another repository was asked for: %v", err)
	}
}

func TestMergeRequestThroughAnAlias(t *testing.T) {
	s := newGitLab(t)
	gitIn(t, s.clone, "remote", "set-url", "origin", "work:team/shop.git")
	gitIn(t, s.clone, "config", "url."+s.remote+".insteadOf", "work:team/shop.git")
	if _, res := s.open(t); res.HeadSHA != s.head {
		t.Errorf("got %+v", res)
	}
}

func TestMergeRequestOffline(t *testing.T) {
	s := newGitLab(t)
	s.open(t)
	if err := os.Rename(s.remote, s.remote+"-away"); err != nil {
		t.Fatal(err)
	}
	m, res := s.open(t)
	if res.HeadSHA != s.head || !strings.Contains(strings.Join(m.about.Notes, "\n"), "last known") {
		t.Errorf("got %+v, notes %q", res, m.about.Notes)
	}
	s.link = strings.Replace(s.link, "/7", "/8", 1)
	if _, err := s.try(t); err == nil {
		t.Error("an unknown merge request was opened")
	}
}

func TestInitGitLab(t *testing.T) {
	s := newGitLab(t)
	saved := func() string {
		v, err := config.LoadSecret(s.opts.home, gitLab().secret("https://git.corp.example"))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	run := func(address, token string) error {
		ask := answers()
		ask.readSecret = func(context.Context, string) (string, error) { return token, nil }
		return initService(t.Context(), s.opts.home, address, ask, s.svc)
	}
	if err := run("git.corp.example", "bad"); err == nil || saved() != "" {
		t.Errorf("a token that does not work: %v, saved %q", err, saved())
	}
	if err := run("http://git.corp.example", "good"); err == nil {
		t.Error("http was accepted")
	}
	if err := run(s.link, " good\n"); err != nil || saved() != "good" {
		t.Errorf("%v, saved %q", err, saved())
	}
	if err := run("git.corp.example", ""); err != nil || saved() != "" {
		t.Errorf("removing: %v, saved %q", err, saved())
	}
}

func realPath(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscussionsOfAMergeRequest(t *testing.T) {
	s := newGitLab(t)
	m, _ := s.open(t)
	if _, err := m.discussions(t.Context(), s.opts.home); err == nil || !strings.Contains(err.Error(), "rabbithole init gitlab https://git.corp.example") {
		t.Errorf("without a token: %v", err)
	}
	// Entered while the review is open.
	if err := config.SaveSecret(s.opts.home, gitLab().secret("https://git.corp.example"), "good"); err != nil {
		t.Fatal(err)
	}
	if list, err := m.discussions(t.Context(), s.opts.home); err != nil || len(list) != 1 || list[0].Notes[0].Body != "Why?" {
		t.Errorf("got %+v, %v", list, err)
	}
}

func TestOneTokenForAll(t *testing.T) {
	s := newGitLab(t)
	m, _ := s.open(t)
	l := linked{m, s.opts.home}
	site := "https://git.corp.example"
	save := func(key, token string) {
		t.Helper()
		if err := config.SaveSecret(s.opts.home, key, token); err != nil {
			t.Fatal(err)
		}
	}
	save(gitLab().secret(site), "good")
	if _, err := l.Send(t.Context(), forge.Message{Body: "x"}); err == nil || !strings.Contains(err.Error(), "`rabbithole init gitlab "+site+"`") {
		t.Errorf("a token that only reads: %v", err)
	}

	// The second token of v0.53 does everything, also where the first one is no good.
	save(gitLab().oldWriteSecret(site), "writes")
	save(gitLab().secret(site), "expired")
	if link, err := l.Send(t.Context(), forge.Message{Body: "x"}); err != nil || !strings.HasSuffix(link, "/merge_requests/7#note_5") {
		t.Errorf("%q, %v", link, err)
	}
	if list, err := l.Discussions(t.Context()); err != nil || len(list) != 1 {
		t.Errorf("%+v, %v", list, err)
	}
	save(gitLab().oldWriteSecret(site), "expired")
	save(gitLab().secret(site), "good")
	if list, err := l.Discussions(t.Context()); err != nil || len(list) != 1 {
		t.Errorf("the other one is not tried: %+v, %v", list, err)
	}

	// A new one replaces both.
	var out strings.Builder
	ask := &prompt{out: &out, terminal: true, readSecret: func(context.Context, string) (string, error) { return "writes", nil }}
	if err := initService(t.Context(), s.opts.home, site, ask, s.svc); err != nil {
		t.Fatal(err)
	}
	if got, err := gitLab().tokens(s.opts.home, site); err != nil || len(got) != 1 || got[0] != "writes" {
		t.Errorf("saved %q, %v", got, err)
	}
	if !strings.Contains(out.String(), "scopes=api") || strings.Contains(out.String(), "can only read:") {
		t.Errorf("printed %s", out.String())
	}
	out.Reset()
	ask.readSecret = func(context.Context, string) (string, error) { return "good", nil }
	if err := initService(t.Context(), s.opts.home, site, ask, s.svc); err != nil || !strings.Contains(out.String(), "can only read:") {
		t.Errorf("%v, printed %s", err, out.String())
	}
}

// After a push GitLab moves all discussions to the new commit at once, before it is fetched here.
func TestCommitsOfDiscussionsAreFetched(t *testing.T) {
	s := newGitLab(t)
	m, _ := s.open(t)
	gitIn(t, s.remote, "switch", "-q", "--detach", s.head)
	gitIn(t, s.remote, "commit", "-q", "--allow-empty", "-m", "more")
	pushed := gitIn(t, s.remote, "rev-parse", "HEAD")
	gitIn(t, s.remote, "update-ref", "refs/merge-requests/7/head", pushed)
	on := func(commit string) []forge.Discussion { return []forge.Discussion{{Commit: commit}, {}} }

	m.bring(t.Context(), on("--output=x"))
	if _, err := m.git.RevParse(t.Context(), pushed); err == nil {
		t.Fatal("fetched without a reason")
	}
	m.bring(t.Context(), on(pushed))
	if _, err := m.git.RevParse(t.Context(), pushed); err != nil {
		t.Error(err)
	}
	// One that is gone is asked for once.
	gone := strings.Repeat("a", 40)
	m.bring(t.Context(), on(gone))
	if !m.missing[gone] {
		t.Errorf("%v", m.missing)
	}
}
