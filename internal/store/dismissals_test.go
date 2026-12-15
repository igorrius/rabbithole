package store

import (
	"reflect"
	"testing"
)

func TestDismissals(t *testing.T) {
	s, _ := mustOpen(t, t.TempDir()+"/review.db", "")
	key, other := ReviewKey{BaseRef: "main", HeadRef: "a"}, ReviewKey{BaseRef: "main", HeadRef: "b"}
	d := Dismissal{HeadSHA: "h", NoteID: "n", Path: "a.go", Line: 3, Kind: "risk", Text: "x", Done: "dismissed", Code: []string{"a", "b"}, Center: 1}
	for _, done := range []string{"dismissed", "commented"} { // the second one replaces the first
		d.Done = done
		if err := s.AddDismissal(t.Context(), key, d); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Dismissals(t.Context(), key)
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	d.ID = got[0].ID
	if !reflect.DeepEqual(got[0], d) {
		t.Errorf("%+v", got[0])
	}
	if got, err := s.Dismissals(t.Context(), other); err != nil || len(got) != 0 {
		t.Errorf("another review: %+v %v", got, err)
	}
	if err := s.DeleteDismissal(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Dismissals(t.Context(), key); len(got) != 0 {
		t.Errorf("still there: %+v", got)
	}
}
