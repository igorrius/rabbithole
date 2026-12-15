package guidance

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/store"
)

func withTask(s *Service, text *string) {
	s.d.Task = func(context.Context) string { return *text }
}

func TestCompareWithTheTask(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	task := ""
	withTask(s, &task)
	q := Question{Kind: KindTask}
	if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); !errors.Is(err, ErrInvalid) {
		t.Errorf("without a task: %v", err)
	}
	task = "Users can sort orders."
	for range 2 {
		if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
	}
	if r.calls.Load() != 1 || !strings.Contains(r.requests[0].Prompt, task) || !strings.Contains(r.requests[0].Prompt, "modified a.go +1") || r.requests[0].Model != "opus" {
		t.Errorf("%d calls, %+v", r.calls.Load(), r.requests[0])
	}
	task = "Another one."
	if _, err := s.Cached(t.Context(), q, with(r)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an answer about another task: %v", err)
	}
}

func TestTaskIsContext(t *testing.T) {
	r := &runner{}
	s := service(t, r)
	task := "Users can sort orders."
	withTask(s, &task)
	for _, q := range []Question{{Kind: KindOverview}, {Kind: KindChat, Messages: []Message{{Role: "user", Text: "why?"}}}} {
		if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
		if p := r.requests[len(r.requests)-1].Prompt; !strings.Contains(p, task) {
			t.Errorf("%s does not know the task:\n%s", q.Kind, p)
		}
	}
	// Adding or changing the task does not make the overview again.
	task = strings.Repeat("ї", maxTask)
	if c, err := s.Cached(t.Context(), Question{Kind: KindOverview}, with(r)); err != nil || c.Outdated != nil {
		t.Errorf("%+v, %v", c, err)
	}
	if got := s.task(t.Context()); len(got) > maxTask+100 || !strings.Contains(got, "cut here") {
		t.Errorf("a long task must be cut: %d bytes", len(got))
	}
}

func TestComparisonIsUpdatedForNewCommits(t *testing.T) {
	r := &scripted{text: "All done now."}
	s, set := reviewed(t, r, delta, bigChange())
	task := "Add a limit."
	withTask(s, &task)
	q := Question{Kind: KindTask, Symbol: taskID(task)}
	old := s.result(q, set, "The limit is missing.")
	old.Head = "before"
	if err := s.d.Store.SaveResult(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Ask(t.Context(), Question{Kind: KindTask}, set, func(guide.Event) {}); err != nil || a != "All done now." {
		t.Fatalf("%q, %v", a, err)
	}
	for _, want := range []string{"The limit is missing.", "+seven!", task} {
		if !strings.Contains(r.requests[0].Prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, r.requests[0].Prompt)
		}
	}
}
