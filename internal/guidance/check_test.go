package guidance

import (
	"errors"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/store"
)

func TestCheckComments(t *testing.T) {
	comments := []Commented{{ID: 7, Path: "a.go", Line: 9, Changed: true, Kind: "blocker", Body: "No limit.\nAdd one."}, {ID: 9, Path: "b.go", Line: 1, Kind: "question", Body: "Why?"}}
	r := &scripted{text: "```json\n[{\"id\":7,\"status\":\"fixed\",\"reason\":\" a.go:9 \"},{\"id\":9,\"status\":\"open\",\"reason\":\"\"}]\n```"}
	s := service(t, &runner{})
	set := with(&runner{})
	set.Runner, set.FastModel = r, "haiku"
	got, err := s.Check(t.Context(), comments, parse(t, delta), set)
	if err != nil || got[7] != (store.Check{Status: "fixed", Reason: "a.go:9", By: "guide"}) || got[9].Status != "open" {
		t.Fatalf("%+v, %v", got, err)
	}
	q := r.requests[0]
	for _, want := range []string{"7. blocker at a.go:9, this line has changed: No limit.", "9. question at b.go:1: Why?", "+seven!", "Ukrainian"} {
		if !strings.Contains(q.Prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, q.Prompt)
		}
	}
	if q.Model != "opus" {
		t.Errorf("model %s", q.Model)
	}
	for name, text := range map[string]string{"prose": "All fine.", "one is missing": `[{"id":7,"status":"fixed"}]`, "unknown status": `[{"id":7,"status":"fixed"},{"id":9,"status":"done"}]`} {
		r.text = text
		if _, err := s.Check(t.Context(), comments, nil, set); !errors.Is(err, ErrCheck) {
			t.Errorf("%s: %v", name, err)
		}
	}
	calls := r.calls.Load()
	if got, err := s.Check(t.Context(), nil, nil, set); err != nil || len(got) != 0 || r.calls.Load() != calls {
		t.Errorf("nothing to check: %v, %v", got, err)
	}
}
