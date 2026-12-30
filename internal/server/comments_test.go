package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/analyzer/goanalyzer"
	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

func TestCommentsAfterNewCommits(t *testing.T) {
	a := answering{}
	f, _, _ := guideFixture(t, a, "opus")
	add := func(head, path string, line int, kind, body string) int64 {
		t.Helper()
		c, err := f.srv.d.Store.AddComment(t.Context(), store.Comment{Key: f.srv.key, HeadSHA: head, Path: path, Side: "new", Line: line, Kind: kind, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	// The merge base plays an earlier head: since then line 3 of a.go has changed and old.txt is gone.
	before, now := f.srv.d.Res.MergeBaseSHA, f.srv.d.Res.HeadSHA
	same, changed, gone := add(before, "a.go", 1, "question", "Why?"), add(before, "a.go", 3, "blocker", "Wrong."), add(before, "old.txt", 1, "remark", "Old.")
	add(before, "a.go", 1, "note", "For me.")
	add(now, "a.go", 3, "remark", "Fresh.")

	list := func() map[int64]store.Comment {
		out := map[int64]store.Comment{}
		for _, c := range decode[[]store.Comment](t, f.do(t, "GET", "/api/comments", nil)) {
			out[c.ID] = c
		}
		return out
	}
	l := list()
	if l[same].Outdated || !l[changed].Outdated || l[changed].Line != 3 || !l[gone].Outdated || l[gone].Path != "old.txt" {
		t.Errorf("places: %+v", l)
	}

	// Only comments for the earlier commit are asked about, and not the notes.
	a.answer = fmt.Sprintf(`[{"id":%d,"status":"open","reason":"no"},{"id":%d,"status":"fixed","reason":"a.go:3"},{"id":%d,"status":"gone","reason":"deleted"}]`, same, changed, gone)
	f.srv.d.Providers = providersOf(a)
	r := decode[checkResp](t, f.do(t, "POST", "/api/comments/check", nil))
	if r.Problem != "" || len(r.Comments) != 5 {
		t.Fatalf("%+v", r)
	}
	if l = list(); l[changed].Check == nil || l[changed].Check.Status != "fixed" || l[changed].Settled || l[same].Check.Status != "open" || l[gone].Check.Status != "gone" {
		t.Errorf("checks: %+v", l)
	}
	// Once more costs nothing: the provider would fail.
	a.answer = "no"
	f.srv.d.Providers = providersOf(a)
	if r := decode[checkResp](t, f.do(t, "POST", "/api/comments/check", nil)); r.Problem != "" {
		t.Errorf("asked again: %+v", r)
	}

	if rec := f.do(t, "PUT", fmt.Sprintf("/api/comments/%d/settled", changed), map[string]bool{"settled": true}); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if md := f.do(t, "GET", "/api/report.md", nil).Body.String(); contains(md, "Wrong.") || !contains(md, "Why?") {
		t.Errorf("a settled comment does not belong in the report:\n%s", md)
	}
	if rec := f.do(t, "PUT", "/api/comments/999/settled", map[string]bool{"settled": true}); rec.Code != 404 {
		t.Errorf("unknown comment: %d", rec.Code)
	}
}

func TestCheckProblem(t *testing.T) {
	a := answering{answer: "no"}
	f, _, _ := guideFixture(t, a, "opus")
	if _, err := f.srv.d.Store.AddComment(t.Context(), store.Comment{Key: f.srv.key, HeadSHA: f.srv.d.Res.MergeBaseSHA, Path: "a.go", Side: "new", Line: 1, Kind: "remark", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if r := decode[checkResp](t, f.do(t, "POST", "/api/comments/check", nil)); r.Problem != "failed" || len(r.Comments) != 1 || r.Comments[0].Check != nil {
		t.Errorf("%+v", r)
	}
}

func contains(s, part string) bool { return strings.Contains(s, part) }

// providersOf keeps what guideFixture would set up.
func providersOf(a answering) func(config.Config) []guide.Provider {
	a.stubProvider = stubProvider{new(guide.Access)}
	return func(config.Config) []guide.Provider { return []guide.Provider{a} }
}

func TestPlaceFollowsTheCode(t *testing.T) {
	d, err := diffparse.Parse([]byte("diff --git a/a.go b/b.go\nsimilarity index 90%\nrename from a.go\nrename to b.go\n--- a/a.go\n+++ b/b.go\n@@ -1,2 +1,4 @@\n+x\n+y\n a\n b\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(movePlace([]byte(`{"v":1,"head":"h","tabs":["a.go","z.go"],"stack":[{"path":"a.go","line":9,"home":2,"label":"f","range":{"from":8,"to":12}},{"path":"z.go","line":0}],"future":[]}`), d))
	for _, want := range []string{`"line":11`, `"home":4`, `"tabs":["b.go","z.go"]`, `"path":"b.go"`, `"from":10`, `"to":14`, `"label":"f"`, `"v":1`, `{"line":0,"path":"z.go"}`} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %s: %s", want, got)
		}
	}
	if got := string(movePlace([]byte(`null`), d)); got != "null" {
		t.Errorf("nothing saved: %s", got)
	}
	if got := string(movePlace([]byte(`{"stack":5}`), d)); got != `{"stack":5}` {
		t.Errorf("other data: %s", got)
	}
}

func TestOpenedFunctionsStayWhileTheyAreTheSame(t *testing.T) {
	// Of a.go line 5 is changed, one is put in after line 12, and two in front of everything.
	d, err := diffparse.Parse([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,3 @@\n+x\n+y\n a\n@@ -5,1 +7,1 @@\n-e\n+E\n@@ -12,1 +14,2 @@\n l\n+new\n"))
	if err != nil {
		t.Fatal(err)
	}
	place := `{"opened":["old",{"id":"same","path":"a.go","from":1,"to":4},{"id":"changed","path":"a.go","from":5,"to":8},{"id":"longer","path":"a.go","from":10,"to":14},{"id":"after","path":"a.go","from":13,"to":20},{"id":"other","path":"b.go","from":3,"to":4}],` +
		`"drafts":[{"key":"k","path":"a.go","line":13,"side":"new","body":"b"},{"key":"d","path":"a.go","line":13,"side":"old","body":"b"}]}`
	var got struct {
		Opened []struct {
			ID       string
			From, To int
		}
		Drafts []struct{ Line int }
	}
	if err := json.Unmarshal(movePlace([]byte(place), d), &got); err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprint(got); s != "{[{same 3 6} {after 16 23} {other 3 4}] [{16} {13}]}" {
		t.Error(s)
	}
}

// A comment and a discussion go along with a function that was moved to another file.
func TestCommentsFollowTheirFunction(t *testing.T) {
	f := newFixture(t, nil)
	f.srv.d.Analyzer = goanalyzer.New("")
	dir := strings.TrimSpace(string(must(f.srv.d.Git.Run(t.Context(), "rev-parse", "--show-toplevel"))))
	before := f.srv.d.Res.HeadSHA
	write(t, dir, map[string]string{"a.go": "package a\n\nvar B = 1\n", "moved.go": "package a\n\n// Two.\n\nfunc A() int { return 2 }\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "move A")
	add := func(line int, body string) {
		t.Helper()
		if _, err := f.srv.d.Store.AddComment(t.Context(), store.Comment{Key: f.srv.key, HeadSHA: before, Path: "a.go", Side: "new", Line: line, Kind: "remark", Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	add(1, "package")
	add(3, "function")
	f.srv.d.Res.HeadSHA = strings.TrimSpace(string(must(f.srv.d.Git.Run(t.Context(), "rev-parse", "HEAD"))))
	f.srv.d.Request = &fakeRequest{discussions: func() ([]forge.Discussion, error) {
		return []forge.Discussion{{ID: "d", Path: "a.go", Side: "new", Line: 3, Commit: before, Notes: []forge.Note{{Author: "ann", Body: "Why?"}}}}, nil
	}}

	list := decode[[]store.Comment](t, f.do(t, "GET", "/api/comments", nil))
	if len(list) != 2 || list[0].Path != "a.go" || list[0].Outdated || list[0].MovedFrom != "" {
		t.Fatalf("%+v", list)
	}
	if c := list[1]; c.Path != "moved.go" || c.Line != 5 || c.Outdated || c.MovedFrom != "a.go" {
		t.Errorf("%+v", c)
	}
	var got discussionsResp
	f.get(t, "/api/discussions", &got)
	if d := got.Discussions[0]; d.Path != "moved.go" || d.Line != 5 || d.Outdated || d.MovedFrom != "a.go" {
		t.Errorf("%+v", d)
	}
}

// They also stay with a function that has another name now, and say which one it had.
func TestCommentsFollowARenamedFunction(t *testing.T) {
	f := newFixture(t, nil)
	f.srv.d.Analyzer = goanalyzer.New("")
	dir := strings.TrimSpace(string(must(f.srv.d.Git.Run(t.Context(), "rev-parse", "--show-toplevel"))))
	head := func() string {
		return strings.TrimSpace(string(must(f.srv.d.Git.Run(t.Context(), "rev-parse", "HEAD"))))
	}
	code := func(name string) string {
		return "func " + name + "(list []int) int {\n\tsum := 0\n\tfor _, n := range list {\n\t\tsum += n\n\t}\n\treturn sum\n}\n"
	}
	write(t, dir, map[string]string{"cart.go": "package a\n\n" + code("Total")})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "add Total")
	before := head()
	write(t, dir, map[string]string{"cart.go": "package a\n", "sum.go": "package a\n\n// Sum adds.\n" + code("Sum")})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "rename Total")
	f.srv.d.Res.HeadSHA = head()
	if _, err := f.srv.d.Store.AddComment(t.Context(), store.Comment{Key: f.srv.key, HeadSHA: before, Path: "cart.go", Side: "new", Line: 6, Kind: "remark", Body: "Overflow?"}); err != nil {
		t.Fatal(err)
	}
	f.srv.d.Request = &fakeRequest{discussions: func() ([]forge.Discussion, error) {
		return []forge.Discussion{{ID: "d", Path: "cart.go", Side: "new", Line: 6, Commit: before, Notes: []forge.Note{{Author: "ann", Body: "Why?"}}}}, nil
	}}

	list := decode[[]store.Comment](t, f.do(t, "GET", "/api/comments", nil))
	if len(list) != 1 || list[0].Path != "sum.go" || list[0].Line != 7 || list[0].Outdated || list[0].MovedFrom != "cart.go" || list[0].RenamedFrom != "Total" {
		t.Errorf("%+v", list)
	}
	var got discussionsResp
	f.get(t, "/api/discussions", &got)
	if d := got.Discussions[0]; d.Path != "sum.go" || d.Line != 7 || d.Outdated || d.MovedFrom != "cart.go" || d.RenamedFrom != "Total" {
		t.Errorf("%+v", d)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
