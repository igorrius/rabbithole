package store

import (
	"errors"
	"testing"
	"time"
)

func TestResults(t *testing.T) {
	s, _ := open(t)
	if _, err := s.LatestResult(ctx, "b", "h", "overview", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("empty store: %v", err)
	}
	first := Result{Review: key1, Base: "b", Head: "h", Kind: "overview", Provider: "claude", Model: "m1", Language: "uk", Prompt: 2, Analyzed: true, Text: "one"}
	second := first
	second.Model, second.Text, second.Analyzed, second.BuiltOn = "m2", "two", false, "h0"
	for _, r := range []Result{first, second, {Base: "b", Head: "h2", Kind: "overview", Text: "other commit"}, {Base: "b", Head: "h", Kind: "explain", Symbol: "x", Text: "x"}} {
		if err := s.SaveResult(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.LatestResult(ctx, "b", "h", "overview", "")
	if err != nil || time.Since(got.CreatedAt) > time.Minute {
		t.Fatalf("%+v, %v", got, err)
	}
	got.CreatedAt = time.Time{}
	if got != second {
		t.Errorf("got %+v, want %+v", got, second)
	}
	if got, err := s.PreviousResult(ctx, key1, "h3", "overview", ""); err != nil || got.Text != "two" {
		t.Errorf("previous: %+v, %v", got, err)
	}
	if got, err := s.PreviousResult(ctx, key1, "h", "overview", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("the same commit is not a previous one: %+v, %v", got, err)
	}
	if got, err := s.LatestResult(ctx, "b", "h", "explain", "x"); err != nil || got.Text != "x" {
		t.Errorf("%+v, %v", got, err)
	}
	if err := s.Sweep(ctx, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LatestResult(ctx, "b", "h", "overview", ""); err != nil {
		t.Errorf("results must stay: %v", err)
	}
}
