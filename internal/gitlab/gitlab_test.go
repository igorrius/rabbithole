package gitlab

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/forge"
)

func TestParseLink(t *testing.T) {
	want := MR{Site: "https://git.corp.example", Project: "team/sub/shop", Number: 42}
	for _, link := range []string{
		"https://git.corp.example/team/sub/shop/-/merge_requests/42",
		"https://Git.Corp.Example/team/sub/shop/-/merge_requests/42/",
		"https://git.corp.example/team/sub/shop/-/merge_requests/42/diffs?tab=x#note_1",
		"https://someone@git.corp.example/team/sub/shop/merge_requests/42",
		" https://git.corp.example/team/sub/shop/-/merge_requests/42 ",
	} {
		if got, err := ParseLink(link); err != nil || got != want {
			t.Errorf("ParseLink(%q) = %+v, %v", link, got, err)
		}
	}
	if want.Link() != "https://git.corp.example/team/sub/shop/-/merge_requests/42" || want.Name() != "shop!42" {
		t.Errorf("Link %q, Name %q", want.Link(), want.Name())
	}
	for _, link := range []string{
		"https://git.corp.example/team/shop", "https://git.corp.example/team/shop/-/merge_requests/", "https://git.corp.example/team/shop/-/merge_requests/new",
		"https://git.corp.example/-/merge_requests/1", "https://git.corp.example/shop/-/merge_requests/1", "ftp://x/a/b/-/merge_requests/1", "main..feat",
		"https://git.corp.example/team/shop/-/merge_requests/-4",
	} {
		if got, err := ParseLink(link); err == nil {
			t.Errorf("ParseLink(%q) = %+v, want an error", link, got)
		}
	}
	if _, err := ParseLink("https://me:secret@git.corp.example/x"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("the password is shown: %v", err)
	}
}

func TestMatch(t *testing.T) {
	m := MR{Site: "https://git.corp.example:8443", Project: "team/sub/shop", Number: 1}
	for remote, want := range map[string]forge.Match{
		"https://git.corp.example:8443/team/sub/shop.git":   forge.SameProject,
		"https://oauth2:tok@git.corp.example/Team/sub/shop": forge.SameProject,
		"git@git.corp.example:team/sub/shop.git":            forge.SameProject,
		"ssh://git@git.corp.example:2222/team/sub/shop.git": forge.SameProject,
		"git@work:team/sub/shop.git":                        forge.SamePath,
		"git@git.corp.example:other/sub/shop.git":           forge.Other,
		"git@git.corp.example:sub/shop-two.git":             forge.Other,
		"/srv/team/sub/shop":                                forge.Other,
		"../shop":                                           forge.Other,
		"":                                                  forge.Other,
	} {
		if got := m.Match(remote); got != want {
			t.Errorf("Match(%q) = %d, want %d", remote, got, want)
		}
	}
	under := MR{Site: "https://example.com", Project: "gitlab/team/shop", Number: 1}
	if under.Match("git@example.com:team/shop.git") != forge.SameProject || under.Match("git@example.com:shop.git") != forge.Other || under.Match("git@work:team/shop.git") != forge.Other {
		t.Error("GitLab under a path")
	}
}

func TestDetails(t *testing.T) {
	var gone int
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { gone++ }))
	defer elsewhere.Close()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("%s: only reading is allowed", r.Method)
		case r.URL.EscapedPath() == "/api/v4/projects/moved%2Fshop/merge_requests/7":
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		case r.Header.Get("PRIVATE-TOKEN") != "tok":
			http.Error(w, `{"message":"404 Project Not Found"}`, http.StatusNotFound)
		case r.URL.EscapedPath() == "/api/v4/projects/team%2Fshop/merge_requests/7":
			_, _ = w.Write([]byte(`{"title":"Fix","description":"Why","target_branch":"develop","state":"opened","diff_refs":{"base_sha":"abc"}}`))
		case r.URL.EscapedPath() == "/api/v4/projects/team%2Fshop/merge_requests/8":
			_, _ = w.Write([]byte(`{"title":"Fix","target_branch":"develop","state":"merged","diff_refs":{"base_sha":"abc","head_sha":"def","start_sha":"abd"}}`))
		case r.URL.Path == "/api/v4/user":
			_, _ = w.Write([]byte(`{"username":"ann"}`))
		}
	}))
	defer s.Close()
	c := Client{Site: s.URL, Token: "tok", HTTP: s.Client()}
	if d, err := c.Details(t.Context(), "team/shop", 7); err != nil || d != (forge.Details{Title: "Fix", Description: "Why", TargetBranch: "develop"}) {
		t.Errorf("Details = %+v, %v", d, err)
	}
	if d, err := c.Details(t.Context(), "team/shop", 8); err != nil || d.MergedInto != "abc" {
		t.Errorf("a merged one: %+v, %v", d, err)
	}
	if u, err := c.User(t.Context()); err != nil || u != "ann" {
		t.Errorf("User = %q, %v", u, err)
	}
	if _, err := c.Details(t.Context(), "moved/shop", 7); !errors.Is(err, forge.ErrNoAccess) || gone > 0 {
		t.Errorf("a redirect: %v, followed %d times", err, gone)
	}
	c.Token = ""
	if _, err := c.Details(t.Context(), "team/shop", 7); !errors.Is(err, forge.ErrNoAccess) {
		t.Errorf("without a token: %v", err)
	}
	if _, err := (Client{Site: elsewhere.URL, Token: "tok"}).User(t.Context()); !errors.Is(err, forge.ErrNotSafe) || gone > 0 {
		t.Errorf("over http: %v", err)
	}
}
