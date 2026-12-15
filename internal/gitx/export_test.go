package gitx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestExportMatchesCommit(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	a := repo.commit(map[string]string{"x.go": "one", "a/b/c.go": "deep one"}, "A")
	repo.commit(map[string]string{"x.go": "two", "a/b/c.go": "deep two"}, "B")

	r := &Runner{Root: repo.dir}
	dir := filepath.Join(t.TempDir(), "out")
	if err := r.Export(ctx, a, dir); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "x.go")); got != "one" {
		t.Errorf("x.go = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "a/b/c.go")); got != "deep one" {
		t.Errorf("a/b/c.go = %q", got)
	}
}

func TestExportLeavesRepoUntouched(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	sha := repo.commit(map[string]string{"x.go": "one", "y.go": "one"}, "A")
	marker := filepath.Join(t.TempDir(), "hook-ran")
	hook := filepath.Join(repo.dir, ".git/hooks/post-checkout")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// read-tree fires this one even with a private index.
	if err := os.WriteFile(filepath.Join(repo.dir, ".git/hooks/post-index-change"), []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, stage := range map[string]bool{"x.go": true, "y.go": false} {
		if err := os.WriteFile(filepath.Join(repo.dir, name), []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
		if stage {
			repo.git("add", name)
		}
	}
	status := repo.git("status", "--porcelain")
	os.Remove(marker) // the setup above may have fired the hooks
	index, err := os.ReadFile(filepath.Join(repo.dir, ".git/index"))
	if err != nil {
		t.Fatal(err)
	}

	r := &Runner{Root: repo.dir}
	if err := r.Export(ctx, sha, filepath.Join(t.TempDir(), "out")); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook ran")
	}
	after, err := os.ReadFile(filepath.Join(repo.dir, ".git/index"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(index, after) {
		t.Error(".git/index changed")
	}
	if got := repo.git("status", "--porcelain"); got != status {
		t.Errorf("status changed:\n%s\n→\n%s", status, got)
	}
	if n := len(strings.Split(repo.git("worktree", "list"), "\n")); n != 1 {
		t.Errorf("worktrees = %d, want 1", n)
	}
}

func TestListFiles(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	sha := repo.commit(map[string]string{"r.go": "", "a/x.go": "", "a/з пробілом.go": "", "a/b/deep.go": ""}, "A")
	r := &Runner{Root: repo.dir}
	if all, err := r.AllFiles(ctx, sha); err != nil || !reflect.DeepEqual(all, []string{"a/b/deep.go", "a/x.go", "a/з пробілом.go", "r.go"}) {
		t.Errorf("AllFiles = %q, %v", all, err)
	}
	for dir, want := range map[string][]string{
		"a":       {"a/x.go", "a/з пробілом.go"},
		".":       {"r.go"},
		"missing": nil,
	} {
		got, err := r.ListFiles(ctx, sha, dir)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ListFiles(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestShowAll(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	files := map[string]string{"a.go": "one\ntwo", "empty.go": "", "d/з пробілом.go": "\n\nx\n", "new\nline.go": "n", "bin": "\x00\n\xff"}
	sha := repo.commit(files, "A")
	r := &Runner{Root: repo.dir}
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	got, err := r.ShowAll(ctx, sha, paths)
	if err != nil || len(got) != len(files) {
		t.Fatalf("%q, %v", got, err)
	}
	for p, want := range files {
		if string(got[p]) != want {
			t.Errorf("%q = %q, want %q", p, got[p], want)
		}
	}
	if got, err := r.ShowAll(ctx, sha, nil); err != nil || len(got) != 0 {
		t.Errorf("no paths: %q, %v", got, err)
	}
	for _, p := range []string{"missing file.go", "d"} {
		if _, err := r.ShowAll(ctx, sha, []string{"a.go", p}); err == nil {
			t.Errorf("%s: no error", p)
		}
	}
}
