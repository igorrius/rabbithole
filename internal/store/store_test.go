package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

var (
	ctx  = context.Background()
	key1 = ReviewKey{BaseRef: "main", HeadRef: "feat"}
	key2 = ReviewKey{BaseRef: "main", HeadRef: "other"}
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "nested", "review.db")
	s, _, err := Open(p, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, p
}

func sample() Comment {
	return Comment{Key: key1, HeadSHA: "aaa", Path: "a.go", Side: "new", Line: 3, HunkID: "h1", Kind: "remark", Body: "hello"}
}

func TestCommentCRUD(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddComment(ctx, sample())
	if err != nil || c.ID <= 0 {
		t.Fatalf("add: %+v %v", c, err)
	}
	list, _ := s.ListComments(ctx, key1, "aaa")
	if len(list) != 1 || list[0].Body != "hello" {
		t.Fatalf("list %+v", list)
	}
	u, err := s.UpdateComment(ctx, c.ID, "blocker", "changed")
	if err != nil || u.Kind != "blocker" || u.Body != "changed" {
		t.Fatalf("update %+v %v", u, err)
	}
	list, _ = s.ListComments(ctx, key1, "aaa")
	if list[0].Kind != "blocker" || list[0].Body != "changed" {
		t.Fatalf("list after update %+v", list)
	}
	if err := s.DeleteComment(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = s.ListComments(ctx, key1, "aaa")
	if len(list) != 0 {
		t.Fatalf("not deleted")
	}
	if err := s.DeleteComment(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := s.UpdateComment(ctx, c.ID, "note", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
}

func TestCommentValidation(t *testing.T) {
	s, _ := open(t)
	bad := []func(*Comment){
		func(c *Comment) { c.Kind = "nit" },
		func(c *Comment) { c.Side = "both" },
		func(c *Comment) { c.Body = "   " },
	}
	for i, mut := range bad {
		c := sample()
		mut(&c)
		if _, err := s.AddComment(ctx, c); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	c, _ := s.AddComment(ctx, sample())
	if _, err := s.UpdateComment(ctx, c.ID, "nit", "x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("update invalid kind: %v", err)
	}
}

func add(t *testing.T, s *Store, c Comment) {
	t.Helper()
	if _, err := s.AddComment(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func setReviewed(t *testing.T, s *Store, key ReviewKey, hunk string, on bool) {
	t.Helper()
	if err := s.SetReviewed(ctx, key, hunk, on); err != nil {
		t.Fatal(err)
	}
}

func TestCommentOutdated(t *testing.T) {
	s, _ := open(t)
	add(t, s, sample())
	l, _ := s.ListComments(ctx, key1, "bbb")
	if !l[0].Outdated {
		t.Fatal("want outdated")
	}
	l, _ = s.ListComments(ctx, key1, "aaa")
	if l[0].Outdated {
		t.Fatal("want current")
	}
}

func TestCommentsScopedByKey(t *testing.T) {
	s, _ := open(t)
	add(t, s, sample())
	l, _ := s.ListComments(ctx, key2, "aaa")
	if len(l) != 0 {
		t.Fatalf("leaked across keys: %+v", l)
	}
}

func TestCommentsOrdered(t *testing.T) {
	s, _ := open(t)
	for _, c := range []struct {
		path string
		line int
	}{{"b.go", 1}, {"a.go", 9}, {"a.go", 2}} {
		x := sample()
		x.Path, x.Line = c.path, c.line
		add(t, s, x)
	}
	l, _ := s.ListComments(ctx, key1, "aaa")
	if l[0].Path != "a.go" || l[0].Line != 2 || l[1].Line != 9 || l[2].Path != "b.go" {
		t.Fatalf("order %+v", l)
	}
}

func TestReviewedToggle(t *testing.T) {
	s, _ := open(t)
	for i := 0; i < 2; i++ {
		if err := s.SetReviewed(ctx, key1, "h1", true); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := s.Reviewed(ctx, key1)
	if !m["h1"] || len(m) != 1 {
		t.Fatalf("%v", m)
	}
	if m2, _ := s.Reviewed(ctx, key2); len(m2) != 0 {
		t.Fatalf("leaked %v", m2)
	}
	setReviewed(t, s, key1, "h1", false)
	setReviewed(t, s, key1, "h1", false)
	m, _ = s.Reviewed(ctx, key1)
	if len(m) != 0 {
		t.Fatalf("%v", m)
	}
}

func TestReopenPersists(t *testing.T) {
	s, p := open(t)
	add(t, s, sample())
	setReviewed(t, s, key1, "h1", true)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, _, err := Open(p, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	l, _ := s2.ListComments(ctx, key1, "aaa")
	m, _ := s2.Reviewed(ctx, key1)
	if len(l) != 1 || !m["h1"] {
		t.Fatalf("lost data: %v %v", l, m)
	}
}
