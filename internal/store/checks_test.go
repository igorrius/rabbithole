package store

import (
	"errors"
	"testing"
)

func TestChecksAndSettling(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddComment(ctx, Comment{Key: key1, HeadSHA: "h1", Path: "a.go", Side: "new", Line: 1, Kind: "remark", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	get := func(head string) Comment {
		t.Helper()
		l, err := s.ListComments(ctx, key1, head)
		if err != nil || len(l) != 1 {
			t.Fatalf("%+v, %v", l, err)
		}
		return l[0]
	}
	if got := get("h2"); got.Check != nil || got.Settled {
		t.Errorf("at first: %+v", got)
	}
	want := Check{Status: StatusFixed, Reason: "there is a limit now", By: ByGuide}
	if err := s.SetCheck(ctx, c.ID, "h2", want); err != nil {
		t.Fatal(err)
	}
	if got := get("h2"); got.Check == nil || *got.Check != want || got.Settled {
		t.Errorf("a proposal must not settle anything: %+v", got)
	}
	if got := get("h3"); got.Check != nil {
		t.Errorf("another commit: %+v", got)
	}
	if err := s.SettleComment(ctx, c.ID, "h2", true); err != nil || !get("h3").Settled {
		t.Errorf("settled: %v", err)
	}
	if err := s.SettleComment(ctx, c.ID, "h2", false); err != nil {
		t.Fatal(err)
	}
	if got := get("h2"); got.Settled || got.Check.Status != StatusOpen || got.Check.By != ByReviewer {
		t.Errorf("reopened: %+v %+v", got, got.Check)
	}
	if _, err := s.UpdateComment(ctx, c.ID, "remark", "y"); err != nil || get("h2").Check != nil {
		t.Errorf("a changed comment has to be checked again: %v", err)
	}
	if err := s.SetCheck(ctx, c.ID, "h2", Check{Status: "maybe"}); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
	if err := s.SettleComment(ctx, 99, "h2", true); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}
