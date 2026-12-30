package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/store"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, c := range files {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type fixture struct {
	srv   *Server
	h     http.Handler
	token string
}

// newFixture builds a repo: main has a.go + old.txt; feat modifies a.go, adds a/b/c.go,
// deletes old.txt and adds big.txt (6000 lines).
func newFixture(t *testing.T, assets fstest.MapFS) *fixture {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.email", "t@e")
	git(t, dir, "config", "user.name", "t")
	write(t, dir, map[string]string{"a.go": "package a\n\nfunc A() int { return 1 }\n", "old.txt": "bye\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "checkout", "-q", "-b", "feat")
	var big strings.Builder
	for i := 0; i < 6000; i++ {
		fmt.Fprintf(&big, "line %d\n", i)
	}
	write(t, dir, map[string]string{"a.go": "package a\n\nfunc A() int { return 2 }\n", "a/b/c.go": "package b\n", "big.txt": big.String()})
	git(t, dir, "rm", "-q", "old.txt")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "feat")

	ctx := context.Background()
	r, err := gitx.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := gitx.Resolve(ctx, r, gitx.Range{BaseRef: "main", HeadRef: "feat"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, _, err := store.Open(filepath.Join(t.TempDir(), "review.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	if assets == nil {
		assets = fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "assets/app.js": {Data: []byte("js")}}
	}
	s, err := New(Deps{Git: r, Res: res, Store: st, Assets: assets})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{srv: s, h: s.Handler(), token: s.Token()}
}

func (f *fixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("X-Rabbithole-Token", f.token)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestTokenRequired(t *testing.T) {
	f := newFixture(t, nil)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/review", nil))
	if rec.Code != 401 {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec := f.do(t, "GET", "/api/review", nil); rec.Code != 200 {
		t.Fatalf("with token: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("static: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.token) != 32 {
		t.Fatalf("token len %d", len(f.token))
	}
}

func TestFallbackPageWithoutUI(t *testing.T) {
	f := newFixture(t, fstest.MapFS{})
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "make build") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestSPAFallbackToIndex(t *testing.T) {
	f := newFixture(t, nil)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest("GET", "/some/client/route", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestReviewEndpoint(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(t, "GET", "/api/review", nil)
	if strings.Contains(rec.Body.String(), `"lines"`) {
		t.Fatal("review must not include lines")
	}
	v := decode[reviewResp](t, rec)
	if v.BaseRef != "main" || v.HeadRef != "feat" || len(v.Head) != 40 {
		t.Fatalf("%+v", v)
	}
	var got []string
	for _, f := range v.Files {
		got = append(got, f.Path+":"+string(f.Status))
	}
	want := "a.go:modified,a/b/c.go:added,big.txt:added,old.txt:deleted"
	if strings.Join(got, ",") != want {
		t.Fatalf("files %v", got)
	}
	if len(v.Files[0].Hunks) != 1 {
		t.Fatalf("hunks %v", v.Files[0].Hunks)
	}
}

func TestDiffEndpoint(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(t, "GET", "/api/diff/a.go", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "return 2") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, "GET", "/api/diff/nope.go", nil); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestDiffPathWithSlashes(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(t, "GET", "/api/diff/a/b/c.go", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "package b") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestLargeFileDiffCollapsed(t *testing.T) {
	f := newFixture(t, nil)
	v := decode[diffResp](t, f.do(t, "GET", "/api/diff/big.txt", nil))
	if !v.Large || len(v.Hunks) != 0 {
		t.Fatalf("large=%v hunks=%d", v.Large, len(v.Hunks))
	}
	v = decode[diffResp](t, f.do(t, "GET", "/api/diff/big.txt?full=1", nil))
	if v.Large || len(v.Hunks) == 0 {
		t.Fatalf("full: large=%v hunks=%d", v.Large, len(v.Hunks))
	}
}

func TestContentOldNew(t *testing.T) {
	f := newFixture(t, nil)
	if rec := f.do(t, "GET", "/api/content/a/b/c.go?side=old", nil); rec.Code != 404 {
		t.Fatalf("old side: %d", rec.Code)
	}
	rec := f.do(t, "GET", "/api/content/a/b/c.go?side=new", nil)
	if rec.Code != 200 || decode[contentResp](t, rec).Text != "package b\n" {
		t.Fatalf("new side: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.do(t, "GET", "/api/content/old.txt?side=old", nil)
	if rec.Code != 200 || decode[contentResp](t, rec).Text != "bye\n" {
		t.Fatalf("deleted old side: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, "GET", "/api/content/a.go?side=both", nil); rec.Code != 400 {
		t.Fatalf("bad side: %d", rec.Code)
	}
}

func TestCommentsFlow(t *testing.T) {
	f := newFixture(t, nil)
	in := map[string]any{"path": "a.go", "side": "new", "line": 3, "hunkId": "h", "kind": "question", "body": "why 2?"}
	rec := f.do(t, "POST", "/api/comments", in)
	if rec.Code != 201 {
		t.Fatalf("post %d %s", rec.Code, rec.Body.String())
	}
	c := decode[store.Comment](t, rec)
	list := decode[[]store.Comment](t, f.do(t, "GET", "/api/comments", nil))
	if len(list) != 1 || list[0].Body != "why 2?" || list[0].Outdated {
		t.Fatalf("list %+v", list)
	}
	rec = f.do(t, "PATCH", fmt.Sprintf("/api/comments/%d", c.ID), map[string]any{"kind": "blocker", "body": "must be 1"})
	if rec.Code != 200 || decode[store.Comment](t, rec).Kind != "blocker" {
		t.Fatalf("patch %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, "DELETE", fmt.Sprintf("/api/comments/%d", c.ID), nil); rec.Code != 204 {
		t.Fatalf("delete %d", rec.Code)
	}
	if rec := f.do(t, "DELETE", fmt.Sprintf("/api/comments/%d", c.ID), nil); rec.Code != 404 {
		t.Fatalf("delete again %d", rec.Code)
	}
	in["kind"] = "nit"
	if rec := f.do(t, "POST", "/api/comments", in); rec.Code != 400 {
		t.Fatalf("invalid kind %d", rec.Code)
	}
}

func TestReviewedFlow(t *testing.T) {
	f := newFixture(t, nil)
	if rec := f.do(t, "PUT", "/api/reviewed/h1", nil); rec.Code != 204 {
		t.Fatalf("put %d", rec.Code)
	}
	m := decode[map[string]bool](t, f.do(t, "GET", "/api/reviewed", nil))
	if !m["h1"] {
		t.Fatalf("%v", m)
	}
	f.do(t, "DELETE", "/api/reviewed/h1", nil)
	if m := decode[map[string]bool](t, f.do(t, "GET", "/api/reviewed", nil)); len(m) != 0 {
		t.Fatalf("%v", m)
	}
}

// A mark of an earlier rabbithole, whose ID had the line numbers in it, stays.
func TestReviewedMarksOfEarlierVersions(t *testing.T) {
	f := newFixture(t, nil)
	h := f.srv.files[f.srv.byPath["a.go"]].Hunks[0]
	if h.OldID == h.ID {
		t.Fatal("the fixture needs a change whose ID differs")
	}
	f.do(t, "PUT", "/api/reviewed/"+h.OldID, nil)
	for range 2 {
		if m := decode[map[string]bool](t, f.do(t, "GET", "/api/reviewed", nil)); len(m) != 1 || !m[h.ID] {
			t.Fatalf("%v, want only %s", m, h.ID)
		}
	}
	f.do(t, "DELETE", "/api/reviewed/"+h.ID, nil)
	if m := decode[map[string]bool](t, f.do(t, "GET", "/api/reviewed", nil)); len(m) != 0 {
		t.Fatalf("the mark came back: %v", m)
	}
}

// Another window has switched to a newer version, and this page still shows the old one.
func TestPageOfAnEarlierVersion(t *testing.T) {
	f := newFixture(t, nil)
	dir := strings.TrimSpace(string(must(f.srv.d.Git.Run(t.Context(), "rev-parse", "--show-toplevel"))))
	before := f.srv.d.Res.HeadSHA
	write(t, dir, map[string]string{"a.go": "// New.\n// Lines.\n" + string(must(f.srv.d.Git.Show(t.Context(), before, "a.go")))})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "lines above")
	f.srv.d.Res.HeadSHA = strings.TrimSpace(string(must(f.srv.d.Git.Run(t.Context(), "rev-parse", "HEAD"))))

	in := map[string]any{"path": "a.go", "side": "new", "line": 3, "kind": "remark", "body": "here", "head": before}
	if c := decode[store.Comment](t, f.do(t, "POST", "/api/comments", in)); c.Line != 5 || c.Outdated {
		t.Errorf("the comment is at line %d, want 5: %+v", c.Line, c)
	}
	in["head"] = "--output=x"
	if rec := f.do(t, "POST", "/api/comments", in); rec.Code != 400 {
		t.Errorf("not a commit: %d", rec.Code)
	}
	for head, want := range map[string]int{before: 409, f.srv.d.Res.HeadSHA: 200, "": 200} {
		req := httptest.NewRequest("GET", "/api/content/a.go?side=new", nil)
		req.Header.Set("X-Rabbithole-Token", f.token)
		req.Header.Set("X-Rabbithole-Head", head)
		rec := httptest.NewRecorder()
		if f.h.ServeHTTP(rec, req); rec.Code != want {
			t.Errorf("code for a page of %q: %d, want %d", head, rec.Code, want)
		}
	}
}

func TestReportEndpoint(t *testing.T) {
	f := newFixture(t, nil)
	f.do(t, "POST", "/api/comments", map[string]any{"path": "a.go", "side": "new", "line": 3, "hunkId": "h", "kind": "note", "body": "looks fine"})
	rec := f.do(t, "GET", "/api/report.md", nil)
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/markdown") || !strings.Contains(rec.Body.String(), "looks fine") {
		t.Fatalf("%s %s", rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestPlaceFlow(t *testing.T) {
	f := newFixture(t, nil)
	put := func(body string) int {
		req := httptest.NewRequest("PUT", "/api/place", strings.NewReader(body))
		req.Header.Set("X-Rabbithole-Token", f.token)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		return w.Code
	}
	var got map[string]any
	if code := f.get(t, "/api/place", &got); code != 200 || got != nil {
		t.Errorf("nothing saved yet: %d %v", code, got)
	}
	if code := put(`{"head":"x"}`); code != 204 {
		t.Errorf("put = %d", code)
	}
	if f.get(t, "/api/place", &got); got["head"] != "x" {
		t.Errorf("got %v", got)
	}
	if code := put(`{`); code != 400 {
		t.Errorf("bad json = %d", code)
	}
	if code := put(`"` + strings.Repeat("x", maxPlace) + `"`); code != 413 {
		t.Errorf("too large = %d", code)
	}
}

func TestAllFiles(t *testing.T) {
	f := newFixture(t, nil)
	rec := f.do(t, "GET", "/api/files", nil)
	files := decode[[]string](t, rec)
	if rec.Code != 200 || !slices.Contains(files, "a.go") || !slices.Contains(files, "a/b/c.go") || slices.Contains(files, "old.txt") {
		t.Errorf("files of the head commit: %d %v", rec.Code, files)
	}
}

func TestContentThatIsNotText(t *testing.T) {
	if got := contentOf([]byte("GIF89a\x00\x01")); got.Skipped != "binary" || got.Text != "" {
		t.Errorf("binary: %+v", got)
	}
	if got := contentOf(bytes.Repeat([]byte("x"), maxContent+1)); got.Skipped != "large" || got.Text != "" {
		t.Errorf("large: %q, %d bytes", got.Skipped, len(got.Text))
	}
	if got := contentOf([]byte("привіт\n")); got.Skipped != "" || got.Text != "привіт\n" {
		t.Errorf("text: %+v", got)
	}
}
