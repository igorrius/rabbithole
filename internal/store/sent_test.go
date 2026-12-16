package store

import "testing"

func TestSent(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddComment(ctx, Comment{Key: key1, HeadSHA: "h1", Path: "a.go", Side: "new", Line: 1, Kind: "remark", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	get := func() *Sent {
		t.Helper()
		l, err := s.ListComments(ctx, key1, "h1")
		if err != nil || len(l) != 1 {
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
