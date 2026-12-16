package gitx

import (
	"fmt"
	"testing"
)

func TestEarlier(t *testing.T) {
	r := newTestRepo(t)
	r.commit(map[string]string{"a.go": "1", "ключ.go": "1"}, "first")
	r.branch("feature")
	r.checkout("feature")
	r.commit(map[string]string{"b.go": "1"}, "one")
	r.commit(map[string]string{"c.go": "1"}, "two")
	r.checkout("-")
	r.commit(map[string]string{"a.go": "2"}, "second")
	r.git("merge", "-q", "--no-ff", "-m", "merge", "feature")
	git, err := Open(t.Context(), r.dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := git.Earlier(t.Context(), "HEAD", 10)
	if want := "[[b.go c.go] [a.go] [a.go ключ.go]]"; err != nil || fmt.Sprint(got) != want {
		t.Errorf("%v %v, want %s", got, err, want)
	}
	if got, _ := git.Earlier(t.Context(), "HEAD", 1); len(got) != 1 {
		t.Errorf("limit: %v", got)
	}
}
