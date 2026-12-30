package gitlab

import (
	"context"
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

func TestDiscussions(t *testing.T) {
	plain := `{"id":"p","notes":[{"id":1,"body":"general","author":{"name":"Ann Lee","username":"ann"}}]}`
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/api/v4/projects/team%2Fshop/merge_requests/7/discussions" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if r.URL.Query().Get("page") == "1" { // a full page: there may be more
			_, _ = w.Write([]byte("[" + strings.Repeat(plain+",", 99) + plain + "]"))
			return
		}
		_, _ = w.Write([]byte(`[
			{"id":"s","notes":[{"id":2,"system":true,"body":"added 1 commit"}]},
			{"id":"new","notes":[
				{"id":3,"body":"Why?","author":{"username":"ann"},"created_at":"2026-12-16T10:00:00Z","resolvable":true,"resolved":false,"position":{"position_type":"text","head_sha":"abc","old_path":"a.go","new_path":"b.go","old_line":4,"new_line":5}},
				{"id":4,"body":"Because","author":{"name":"Bob"},"resolvable":true,"resolved":false}]},
			{"id":"old","notes":[{"id":5,"body":"Keep it","resolvable":true,"resolved":true,"position":{"position_type":"text","base_sha":"def","head_sha":"abc","old_path":"a.go","new_path":"b.go","old_line":9,"new_line":null}}]},
			{"id":"file","notes":[{"id":6,"body":"Split it","position":{"position_type":"file","head_sha":"abc","old_path":"a.go","new_path":"b.go"}}]}]`))
	}))
	defer s.Close()
	got, err := Client{Site: s.URL, Token: "tok", HTTP: s.Client()}.Discussions(t.Context(), "team/shop", 7)
	if err != nil || len(got) != 103 {
		t.Fatalf("%d discussions, %v", len(got), err)
	}
	if d := got[0]; d.Path != "" || d.Notes[0].Author != "Ann Lee" || d.Notes[0].Link != s.URL+"/team/shop/-/merge_requests/7#note_1" {
		t.Errorf("a general one: %+v", d)
	}
	d := got[100]
	if d.ID != "new" || d.Thread != "new" || d.Path != "b.go" || d.Side != "new" || d.Line != 5 || d.Commit != "abc" || d.Resolved || len(d.Notes) != 2 || d.Notes[0].Author != "ann" || d.Notes[0].ID == "" || d.Notes[0].CreatedAt.IsZero() || d.Notes[1].Body != "Because" {
		t.Errorf("on a line: %+v", d)
	}
	if d := got[101]; d.Side != "old" || d.Base != "def" || d.Line != 9 || !d.Resolved {
		t.Errorf("on a deleted line: %+v", d)
	}
	if d := got[102]; d.Path != "b.go" || d.Line != 0 {
		t.Errorf("on a file: %+v", d)
	}
}

func TestSend(t *testing.T) {
	var sent []string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch path := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4/projects/team%2Fshop/merge_requests/7/"); {
		case r.Method == http.MethodGet && path == "versions":
			_, _ = w.Write([]byte(`[{"head_commit_sha":"h2","base_commit_sha":"b2","start_commit_sha":"s2"},{"head_commit_sha":"h1","base_commit_sha":"b1","start_commit_sha":"s1"}]`))
		case r.Method == http.MethodPost && strings.Contains(string(body), "bad"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":{"line_code":["can't be blank"]}}`))
		case r.Method == http.MethodPost && strings.Contains(string(body), "secret"):
			w.WriteHeader(http.StatusForbidden)
		case r.Method == http.MethodPost:
			sent = append(sent, path+" "+string(body))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(map[bool]string{true: `{"id":9}`, false: `{"id":"d","notes":[{"id":9}]}`}[path == "notes"]))
		default:
			t.Errorf("%s %s", r.Method, r.URL)
		}
	}))
	defer s.Close()
	c := Client{Site: s.URL, Token: "tok", HTTP: s.Client()}
	send := func(m forge.Message) (string, error) { return c.Send(t.Context(), "team/shop", 7, m) }
	for _, m := range []forge.Message{
		{Body: "added", Line: &forge.Line{Head: "h1", OldPath: "a.go", NewPath: "b.go", NewNo: 5}},
		{Body: "deleted", Line: &forge.Line{Head: "h2", OldPath: "a.go", NewPath: "b.go", OldNo: 4}},
		{Body: "unchanged", Line: &forge.Line{Head: "h2", OldPath: "a.go", NewPath: "b.go", OldNo: 4, NewNo: 6}},
		{Body: "general", Thread: true},
		{Body: "general"},
	} {
		if link, err := send(m); err != nil || link != s.URL+"/team/shop/-/merge_requests/7#note_9" {
			t.Errorf("%s: %q, %v", m.Body, link, err)
		}
	}
	// GitLab compares with another commit than the review.
	other := &forge.Line{Head: "h2", Base: "b9", OldPath: "a.go", NewPath: "b.go", NewNo: 6, Against: func(_ context.Context, base string) (*forge.Line, error) {
		return &forge.Line{Head: "h2", Base: base, OldPath: "a.go", NewPath: "b.go", OldNo: 3, NewNo: 6}, nil
	}}
	if _, err := send(forge.Message{Body: "other base", Line: other}); err != nil {
		t.Error(err)
	}
	other.Against = func(context.Context, string) (*forge.Line, error) { return nil, errors.New("not in the diff") }
	if _, err := send(forge.Message{Body: "x", Line: other}); !errors.Is(err, forge.ErrRefused) || !strings.Contains(err.Error(), "not in the diff") {
		t.Errorf("a line GitLab does not show: %v", err)
	}
	want := []string{
		`discussions {"body":"added","position":{"base_sha":"b1","head_sha":"h1","new_line":5,"new_path":"b.go","old_path":"a.go","position_type":"text","start_sha":"s1"}}`,
		`discussions {"body":"deleted","position":{"base_sha":"b2","head_sha":"h2","new_path":"b.go","old_line":4,"old_path":"a.go","position_type":"text","start_sha":"s2"}}`,
		`discussions {"body":"unchanged","position":{"base_sha":"b2","head_sha":"h2","new_line":6,"new_path":"b.go","old_line":4,"old_path":"a.go","position_type":"text","start_sha":"s2"}}`,
		`discussions {"body":"general"}`,
		`notes {"body":"general"}`,
		`discussions {"body":"other base","position":{"base_sha":"b2","head_sha":"h2","new_line":6,"new_path":"b.go","old_line":3,"old_path":"a.go","position_type":"text","start_sha":"s2"}}`,
	}
	if !slices.Equal(sent, want) {
		t.Errorf("sent:\n%s", strings.Join(sent, "\n"))
	}
	if _, err := send(forge.Message{Body: "bad"}); !errors.Is(err, forge.ErrRefused) || !strings.Contains(err.Error(), "can't be blank") {
		t.Errorf("a refusal: %v", err)
	}
	if _, err := send(forge.Message{Body: "x", Line: &forge.Line{Head: "unknown"}}); !errors.Is(err, forge.ErrRefused) {
		t.Errorf("an unknown commit: %v", err)
	}
	if _, err := send(forge.Message{Body: "secret"}); !errors.Is(err, forge.ErrNoAccess) {
		t.Errorf("a token that only reads: %v", err)
	}
	if got := (MR{Site: "https://x", Project: "a/b"}).FileLink("c0", "dir/a (1).go", 3); got != "https://x/a/b/-/blob/c0/dir/a%20%281%29.go#L3" {
		t.Error(got)
	}
}

func TestResolveAndReply(t *testing.T) {
	var got []string
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4/projects/team%2Fshop/merge_requests/7/")+" "+string(body))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer s.Close()
	c := Client{Site: s.URL, Token: "tok", HTTP: s.Client()}
	d := forge.Discussion{ID: "d1", Thread: "d1", Notes: []forge.Note{{ID: "9"}, {ID: "10"}}}
	if err := errors.Join(c.Resolve(t.Context(), "team/shop", 7, d, true), c.Resolve(t.Context(), "team/shop", 7, d, false), c.Reply(t.Context(), "team/shop", 7, d, "Yes"), c.Edit(t.Context(), "team/shop", 7, d, "Better")); err != nil {
		t.Fatal(err)
	}
	if want := []string{`PUT discussions/d1 {"resolved":true}`, `PUT discussions/d1 {"resolved":false}`, `POST discussions/d1/notes {"body":"Yes"}`, `PUT notes/9 {"body":"Better"}`}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
