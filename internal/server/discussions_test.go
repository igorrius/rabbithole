package server

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/forge"
	"github.com/igorrius/rabbithole/internal/store"
)

func TestDiscussions(t *testing.T) {
	f := newFixture(t, nil)
	var got discussionsResp
	if code := f.get(t, "/api/discussions", &got); code != 200 || !got.Off || got.Discussions == nil || len(got.Discussions) != 0 || got.Problem != "" {
		t.Fatalf("without a merge request: %d, %+v", code, got)
	}

	got = discussionsResp{}
	head, base := f.srv.d.Res.HeadSHA, f.srv.d.Res.MergeBaseSHA
	out := filepath.Join(t.TempDir(), "written")
	on := func(id, path, side string, line int, commit string) forge.Discussion {
		return forge.Discussion{ID: id, Path: path, Side: side, Line: line, Commit: commit, Notes: []forge.Note{{Author: "ann", Body: id}}}
	}
	f.srv.d.Request = &fakeRequest{discussions: func() ([]forge.Discussion, error) {
		return []forge.Discussion{
			on("now", "a.go", "new", 3, head),
			on("followed", "a.go", "new", 1, base),
			on("changed", "a.go", "new", 3, base),
			on("file is gone", "old.txt", "new", 1, base),
			on("commit is gone", "a.go", "new", 2, strings.Repeat("0", 40)),
			on("not a commit", "a.go", "new", 2, "--output="+out),
			on("deleted line", "a.go", "old", 3, base),
			{ID: "general", Notes: []forge.Note{{Author: "bob", Body: "Nice"}}},
		}, nil
	}}
	if code := f.get(t, "/api/discussions", &got); code != 200 || got.Off || got.Problem != "" || got.Discussions[0].ID != "general" {
		t.Fatalf("%d, %+v", code, got)
	}
	type place struct {
		line     int
		outdated bool
	}
	want := map[string]place{"now": {3, false}, "followed": {1, false}, "changed": {3, true}, "file is gone": {0, true}, "commit is gone": {0, true}, "not a commit": {0, true}, "deleted line": {3, false}, "general": {0, false}}
	for _, d := range got.Discussions {
		if p := (place{d.Line, d.Outdated}); p != want[d.ID] {
			t.Errorf("%s: %+v, want %+v", d.ID, p, want[d.ID])
		}
	}
	if len(got.Discussions) != len(want) {
		t.Errorf("%d discussions", len(got.Discussions))
	}
	if m, _ := filepath.Glob(out + "*"); len(m) > 0 {
		t.Error("the answer of the server became an option of git")
	}

	f.srv.d.Request = &fakeRequest{discussions: func() ([]forge.Discussion, error) { return nil, errors.New("no token") }}
	if code := f.get(t, "/api/discussions", &got); code != 200 || got.Problem != "no token" {
		t.Errorf("a failure: %d, %+v", code, got)
	}
}

func TestResolveReplyAndCheck(t *testing.T) {
	a := answering{}
	f, _, _ := guideFixture(t, a, "opus")
	if f.do(t, "PUT", "/api/discussions/d/resolved", map[string]bool{"resolved": true}).Code != 404 || f.do(t, "POST", "/api/discussions/check", nil).Code != 404 {
		t.Error("without a merge request")
	}
	c := decode[store.Comment](t, f.do(t, "POST", "/api/comments", commentReq{Path: "a.go", Side: "new", Line: 3, Kind: "blocker", Body: "Wrong"}))
	if err := f.srv.d.Store.MarkSent(t.Context(), c.ID, "https://x/7#note_1", c.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	there := []forge.Discussion{
		{ID: "mine", Thread: "t1", Path: "a.go", Side: "new", Line: 3, Commit: f.srv.d.Res.HeadSHA, Notes: []forge.Note{{Author: "me", Body: "Wrong", Link: "https://x/7#note_1"}}},
		{ID: "general", Notes: []forge.Note{{Author: "bob", Body: "Nice"}}},
		{ID: "other", Thread: "t2", Path: "a.go", Side: "new", Line: 3, Commit: f.srv.d.Res.HeadSHA, Notes: []forge.Note{{Author: "ann", Body: "Why two?"}, {Author: "bob", Body: "No idea"}}},
	}
	mr := &fakeRequest{discussions: func() ([]forge.Discussion, error) { return slices.Clone(there), nil }}
	f.srv.d.Request = mr
	settled := func() bool {
		return decode[[]store.Comment](t, f.do(t, "GET", "/api/comments", nil))[0].Settled
	}
	list := func() discussionsResp {
		return decode[discussionsResp](t, f.do(t, "GET", "/api/discussions", nil))
	}
	if got := list(); got.Settled || got.Discussions[0].Resolvable || !got.Discussions[1].Resolvable || got.Discussions[1].Comment != c.ID {
		t.Errorf("%+v", got)
	}

	put := func(id string, resolved bool) int {
		return f.do(t, "PUT", "/api/discussions/"+id+"/resolved", map[string]bool{"resolved": resolved}).Code
	}
	if put("mine", true) != 204 || put("mine", false) != 204 || put("general", true) != 409 || put("gone", true) != 404 || !slices.Equal(mr.done, []string{"t1 true"}) {
		t.Errorf("resolving: %q", mr.done) // the second one is open already
	}
	if f.do(t, "POST", "/api/discussions/other/replies", map[string]string{"body": " \n"}).Code != 400 || f.do(t, "POST", "/api/discussions/other/replies", map[string]string{"body": " Ask Ann \n"}).Code != 204 || mr.done[1] != "other Ask Ann" {
		t.Errorf("replying: %q", mr.done)
	}
	mr.refuse = errors.New("no access")
	if rec := f.do(t, "PUT", "/api/discussions/other/resolved", map[string]bool{"resolved": true}); rec.Code != 502 || !strings.Contains(rec.Body.String(), "no access") {
		t.Errorf("a refusal: %d %s", rec.Code, rec.Body)
	}

	// The comment follows its discussion, but the reviewer may decide otherwise.
	there[0].Resolved = true
	if !list().Settled || !settled() || list().Settled {
		t.Error("resolved there, not settled here")
	}
	f.do(t, "PUT", fmt.Sprintf("/api/comments/%d/settled", c.ID), map[string]bool{"settled": false})
	if list().Settled || settled() {
		t.Error("the decision of the reviewer is overruled")
	}
	there[0].Resolved = false
	list()

	// Only those that can be resolved are asked about, once, and nothing is resolved.
	done := len(mr.done)
	a.answer = `[{"id":0,"status":"fixed","reason":"a.go:3"},{"id":1,"status":"open","reason":""}]`
	f.srv.d.Providers = providersOf(a)
	if r := decode[checkDiscussionsResp](t, f.do(t, "POST", "/api/discussions/check", nil)); r.Problem != "" {
		t.Fatalf("%+v", r)
	}
	got := list().Discussions
	if got[0].Check != nil || got[1].Check == nil || got[1].Check.Status != "fixed" || got[2].Check.Status != "open" || len(mr.done) != done {
		t.Errorf("%+v, done %q", got, mr.done)
	}
	a.answer = "broken"
	f.srv.d.Providers = providersOf(a)
	if r := decode[checkDiscussionsResp](t, f.do(t, "POST", "/api/discussions/check", nil)); r.Problem != "" {
		t.Errorf("asked again: %+v", r)
	}
	there[2].Notes = append(there[2].Notes, forge.Note{Author: "ann", Body: "Done"})
	if list().Discussions[2].Check != nil {
		t.Error("a new message must be read again")
	}
	if r := decode[checkDiscussionsResp](t, f.do(t, "POST", "/api/discussions/check", nil)); r.Problem == "" {
		t.Error("a bad answer is taken")
	}
}
