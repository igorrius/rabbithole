package gitx

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (r *testRepo) write(name, content string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// listing is every file of a directory with its content.
func listing(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		all[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func worktree(t *testing.T) (*testRepo, *Runner, string) {
	t.Helper()
	tr := newTestRepo(t)
	head := tr.commit(map[string]string{"staged.txt": "a\n", "changed.txt": "a\n", "deleted.txt": "a\n", "same.txt": "a\n", ".gitignore": "*.log\n"}, "A")
	r := &Runner{Root: tr.dir}
	if err := r.KeepObjects(filepath.Join(t.TempDir(), "own:objects")); err != nil {
		t.Fatal(err)
	}
	return tr, r, head
}

func TestSnapshotHasAllThatIsNotCommitted(t *testing.T) {
	tr, r, head := worktree(t)
	if s, err := r.Snapshot(t.Context(), head); err != nil || s.SHA != head {
		t.Fatalf("nothing differs: got %+v, %v", s, err)
	}
	tr.write("staged.txt", "b\n")
	tr.git("add", "staged.txt")
	tr.write("changed.txt", "b\n")
	tr.write("dir/new file.txt", "new\n")
	tr.write("debug.log", "ignored\n")
	tr.write("huge.bin", strings.Repeat("x", maxNewFile+1))
	if err := os.Remove(filepath.Join(tr.dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	tr.git("init", "-q", "inner") // another repository
	tr.git("-C", "inner", "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "--allow-empty", "-m", "x")
	hook := filepath.Join(tr.dir, ".git", "hooks", "post-index-change")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch hook-was-here\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	before := listing(t, tr.dir)
	s, err := r.Snapshot(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.WorktreeState(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := listing(t, tr.dir)
	if len(before) != len(after) {
		t.Errorf("%d files before, %d after", len(before), len(after))
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s has changed", p)
		}
	}

	out, err := r.Run(t.Context(), "diff", "--name-status", "--no-renames", head, s.SHA)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), "M\tchanged.txt\nD\tdeleted.txt\nA\tdir/new file.txt\nM\tstaged.txt\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "huge.bin") {
		t.Errorf("warnings: %q", s.Warnings)
	}
	if again, err := r.Snapshot(t.Context(), head); err != nil || again.SHA != s.SHA {
		t.Errorf("the same files, but %+v, %v", again, err)
	}
	if err := r.Export(t.Context(), s.SHA, t.TempDir()); err != nil {
		t.Error(err)
	}
}

// git looks into a file that is not older than the index, because its time and size may
// be those from before an edit. A copy of the index must not look newer than it is.
func TestSnapshotSeesAnEditInTheSecondOfTheIndex(t *testing.T) {
	tr, r, _ := worktree(t)
	tr.git("config", "core.trustctime", "false") // the test cannot set that time
	file, index := filepath.Join(tr.dir, "changed.txt"), filepath.Join(tr.dir, ".git", "index")
	then := time.Now().Add(-time.Hour).Truncate(time.Second)
	at := func(path string) {
		t.Helper()
		if err := os.Chtimes(path, then, then); err != nil {
			t.Fatal(err)
		}
	}
	tr.write("changed.txt", "b\n")
	at(file)
	head := tr.commit(nil, "B")
	at(index)
	tr.write("changed.txt", "c\n")
	at(file)

	s, err := r.Snapshot(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := r.Show(t.Context(), s.SHA, "changed.txt"); err != nil || string(b) != "c\n" {
		t.Errorf("got %q, %v", b, err)
	}
}

func TestSnapshotInALinkedWorktree(t *testing.T) {
	tr, r, head := worktree(t)
	dir := filepath.Join(t.TempDir(), "linked")
	tr.git("worktree", "add", "-q", dir, "-b", "other")
	r.Root = dir
	if err := os.WriteFile(filepath.Join(dir, "same.txt"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := r.Snapshot(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := r.Show(t.Context(), s.SHA, "same.txt"); err != nil || string(b) != "b\n" {
		t.Errorf("got %q, %v", b, err)
	}
}

func TestSnapshotDuringAMerge(t *testing.T) {
	tr, r, _ := worktree(t)
	tr.git("checkout", "-q", "-b", "feat")
	tr.commit(map[string]string{"same.txt": "feat\n"}, "B")
	tr.checkout("main")
	head := tr.commit(map[string]string{"same.txt": "main\n"}, "C")
	if _, err := r.Run(t.Context(), "merge", "feat"); err == nil {
		t.Fatal("want a conflict")
	}
	s, err := r.Snapshot(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := r.Show(t.Context(), s.SHA, "same.txt"); err != nil || !strings.Contains(string(b), "<<<<<<<") {
		t.Errorf("got %q, %v", b, err)
	}
}

func TestSnapshotLeavesOutAForgottenFolder(t *testing.T) {
	tr, r, head := worktree(t)
	for i := range maxNewFiles + 1 {
		tr.write(filepath.Join("node_modules", strings.Repeat("a", i%50+1), string(rune('a'+i%26))+strings.Repeat("b", i/50)), "")
	}
	tr.write("same.txt", "b\n")
	s, err := r.Snapshot(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := r.AllFiles(t.Context(), s.SHA); err != nil || len(files) != 5 {
		t.Errorf("%d files, %v", len(files), err)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], ".gitignore") {
		t.Errorf("warnings: %q", s.Warnings)
	}
}

func TestWorktreeState(t *testing.T) {
	tr, r, _ := worktree(t)
	seen := map[string]string{}
	look := func(what string) string {
		t.Helper()
		s, err := r.WorktreeState(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if was, ok := seen[s]; ok {
			t.Errorf("%s looks like %s", what, was)
		}
		seen[s] = what
		return s
	}
	look("clean")
	tr.write("new.txt", "a\n")
	look("a new file")
	tr.write("new.txt", "ab\n")
	s := look("the new file changed")
	tr.write("debug.log", "ignored\n")
	if again, err := r.WorktreeState(t.Context()); err != nil || again != s {
		t.Errorf("an ignored file changes it: %v", err)
	}
}

func TestKeepObjectsDeletesOldOnes(t *testing.T) {
	tr, r, head := worktree(t)
	tr.write("same.txt", "b\n")
	s, err := r.Snapshot(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.KeepObjects(r.objects); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RevParse(t.Context(), s.SHA); err != nil {
		t.Fatalf("a fresh one is gone: %v", err)
	}
	then := time.Now().Add(-keepObjects - time.Hour)
	for p := range listing(t, r.objects) {
		if err := os.Chtimes(p, then, then); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.KeepObjects(r.objects); err != nil {
		t.Fatal(err)
	}
	if left := listing(t, r.objects); len(left) != 0 {
		t.Errorf("%d objects left", len(left))
	}
}

func TestResolveWithUncommittedChanges(t *testing.T) {
	tr, r, base := worktree(t)
	res, err := Resolve(t.Context(), r, Range{Uncommitted: true}, false, nil)
	if err != nil || res.HeadSHA != base || res.HasUncommitted() || !res.Uncommitted {
		t.Fatalf("clean: %+v, %v", res, err)
	}
	tr.git("checkout", "-q", "-b", "feat")
	head := tr.commit(map[string]string{"b.txt": "b\n"}, "B")
	tr.write("same.txt", "b\n")
	res, err = Resolve(t.Context(), r, Range{Uncommitted: true}, false, nil)
	if err != nil || res.MergeBaseSHA != base || res.Commit != head || !res.HasUncommitted() || res.BaseRef != "main" || res.HeadRef != "HEAD" {
		t.Fatalf("the branch with changes: %+v, %v", res, err)
	}
	diff, err := r.Diff(t.Context(), res.MergeBaseSHA, res.HeadSHA)
	if err != nil || !strings.Contains(string(diff), "b.txt") || !strings.Contains(string(diff), "same.txt") {
		t.Errorf("%v\n%s", err, diff)
	}
	res, err = Resolve(t.Context(), r, Range{BaseRef: "HEAD", HeadRef: "HEAD", Uncommitted: true}, false, nil)
	if err != nil || res.MergeBaseSHA != head || !res.HasUncommitted() {
		t.Errorf("only the changes: %+v, %v", res, err)
	}
	// Commits are shown also when the working copy cannot be read.
	res, err = Resolve(t.Context(), &Runner{Root: tr.dir}, Range{Uncommitted: true}, false, nil)
	if err != nil || res.HeadSHA != head || !res.Unread || len(res.Warnings) != 1 {
		t.Errorf("without a place for it: %+v, %v", res, err)
	}
}

// Were our objects known to a fetch, it would not write those it finds there, and the
// repository would miss them once ours are deleted.
func TestFetchKnowsNothingOfOurObjects(t *testing.T) {
	origin, _, head := worktree(t)
	dir := t.TempDir()
	origin.git("clone", "-q", origin.dir, dir)
	r := &Runner{Root: dir}
	if err := r.KeepObjects(filepath.Join(t.TempDir(), "objects")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "same.txt"), []byte("the same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Snapshot(t.Context(), head); err != nil {
		t.Fatal(err)
	}
	origin.commit(map[string]string{"same.txt": "the same\n"}, "B")
	if err := r.Fetch(t.Context(), "origin"); err != nil {
		t.Fatal(err)
	}
	if err := r.FetchRef(t.Context(), "origin", "refs/heads/main", OwnRefs+"x"); err != nil {
		t.Fatal(err)
	}
	if out, err := (&Runner{Root: dir}).Run(t.Context(), "fsck", "--connectivity-only"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
