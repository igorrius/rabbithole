package guidance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/looks"
	"github.com/igorrius/rabbithole/internal/store"
)

func withLooks(s *Service, own ...looks.Look) {
	s.d.Looks = func(context.Context) []looks.Look { return looks.All(own) }
}

func TestLookAtOneSubject(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	withLooks(s, looks.Look{ID: "own", Name: "Idempotent", Text: "Every consumer takes a message twice.", Own: true})
	overview := s.result(Question{Kind: KindOverview}, with(r), "All.\n"+hintsMark+`[{"path":"a.go","line":6,"kind":"risk","text":"known already"}]`)
	if err := s.d.Store.SaveResult(t.Context(), overview); err != nil {
		t.Fatal(err)
	}
	other := s.result(Question{Kind: KindLook, Symbol: "look:tests"}, with(r), "T.\n"+hintsMark+`[{"path":"a.go","line":7,"kind":"risk","text":"from another look"}]`)
	if err := s.d.Store.SaveResult(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ask(t.Context(), Question{Kind: KindLook, Look: "none"}, with(r), func(guide.Event) {}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown look: %v", err)
	}
	for _, id := range []string{"own", "own", "security"} {
		if _, err := s.Ask(t.Context(), Question{Kind: KindLook, Look: id}, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
	}
	if r.calls.Load() != 2 {
		t.Fatalf("%d calls: an answer is paid for twice", r.calls.Load())
	}
	q := r.requests[0]
	for _, want := range []string{"one subject only: Idempotent", "Every consumer takes a message twice.", "a.go:6 known already", "a.go:7 from another look", "modified a.go +1"} {
		if !strings.Contains(q.Prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if q.Model != "opus" || q.Quick {
		t.Errorf("request %+v", q)
	}
	withLooks(s, looks.Look{ID: "own", Name: "Idempotent", Text: "Other.", Own: true})
	if _, err := s.Cached(t.Context(), Question{Kind: KindLook, Look: "own"}, with(r)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an answer to another text: %v", err)
	}
}

func TestLookAfterNewCommits(t *testing.T) {
	r := &scripted{text: "Now.\n" + hintsMark + `[{"keep":1}]`}
	s, set := reviewed(t, r, delta, bigChange())
	withLooks(s)
	q := Question{Kind: KindLook, Look: "security"}
	if _, err := s.Cached(t.Context(), q, set); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("never asked: %v", err)
	}
	resolved, err := s.resolve(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	old := s.result(resolved, set, "Was.\n"+hintsMark+`[{"path":"a.go","line":6,"kind":"risk","text":"six"},{"path":"a.go","line":7,"kind":"security","text":"seven"}]`)
	old.Head = "before"
	if err := s.d.Store.SaveResult(t.Context(), old); err != nil {
		t.Fatal(err)
	}

	// Nothing is spent before the reviewer asks, and what still holds is shown.
	c, err := s.Cached(t.Context(), q, set)
	if err != nil || !slices.Equal(c.Outdated, []string{"commits"}) {
		t.Fatalf("%+v, %v", c, err)
	}
	if text, hints := SplitHints(c.Text, s.d.Tools.Files); text != "Was." || len(hints) != 1 || hints[0].Line != 8 {
		t.Errorf("%q %+v", text, hints)
	}
	if r.calls.Load() != 0 {
		t.Fatal("the model was asked")
	}

	a, err := s.Ask(t.Context(), q, set, func(guide.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	p := r.requests[0].Prompt
	for _, want := range []string{"Security", "an earlier version", "1. [risk] a.go:8 six", "2. [security] a.go:9 seven (the code here has changed)", "+seven!"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
	if text, hints := SplitHints(a, s.d.Tools.Files); text != "Now." || len(hints) != 1 || hints[0].Text != "six" {
		t.Errorf("%q %+v", text, hints)
	}
	if c, err := s.Cached(t.Context(), q, set); err != nil || len(c.Outdated) != 0 {
		t.Errorf("%+v, %v", c, err)
	}
}
