package store

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDrafts(t *testing.T) {
	s, _ := open(t)
	for _, d := range []Draft{{ID: "a", Module: "m"}, {ID: "b", Module: "m"}, {ID: "c"}, {ID: "d"}} {
		d.Code, d.By, d.Found = "code "+d.ID, "Claude", json.RawMessage(`{}`)
		if err := s.SaveDraft(ctx, key1, d); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() (out string) {
		t.Helper()
		l, err := s.ProposedDrafts(ctx, key1)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range l {
			out += d.ID
		}
		return out
	}
	if got := ids(); got != "" {
		t.Errorf("a draft must not show up by itself: %s", got)
	}
	for _, id := range []string{"a", "b", "c"} {
		if err := s.ProposeDraft(ctx, key1, id); err != nil {
			t.Fatal(err)
		}
	}
	if got := ids(); got != "bc" {
		t.Errorf("proposed: %s", got)
	}
	other := ReviewKey{BaseRef: "x", HeadRef: "y"}
	if err := s.ProposeDraft(ctx, other, "d"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a draft of another review: %v", err)
	}
	if err := s.DeleteDraft(ctx, other, "b"); err != nil || ids() != "bc" {
		t.Errorf("another review: %v, %s", err, ids())
	}
	if err := s.DeleteDraft(ctx, key1, "b"); err != nil || ids() != "c" {
		t.Errorf("%v, %s", err, ids())
	}
}
