package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/github"
)

// newGitHub is the server of newGitLab with a pull request from a fork instead: 7 is
// open, 8 is merged into develop.
func newGitHub(t *testing.T) *codeServer {
	t.Helper()
	s := newGitLab(t)
	before := gitIn(t, s.remote, "rev-parse", "develop")
	gitIn(t, s.remote, "update-ref", "-d", "refs/merge-requests/7/head")
	gitIn(t, s.remote, "update-ref", "refs/pull/7/head", s.head)
	gitIn(t, s.remote, "update-ref", "refs/pull/8/head", s.head)
	const address = "git@github.com:team/shop.git"
	gitIn(t, s.clone, "remote", "set-url", "origin", address)
	gitIn(t, s.clone, "config", "url."+s.remote+".insteadOf", address)
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/user":
			_, _ = w.Write([]byte(`{"login":"ann"}`))
		case "/repos/team/shop/pulls/7":
			_, _ = w.Write([]byte(`{"title":"Fix the total","body":"SHOP-1","merged":false,"base":{"ref":"develop","sha":"` + before + `"}}`))
		case "/repos/team/shop/pulls/8":
			_, _ = w.Write([]byte(`{"title":"Fix the total","body":"SHOP-1","merged":true,"base":{"ref":"develop","sha":"` + before + `"}}`))
		}
	}))
	t.Cleanup(api.Close)
	s.link = "https://github.com/team/shop/pull/7/files"
	s.svc = gitHub()
	s.svc.client = func(_, token string) client { return github.Client{API: api.URL, Token: token, HTTP: api.Client()} }
	s.svc.signIn = func(context.Context, string) string { return "" }
	return s
}

func TestPullRequestWithoutAToken(t *testing.T) {
	s := newGitHub(t)
	before := gitIn(t, s.clone, "branch", "-a") + gitIn(t, s.clone, "status", "--porcelain")
	m, res := s.open(t)
	if res.HeadSHA != s.head || res.HeadRef != "refs/rabbithole/origin/pull/7" || res.BaseRef != "origin/main" || m.about.Name != "shop#7" || m.about.Link != "https://github.com/team/shop/pull/7" {
		t.Errorf("got %+v, %+v", res, m)
	}
	if len(m.about.Notes) != 1 || !strings.Contains(m.about.Notes[0], "rabbithole init github") {
		t.Errorf("the guess is not mentioned: %q", m.about.Notes)
	}
	if after := gitIn(t, s.clone, "branch", "-a") + gitIn(t, s.clone, "status", "--porcelain"); after != before {
		t.Errorf("the clone has changed:\n%s\n%s", before, after)
	}
}

func TestPullRequestWithAToken(t *testing.T) {
	check := func(t *testing.T, s *codeServer) {
		t.Helper()
		if m, res := s.open(t); res.BaseRef != "origin/develop" || m.task != "Fix the total\n\nSHOP-1" || len(m.about.Notes) != 0 {
			t.Errorf("got %+v, task %q, notes %q", res, m.task, m.about.Notes)
		}
	}
	t.Run("saved", func(t *testing.T) {
		s := newGitHub(t)
		if err := config.SaveSecret(s.opts.home, "github:https://github.com", "good"); err != nil {
			t.Fatal(err)
		}
		s.svc.signIn = func(context.Context, string) string { t.Error("another program was asked"); return "" }
		check(t, s)
	})
	t.Run("of GitHub CLI", func(t *testing.T) {
		s := newGitHub(t)
		s.svc.signIn = func(context.Context, string) string { return "good" }
		check(t, s)
		if err := config.SaveSecret(s.opts.home, "github:https://github.com", "expired"); err != nil {
			t.Fatal(err)
		}
		check(t, s)
	})
}

// The token of GitHub CLI goes to the public GitHub only, whatever a link says.
func TestGitHubCLITokenStaysHome(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret")
	t.Setenv("GH_ENTERPRISE_TOKEN", "secret")
	for _, site := range []string{"https://evil.example", "https://github.com.evil.example", "http://github.com"} {
		if got := ghToken(t.Context(), site); got != "" {
			t.Errorf("a token for %s", site)
		}
	}
}

func TestMergedPullRequest(t *testing.T) {
	s := newGitHub(t)
	s.svc.signIn = func(context.Context, string) string { return "good" }
	checkMerged(t, s)
}

func TestMergedMergeRequest(t *testing.T) {
	s := newGitLab(t)
	if err := config.SaveSecret(s.opts.home, gitLab().secret("https://git.corp.example"), "good"); err != nil {
		t.Fatal(err)
	}
	checkMerged(t, s)
}

func checkMerged(t *testing.T, s *codeServer) {
	t.Helper()
	gitIn(t, s.remote, "branch", "-f", "develop", s.head) // merged
	s.link = strings.Replace(s.link, "/7", "/8", 1)
	for _, gone := range []bool{false, true} {
		if gone {
			gitIn(t, s.remote, "branch", "-D", "develop")
			gitIn(t, s.clone, "fetch", "-q", "--prune")
		}
		m, res := s.open(t)
		if res.BaseRef != "origin/develop" || res.HeadSHA != s.head || res.MergeBaseSHA == s.head {
			t.Errorf("branch deleted %t: nothing is left to review: %+v", gone, res)
		}
		if len(m.about.Notes) != 1 || !strings.Contains(m.about.Notes[0], "is merged") {
			t.Errorf("notes %q", m.about.Notes)
		}
	}
}

func TestInitGitHub(t *testing.T) {
	s := newGitHub(t)
	ask := answers()
	ask.readSecret = func(context.Context, string) (string, error) { return "good", nil }
	if err := initService(t.Context(), s.opts.home, github.Site, ask, s.svc, false); err != nil {
		t.Fatal(err)
	}
	if v, err := config.LoadSecret(s.opts.home, "github:https://github.com"); err != nil || v != "good" {
		t.Errorf("saved %q, %v", v, err)
	}
}

func TestParseLinkOfNeither(t *testing.T) {
	_, _, err := parseLink("https://me:secret@github.com/team/shop/issues/3")
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "pull") || !strings.Contains(err.Error(), "merge_requests") {
		t.Errorf("got %v", err)
	}
}
