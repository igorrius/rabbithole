package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRange(t *testing.T) {
	cases := []struct {
		in      string
		want    Range
		wantErr bool
	}{
		{"", Range{}, false},
		{"main..feat", Range{BaseRef: "main", HeadRef: "feat"}, false},
		{"main...feat", Range{BaseRef: "main", HeadRef: "feat"}, false},
		{"abc123", Range{HeadRef: "abc123", Single: true}, false},
		{"..feat", Range{}, true},
		{"main..", Range{}, true},
	}
	for _, c := range cases {
		got, err := ParseRange(c.in)
		if (err != nil) != c.wantErr {
			t.Fatalf("ParseRange(%q) err=%v wantErr=%v", c.in, err, c.wantErr)
		}
		if err == nil && got != c.want {
			t.Errorf("ParseRange(%q)=%+v want %+v", c.in, got, c.want)
		}
	}
}

func TestOpenOutsideRepo(t *testing.T) {
	_, err := Open(context.Background(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("want not a git repository error, got %v", err)
	}
	if strings.Contains(err.Error(), "rev-parse") || !strings.Contains(err.Error(), "--repo") {
		t.Errorf("the error should say what to do, not which git command failed: %v", err)
	}
	_, err = Open(context.Background(), filepath.Join(t.TempDir(), "typo"))
	if err == nil || !strings.Contains(err.Error(), "no such folder") {
		t.Errorf("want no such folder, got %v", err)
	}
}

func TestOpenWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Open(context.Background(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "git is not installed") {
		t.Fatalf("want git is not installed, got %v", err)
	}
}

func TestDefaultBaseIsMasterInOlderRepositories(t *testing.T) {
	tr := newTestRepo(t)
	sha := tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	tr.git("branch", "-m", "main", "master")
	r := &Runner{Root: tr.dir}
	if b, err := r.DefaultBase(t.Context()); err != nil || b != "master" {
		t.Fatalf("got %q, %v; want master", b, err)
	}
	tr.git("update-ref", "refs/remotes/origin/master", sha)
	if b, err := r.DefaultBase(t.Context()); err != nil || b != "origin/master" {
		t.Fatalf("got %q, %v; want origin/master", b, err)
	}
}

func TestResolveExplainsWhatIsMissing(t *testing.T) {
	empty := t.TempDir()
	r := &Runner{Root: empty}
	if _, err := r.Run(t.Context(), "init", "-q"); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(t.Context(), r, Range{}, false, nil); err == nil || !strings.Contains(err.Error(), "no commits yet") {
		t.Errorf("want no commits yet, got %v", err)
	}

	tr := newTestRepo(t)
	root := tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	r = &Runner{Root: tr.dir}
	for arg, want := range map[string]string{
		"typo":       `"typo"`,
		root:         "first commit",
		"typo..main": `"typo"`,
	} {
		rg, err := ParseRange(arg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Resolve(t.Context(), r, rg, false, nil); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "^") {
			t.Errorf("%s: want %s without ^, got %v", arg, want, err)
		}
	}
}

func TestUncommitted(t *testing.T) {
	tr := newTestRepo(t)
	tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	r := &Runner{Root: tr.dir}
	if n, err := r.Uncommitted(t.Context()); err != nil || n {
		t.Fatalf("got %v, %v; want false", n, err)
	}
	if err := os.WriteFile(filepath.Join(tr.dir, "new.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Uncommitted(t.Context()); err != nil || !n {
		t.Fatalf("got %v, %v; want true", n, err)
	}
}

func TestResolveUsesMergeBase(t *testing.T) {
	ctx := context.Background()
	tr := newTestRepo(t)
	a := tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	tr.branch("feat")
	tr.commit(map[string]string{"b.txt": "b\n"}, "B")
	tr.checkout("feat")
	c := tr.commit(map[string]string{"c.txt": "c\n"}, "C")
	tr.checkout("main")
	tr.commit(map[string]string{"d.txt": "d\n"}, "D")

	r, err := Open(ctx, tr.dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(ctx, r, Range{BaseRef: "main", HeadRef: "feat"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.MergeBaseSHA != a || res.HeadSHA != c {
		t.Fatalf("mergebase=%s head=%s want %s %s", res.MergeBaseSHA, res.HeadSHA, a, c)
	}
	diff, err := r.Diff(ctx, res.MergeBaseSHA, res.HeadSHA)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(diff), "c.txt") || strings.Contains(string(diff), "d.txt") || strings.Contains(string(diff), "b.txt") {
		t.Fatalf("unexpected diff:\n%s", diff)
	}
}

func TestResolveDefaultBase(t *testing.T) {
	ctx := context.Background()
	tr := newTestRepo(t)
	sha := tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	tr.git("update-ref", "refs/remotes/origin/main", sha)
	tr.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")

	r, err := Open(ctx, tr.dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(ctx, r, Range{}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.BaseRef != "origin/main" || res.HeadRef != "HEAD" {
		t.Fatalf("got base=%q head=%q", res.BaseRef, res.HeadRef)
	}
}

func TestFetchFailureFallsBack(t *testing.T) {
	ctx := context.Background()
	tr := newTestRepo(t)
	sha := tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	tr.git("remote", "add", "origin", "/nonexistent/path/repo.git")
	tr.git("update-ref", "refs/remotes/origin/main", sha)
	tr.commit(map[string]string{"b.txt": "b\n"}, "B")

	r, err := Open(ctx, tr.dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(ctx, r, Range{BaseRef: "origin/main", HeadRef: "HEAD"}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "fetch failed") {
		t.Fatalf("warnings=%v", res.Warnings)
	}
	_, err = Resolve(ctx, r, Range{BaseRef: "origin/nope", HeadRef: "HEAD"}, true, nil)
	if err == nil || !strings.Contains(err.Error(), "origin/nope") {
		t.Fatalf("want error naming origin/nope, got %v", err)
	}
}

func TestASingleNameIsABranchOrACommit(t *testing.T) {
	tr := newTestRepo(t)
	root := tr.commit(map[string]string{"a.txt": "a\n"}, "A")
	tr.git("update-ref", "refs/remotes/origin/main", root)
	tr.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	tr.git("checkout", "-q", "-b", "team/feat")
	first := tr.commit(map[string]string{"b.txt": "b\n"}, "B")
	last := tr.commit(map[string]string{"c.txt": "c\n"}, "C")
	tr.git("update-ref", "refs/remotes/origin/theirs", last)
	tr.git("tag", "v1")
	tr.git("tag", "both")
	tr.branch("both")
	r := &Runner{Root: tr.dir}
	for arg, want := range map[string]struct{ base, from string }{
		"team/feat":            {"origin/main", root}, // all of the branch
		"heads/team/feat":      {"origin/main", root},
		"refs/heads/team/feat": {"origin/main", root},
		"origin/theirs":        {"origin/main", root},
		"HEAD":                 {"HEAD^", first}, // one commit, also when a branch is there
		"@":                    {"@^", first},
		"team/feat~0":          {"team/feat~0^", first},
		"v1":                   {"v1^", first},
		"both":                 {"both^", first}, // git takes the tag
		last:                   {last + "^", first},
		last[:9]:               {last[:9] + "^", first},
	} {
		rg, err := ParseRange(arg)
		if err != nil {
			t.Fatal(err)
		}
		res, err := Resolve(t.Context(), r, rg, false, nil)
		if err != nil || res.BaseRef != want.base || res.MergeBaseSHA != want.from || res.HeadSHA != last || res.HeadRef != arg {
			t.Errorf("%s: got %+v, %v", arg, res, err)
		}
	}
}

func TestABranchSeenFirstAfterTheFetch(t *testing.T) {
	theirs := newTestRepo(t)
	root := theirs.commit(map[string]string{"a.txt": "a\n"}, "A")
	mine := t.TempDir()
	theirs.git("clone", "-q", theirs.dir, mine)
	theirs.git("checkout", "-q", "-b", "feat")
	theirs.commit(map[string]string{"b.txt": "b\n"}, "B")
	last := theirs.commit(map[string]string{"c.txt": "c\n"}, "C")
	fetched := 0
	res, err := Resolve(t.Context(), &Runner{Root: mine}, Range{HeadRef: "origin/feat", Single: true}, true, func(string) { fetched++ })
	if err != nil || res.HeadSHA != last || res.MergeBaseSHA != root || fetched != 1 {
		t.Errorf("got %+v, %v, fetched %d times", res, err, fetched)
	}
}
