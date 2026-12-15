package gitx

import (
	"path/filepath"
	"testing"
)

func TestFetchRefLeavesBranchesAlone(t *testing.T) {
	remote := newTestRepo(t)
	remote.commit(map[string]string{"a": "1"}, "base")
	remote.git("branch", "-m", "trunk")
	remote.checkout("trunk")
	remote.git("switch", "-q", "-c", "topic")
	head := remote.commit(map[string]string{"a": "2"}, "change")
	remote.git("update-ref", "refs/merge-requests/3/head", head)
	remote.checkout("trunk")

	clone := &testRepo{t: t, dir: filepath.Join(t.TempDir(), "c")}
	remote.git("clone", "-q", remote.dir, clone.dir)
	r, err := Open(t.Context(), clone.dir)
	if err != nil {
		t.Fatal(err)
	}
	branches := clone.git("branch", "-a")
	const ref = OwnRefs + "origin/merge-requests/3"
	if err := r.FetchRef(t.Context(), "origin", "refs/merge-requests/3/head", ref); err != nil {
		t.Fatal(err)
	}
	if got, err := r.RevParse(t.Context(), ref); err != nil || got != head {
		t.Errorf("fetched %s, %v", got, err)
	}
	if clone.git("branch", "-a") != branches || clone.git("status", "--porcelain") != "" {
		t.Error("the branches or the files have changed")
	}
	if err := r.FetchRef(t.Context(), "origin", "refs/heads/topic", "refs/heads/trunk"); err == nil {
		t.Error("a branch can be overwritten")
	}

	if got, err := r.RemoteDefault(t.Context(), "origin", false); err != nil || got != "origin/trunk" {
		t.Errorf("default = %q, %v", got, err)
	}
	clone.git("remote", "set-head", "origin", "--delete")
	if got, err := r.RemoteDefault(t.Context(), "origin", true); err != nil || got != "origin/trunk" {
		t.Errorf("asked default = %q, %v", got, err)
	}
	if _, err := r.RemoteDefault(t.Context(), "origin", false); err == nil {
		t.Error("a guess without any reason")
	}
}
