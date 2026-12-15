package store

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestThreads(t *testing.T) {
	s, path := open(t)
	if l, err := s.Threads(ctx, key1); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("empty store: %v, %v", l, err)
	}
	for _, p := range [][2]string{{"b", `{"n":1}`}, {"a", `{"n":2}`}, {"b", `{"n":3}`}} {
		if err := s.SetThread(ctx, key1, p[0], json.RawMessage(p[1])); err != nil {
			t.Fatal(err)
		}
	}
	again, _, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	l, err := again.Threads(ctx, key1)
	if err != nil || len(l) != 2 || string(l[0]) != `{"n":2}` || string(l[1]) != `{"n":3}` {
		t.Fatalf("%s, %v", l, err)
	}
	if l, _ := s.Threads(ctx, ReviewKey{BaseRef: "other", HeadRef: key1.HeadRef}); len(l) != 0 {
		t.Errorf("another review has %s", l)
	}
	if err := s.DeleteThread(ctx, key1, "b"); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Threads(ctx, key1); len(l) != 1 {
		t.Errorf("after deleting: %s", l)
	}
	if err := s.DeleteThread(ctx, key1, "gone"); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	for id, data := range map[string]string{"x": "{", "": "{}"} {
		if err := s.SetThread(ctx, key1, id, json.RawMessage(data)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q %q: %v", id, data, err)
		}
	}
}
