package github

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/forge"
)

func TestParseLink(t *testing.T) {
	want := PR{Site: "https://github.com", Project: "team/shop", Number: 42}
	for _, link := range []string{
		"https://github.com/team/shop/pull/42",
		"https://www.GitHub.com/team/shop/pull/42/",
		"http://github.com/team/shop/pull/42",
		"https://github.com/team/shop/pull/42/files?w=1#diff-1",
		"https://github.com/team/shop/pull/42/commits/1a2b3c4",
		"https://me@github.com/team/shop/pull/42",
		" https://github.com/team/shop/pull/42 ",
	} {
		if got, err := ParseLink(link); err != nil || got != want {
			t.Errorf("ParseLink(%q) = %+v, %v", link, got, err)
		}
	}
	if want.Link() != "https://github.com/team/shop/pull/42" || want.Name() != "shop#42" || want.Ref() != "refs/pull/42/head" {
		t.Errorf("Link %q, Name %q, Ref %q", want.Link(), want.Name(), want.Ref())
	}
	if got, err := ParseLink("https://git.corp.example/team/shop/pull/1"); err != nil || got.Site != "https://git.corp.example" {
		t.Errorf("GitHub Enterprise: %+v, %v", got, err)
	}
	for _, link := range []string{
		"https://github.com/team/shop", "https://github.com/team/shop/pull/", "https://github.com/team/shop/pull/new", "https://github.com/team/shop/pulls",
		"https://github.com/team/shop/issues/4", "https://github.com/shop/pull/1", "https://github.com//shop/pull/1", "https://github.com/a/b/c/pull/1",
		"https://github.com/team/shop/pull/-4", "ftp://github.com/team/shop/pull/1", "main..feat",
	} {
		if got, err := ParseLink(link); err == nil {
			t.Errorf("ParseLink(%q) = %+v, want an error", link, got)
		}
	}
	if _, err := ParseLink("https://me:secret@github.com/x"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("the password is shown: %v", err)
	}
}

func TestAPI(t *testing.T) {
	for site, want := range map[string]string{
		"https://github.com":       "https://api.github.com",
		"https://corp.ghe.com":     "https://api.corp.ghe.com",
		"https://git.corp.example": "https://git.corp.example/api/v3",
	} {
		if got := NewClient(site, "").API; got != want {
			t.Errorf("API of %s = %s, want %s", site, got, want)
		}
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
		case r.URL.Path == "/repos/team/busy/pulls/7":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/repos/team/away/pulls/7":
			http.Redirect(w, r, elsewhere.URL, http.StatusMovedPermanently)
		case r.URL.Path == "/repos/team/old/pulls/7":
			http.Redirect(w, r, "/repositories/1/pulls/7", http.StatusMovedPermanently)
		case r.Header.Get("Authorization") != "Bearer tok":
			http.NotFound(w, r)
		case r.URL.Path == "/repos/team/shop/pulls/7", r.URL.Path == "/repositories/1/pulls/7":
			_, _ = w.Write([]byte(`{"title":"Fix","body":null,"merged":false,"base":{"ref":"develop","sha":"abc"}}`))
		case r.URL.Path == "/repos/team/shop/pulls/8":
			_, _ = w.Write([]byte(`{"title":"Fix","body":"Why","merged":true,"base":{"ref":"develop","sha":"abc"}}`))
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"ann"}`))
		}
	}))
	defer s.Close()
	c := Client{API: s.URL, Token: "tok", HTTP: s.Client()}
	for _, project := range []string{"team/shop", "team/old"} { // renamed: GitHub points to the new place
		if d, err := c.Details(t.Context(), project, 7); err != nil || d != (forge.Details{Title: "Fix", TargetBranch: "develop"}) {
			t.Errorf("Details of %s = %+v, %v", project, d, err)
		}
	}
	if d, err := c.Details(t.Context(), "team/shop", 8); err != nil || d != (forge.Details{Title: "Fix", Description: "Why", TargetBranch: "develop", MergedInto: "abc"}) {
		t.Errorf("a merged one: %+v, %v", d, err)
	}
	if u, err := c.User(t.Context()); err != nil || u != "ann" {
		t.Errorf("User = %q, %v", u, err)
	}
	if _, err := c.Details(t.Context(), "team/away", 7); !errors.Is(err, forge.ErrNoAccess) || gone > 0 {
		t.Errorf("a redirect to another server: %v, followed %d times", err, gone)
	}
	if _, err := c.Details(t.Context(), "team/busy", 7); !errors.Is(err, forge.ErrLimit) {
		t.Errorf("over the limit: %v", err)
	}
	c.Token = ""
	if _, err := c.Details(t.Context(), "team/shop", 7); !errors.Is(err, forge.ErrNoAccess) {
		t.Errorf("without a token: %v", err)
	}
	if _, err := (Client{API: elsewhere.URL, Token: "tok"}).User(t.Context()); !errors.Is(err, forge.ErrNotSafe) || gone > 0 {
		t.Errorf("over http: %v", err)
	}
}

func TestDiscussions(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s: only reading is allowed", r.Method)
		}
		switch r.URL.Path {
		case "/repos/ann/shop/pulls/7/comments":
			_, _ = w.Write([]byte(`[
				{"id":1,"body":"Why?","user":{"login":"ann"},"path":"a.go","side":"RIGHT","line":5,"commit_id":"new","original_line":4,"original_commit_id":"first","created_at":"2026-12-16T10:00:00Z"},
				{"id":2,"body":"Moved","user":{"login":"ann"},"path":"a.go","side":"LEFT","line":null,"commit_id":"new","original_line":9,"original_commit_id":"first"},
				{"id":3,"body":"Because","user":{"login":"bob"},"path":"a.go","in_reply_to_id":1},
				{"id":4,"body":"Split it","user":null,"path":"a.go","subject_type":"file","side":"RIGHT","line":1,"commit_id":"new"}]`))
		case "/repos/ann/shop/issues/7/comments":
			_, _ = w.Write([]byte(`[{"id":5,"body":"Nice","user":{"login":"bob"},"created_at":"2026-12-16T12:00:00Z"}]`))
		case "/repos/ann/shop/pulls/7/reviews":
			_, _ = w.Write([]byte(`[
				{"id":6,"body":"Two questions","state":"COMMENTED","user":{"login":"ann"},"submitted_at":"2026-12-16T11:00:00Z"},
				{"id":7,"body":"","state":"APPROVED","user":{"login":"bob"}},
				{"id":8,"body":"a draft","state":"PENDING","user":{"login":"ann"}}]`))
		default:
			t.Errorf("asked for %s", r.URL)
		}
	}))
	defer s.Close()
	got, err := Client{Web: Site, API: s.URL, HTTP: s.Client()}.Discussions(t.Context(), "ann/shop", 7)
	if err != nil || len(got) != 5 {
		t.Fatalf("%+v, %v", got, err)
	}
	if d := got[0]; d.Path != "a.go" || d.Side != "new" || d.Line != 5 || d.Commit != "new" || len(d.Notes) != 2 || d.Notes[1].Author != "bob" || d.Notes[0].Link != "https://github.com/ann/shop/pull/7#discussion_r1" {
		t.Errorf("on a line: %+v", d)
	}
	if d := got[1]; d.Side != "old" || d.Line != 9 || d.Commit != "first" {
		t.Errorf("on a line that has changed since: %+v", d)
	}
	if d := got[2]; d.Line != 0 || d.Path != "a.go" || d.Notes[0].Author != "ghost" {
		t.Errorf("on a file: %+v", d)
	}
	if got[3].Notes[0].Body != "Two questions" || got[4].Notes[0].Body != "Nice" || got[3].Notes[0].Link != "https://github.com/ann/shop/pull/7#pullrequestreview-6" || got[4].Notes[0].Link != "https://github.com/ann/shop/pull/7#issuecomment-5" {
		t.Errorf("general ones: %+v", got[3:])
	}
}

func TestSend(t *testing.T) {
	var sent []string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":9}`))
	}))
	defer s.Close()
	c := Client{Web: Site, API: s.URL, Token: "tok", HTTP: s.Client()}
	for _, x := range []struct {
		m      forge.Message
		anchor string
	}{
		{forge.Message{Body: "a", Line: &forge.Line{Head: "h", OldPath: "a.go", NewPath: "b.go", OldNo: 4, NewNo: 5}}, "discussion_r9"},
		{forge.Message{Body: "b", Line: &forge.Line{Head: "h", OldPath: "a.go", NewPath: "b.go", OldNo: 4}}, "discussion_r9"},
		{forge.Message{Body: "c", Thread: true}, "issuecomment-9"},
	} {
		if link, err := c.Send(t.Context(), "ann/shop", 7, x.m); err != nil || link != "https://github.com/ann/shop/pull/7#"+x.anchor {
			t.Errorf("%q, %v", link, err)
		}
	}
	want := []string{
		`POST /repos/ann/shop/pulls/7/comments {"body":"a","commit_id":"h","line":5,"path":"b.go","side":"RIGHT"}`,
		`POST /repos/ann/shop/pulls/7/comments {"body":"b","commit_id":"h","line":4,"path":"b.go","side":"LEFT"}`,
		`POST /repos/ann/shop/issues/7/comments {"body":"c"}`,
	}
	if !slices.Equal(sent, want) {
		t.Errorf("sent:\n%s", strings.Join(sent, "\n"))
	}
}

func TestResolveAndReply(t *testing.T) {
	var got []string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/api/v3/repos/ann/shop/pulls/7/comments" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":1,"body":"a","path":"a.go","line":5,"commit_id":"x"},{"id":2,"body":"b","path":"a.go","line":6,"commit_id":"x"}]`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[]`))
		case r.URL.Path == "/api/graphql" && strings.Contains(string(body), "reviewThreads"):
			if strings.Contains(string(body), `"after":null`) {
				_, _ = w.Write([]byte(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":true,"endCursor":"next"},"nodes":[{"id":"T1","isResolved":true,"comments":{"nodes":[{"databaseId":1}]}}]}}}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"T2","isResolved":false,"comments":{"nodes":[{"databaseId":2}]}}]}}}}}`))
		case r.URL.Path == "/api/graphql" && strings.Contains(string(body), "no rights"):
			_, _ = w.Write([]byte(`{"data":null,"errors":[{"type":"FORBIDDEN","message":"not by this token"}]}`))
		default:
			got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer s.Close()
	c := Client{Web: Site, API: s.URL + "/api/v3", Token: "tok", HTTP: s.Client()}
	list, err := c.Discussions(t.Context(), "ann/shop", 7)
	if err != nil || len(list) != 2 || !list[0].Resolved || list[0].Thread != "T1" || list[1].Resolved || list[1].Thread != "T2" {
		t.Fatalf("%+v, %v", list, err)
	}
	if err := errors.Join(c.Resolve(t.Context(), "ann/shop", 7, list[1], true), c.Resolve(t.Context(), "ann/shop", 7, list[0], false), c.Reply(t.Context(), "ann/shop", 7, list[0], "Yes"), c.Reply(t.Context(), "ann/shop", 7, forge.Discussion{ID: "issuecomment-5"}, "Thanks"),
		c.Edit(t.Context(), "ann/shop", 7, list[0], "Better"), c.Edit(t.Context(), "ann/shop", 7, forge.Discussion{Notes: []forge.Note{{ID: "5"}}}, "Best")); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{`{ resolveReviewThread(`, `unresolveReviewThread(`, `/api/v3/repos/ann/shop/pulls/7/comments/1/replies {"body":"Yes"}`, `/api/v3/repos/ann/shop/issues/7/comments {"body":"Thanks"}`,
		`PATCH /api/v3/repos/ann/shop/pulls/comments/1 {"body":"Better"}`, `PATCH /api/v3/repos/ann/shop/issues/comments/5 {"body":"Best"}`} {
		if !strings.Contains(got[i], want) {
			t.Errorf("%d: %s", i, got[i])
		}
	}
	if err := c.Resolve(t.Context(), "", 0, forge.Discussion{Thread: "no rights"}, true); !errors.Is(err, forge.ErrNoAccess) {
		t.Errorf("an error in an answer that looks fine: %v", err)
	}
}
