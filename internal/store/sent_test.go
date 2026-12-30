package store

import "testing"

func TestSent(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddComment(ctx, Comment{Key: key1, HeadSHA: "h1", BaseSHA: "b1", Path: "a.go", Side: "new", Line: 1, Kind: "remark", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	get := func() *Sent {
		t.Helper()
		l, err := s.ListComments(ctx, key1, "h1")
		if err != nil || len(l) != 1 || l[0].BaseSHA != "b1" {
			t.Fatalf("%+v, %v", l, err)
		}
		return l[0].Sent
	}
	if get() != nil {
		t.Error("sent before it was")
	}
	if err := s.MarkSent(ctx, c.ID, "https://x/#note_1", c.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if got := get(); got == nil || *got != (Sent{Link: "https://x/#note_1"}) {
		t.Errorf("got %+v", got)
	}
	if err := s.SettleComment(ctx, c.ID, "h1", true); err != nil || get().Changed {
		t.Errorf("settling is not an edit: %v", err)
	}
	if _, err := s.UpdateComment(ctx, c.ID, "remark", "y"); err != nil || !get().Changed {
		t.Errorf("an edit is not seen: %v", err)
	}
}

func TestResolvedIsSeenOnce(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddComment(ctx, Comment{Key: key1, HeadSHA: "h1", Path: "a.go", Side: "new", Line: 1, Kind: "remark", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := s.SeeResolved(ctx, c.ID, true); err != nil || changed {
		t.Errorf("never sent: %v, %v", changed, err)
	}
	if err := s.MarkSent(ctx, c.ID, "x", c.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	for i, x := range []struct{ resolved, changed bool }{{false, false}, {true, true}, {true, false}, {false, true}} {
		if changed, err := s.SeeResolved(ctx, c.ID, x.resolved); err != nil || changed != x.changed {
			t.Errorf("%d: %v, %v", i, changed, err)
		}
	}
}

func TestSentAgainKeepsWhatWasSeen(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddComment(ctx, Comment{Key: key1, HeadSHA: "h1", Path: "a.go", Side: "new", Line: 1, Kind: "remark", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkSent(ctx, c.ID, "x", c.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SeeResolved(ctx, c.ID, true); err != nil {
		t.Fatal(err)
	}
	if c, err = s.UpdateComment(ctx, c.ID, "remark", "y"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkSent(ctx, c.ID, "x", c.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if l, err := s.ListComments(ctx, key1, "h1"); err != nil || l[0].Sent == nil || l[0].Sent.Changed {
		t.Errorf("%+v, %v", l, err)
	}
	if changed, err := s.SeeResolved(ctx, c.ID, true); err != nil || changed {
		t.Errorf("an update looks like a new decision: %v, %v", changed, err)
	}
}

func TestDiscussionChecks(t *testing.T) {
	s, _ := open(t)
	d := DiscussionState{"d", 1}
	if err := s.CheckDiscussion(ctx, key1, d, "h1", Check{Status: StatusFixed, Reason: "a.go:1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckDiscussion(ctx, key1, d, "h1", Check{Status: "nice"}); err == nil {
		t.Error("an unknown status is kept")
	}
	if got, err := s.DiscussionChecks(ctx, key1, "h1"); err != nil || got[d] == nil || *got[d] != (Check{StatusFixed, "a.go:1", ByGuide}) || got[DiscussionState{"d", 2}] != nil {
		t.Errorf("%+v, %v", got, err)
	}
	if got, _ := s.DiscussionChecks(ctx, key1, "h2"); len(got) != 0 {
		t.Errorf("for another commit: %+v", got)
	}
}
