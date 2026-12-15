package store

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestPlaceSurvivesReopen(t *testing.T) {
	s, path := open(t)
	if p, err := s.Place(ctx, key1); err != nil || p != nil {
		t.Fatalf("empty store: %s, %v", p, err)
	}
	if err := s.SetPlace(ctx, key1, json.RawMessage(`{"tabs": ["a.go"]}`)); err != nil {
		t.Fatal(err)
	}
	again, _, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Tabs []string }
	p, err := again.Place(ctx, key1)
	if err != nil || json.Unmarshal(p, &got) != nil || len(got.Tabs) != 1 || got.Tabs[0] != "a.go" {
		t.Errorf("got %s, %v", p, err)
	}
	if p, _ := again.Place(ctx, key2); p != nil {
		t.Errorf("another review got %s", p)
	}
}

func TestPlaceMustBeJSON(t *testing.T) {
	s, _ := open(t)
	if err := s.SetPlace(ctx, key1, json.RawMessage(`{"tabs"`)); !errors.Is(err, ErrInvalid) {
		t.Errorf("got %v", err)
	}
	if err := s.SetReviewed(ctx, key1, "h", true); err != nil {
		t.Errorf("the store is broken: %v", err)
	}
}
