package store

import "testing"

func TestTask(t *testing.T) {
	s, _ := open(t)
	if got, err := s.Task(ctx, key1); err != nil || got != "" {
		t.Errorf("%q, %v", got, err)
	}
	for _, text := range []string{"one", "two"} {
		if err := s.SetTask(ctx, key1, text); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Task(ctx, key1); err != nil || got != "two" {
		t.Errorf("%q, %v", got, err)
	}
	if got, _ := s.Task(ctx, ReviewKey{BaseRef: "x", HeadRef: key1.HeadRef}); got != "" {
		t.Errorf("another review: %q", got)
	}
}
