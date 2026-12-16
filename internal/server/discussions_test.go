package server

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/forge"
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
