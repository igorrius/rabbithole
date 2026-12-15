package guidance

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
)

// translator answers like a model: "EN " before every text it is given.
type translator struct {
	calls  atomic.Int32
	last   guide.Request
	answer string // instead of a translation
}

func (r *translator) Run(_ context.Context, _ guide.Access, q guide.Request, _ func(guide.Event)) (guide.Answer, error) {
	r.calls.Add(1)
	r.last = q
	if r.answer != "" {
		return guide.Answer{Text: r.answer}, nil
	}
	var in []string
	if err := json.Unmarshal([]byte(q.Prompt[strings.Index(q.Prompt, "["):]), &in); err != nil {
		return guide.Answer{}, err
	}
	for i := range in {
		in[i] = "EN " + in[i]
	}
	b, err := json.Marshal(in)
	return guide.Answer{Text: "Here you are:\n```json\n" + string(b) + "\n```"}, err
}

func TestTranslate(t *testing.T) {
	s := service(t, &runner{})
	r := &translator{}
	set := Settings{Runner: r, Provider: "claude", Model: "opus", FastModel: "haiku", Language: "uk"}
	texts := []string{"Чому `x`?", "Гонка", "Чому `x`?"}

	got, missing, err := s.Translated(t.Context(), texts, "en")
	if err != nil || missing != 2 || !slices.Equal(got, texts) || r.calls.Load() != 0 {
		t.Errorf("before: %q, %d missing, %v", got, missing, err)
	}
	got, err = s.Translate(t.Context(), texts, "en", set)
	if err != nil || !slices.Equal(got, []string{"EN Чому `x`?", "EN Гонка", "EN Чому `x`?"}) {
		t.Fatalf("%q, %v", got, err)
	}
	if r.last.Model != "haiku" || r.last.Tools != nil || !r.last.Quick || !strings.Contains(r.last.System+r.last.Prompt, "English") {
		t.Errorf("request: %+v", r.last)
	}
	// Only what is new is paid for.
	if _, err := s.Translate(t.Context(), texts, "en", set); err != nil || r.calls.Load() != 1 {
		t.Errorf("again: %d calls, %v", r.calls.Load(), err)
	}
	texts = append(texts, "Нове")
	if got, missing, _ := s.Translated(t.Context(), texts, "en"); missing != 1 || got[1] != "EN Гонка" || got[3] != "Нове" {
		t.Errorf("one more: %q, %d missing", got, missing)
	}
	if _, err := s.Translate(t.Context(), texts, "en", set); err != nil || r.calls.Load() != 2 || strings.Contains(r.last.Prompt, "Гонка") {
		t.Errorf("one more: %d calls, %v\n%s", r.calls.Load(), err, r.last.Prompt)
	}
	if _, missing, _ := s.Translated(t.Context(), texts, "pl"); missing != 3 {
		t.Errorf("another language: %d missing", missing)
	}
}

func TestTranslateNothing(t *testing.T) {
	s, r := service(t, &runner{}), &translator{}
	if got, err := s.Translate(t.Context(), nil, "en", Settings{Runner: r, Model: "m"}); err != nil || len(got) != 0 || r.calls.Load() != 0 {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := s.Translate(t.Context(), []string{"a"}, "en", Settings{Runner: r}); !errors.Is(err, ErrNoModel) {
		t.Errorf("%v", err)
	}
}

func TestBadTranslationIsNotKept(t *testing.T) {
	for name, answer := range map[string]string{
		"not JSON": "Sorry", "too few": `["a"]`, "empty": `["Why x?", ""]`, "code is lost": `["Why y?", "Race"]`,
	} {
		s, r := service(t, &runner{}), &translator{answer: answer}
		texts := []string{"Чому `x`?", "Гонка"}
		if got, err := s.Translate(t.Context(), texts, "en", Settings{Runner: r, Model: "m"}); !errors.Is(err, ErrTranslation) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if _, missing, _ := s.Translated(t.Context(), texts, "en"); missing != 2 {
			t.Errorf("%s was kept", name)
		}
	}
}
