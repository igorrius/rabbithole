package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/config"
	"github.com/igorrius/rabbithole/internal/diffparse"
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
	got := string(movePlace([]byte(`{"v":1,"head":"h","tabs":["a.go"],"stack":[{"path":"a.go","line":9,"label":"f","range":{"from":8,"to":12}},{"path":"z.go","line":0}],"future":[]}`), d))
	for _, want := range []string{`"line":11`, `"path":"b.go"`, `"from":10`, `"to":14`, `"label":"f"`, `"v":1`, `{"line":0,"path":"z.go"}`} {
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
