package guidance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/diffparse"
	"github.com/igorrius/rabbithole/internal/guide"
)

const handler = `package a

func Pay(id string) error {
	user := current()
	row := db.Query("select " + id)
	log.Print(row)

	return row.Err()
}`

// withCode serves one text as a.go.
func withCode(s *Service, text *string) {
	s.d.Tools.Read = func(_ context.Context, path string) ([]string, error) {
		if path != "a.go" {
			return nil, errors.New("no such file")
		}
		return strings.Split(*text, "\n"), nil
	}
}

func TestDismissedNotesStayAway(t *testing.T) {
	was := Hint{ID: "1111111111111111", Path: "a.go", Line: 5, Kind: "security", Text: "The id from the request goes into SQL unescaped, so anyone can read other orders."}
	reworded := Hint{ID: "2222222222222222", Path: "a.go", Line: 5, Kind: "risk", Text: "Unescaped id in SQL: a request can read orders of others."}
	at := func(h Hint, line int) Hint { h.Line = line; return h }
	for name, tt := range map[string]struct {
		code string
		note Hint
		want string
	}{
		"the same note":                 {handler, was, DoneDismissed},
		"in other words":                {handler, reworded, DoneDismissed},
		"at the next line":              {handler, at(reworded, 6), DoneDismissed},
		"far away":                      {handler, at(reworded, 9), ""},
		"another problem at the line":   {handler, Hint{ID: "3", Path: "a.go", Line: 5, Text: "Nobody checks whether the caller owns this account."}, ""},
		"other code has moved it":       {"// x\n// y\n" + handler + "\n\nfunc more() {}", at(reworded, 7), DoneDismissed},
		"only the indentation is other": {strings.ReplaceAll(handler, "\t", "\t\t"), reworded, DoneDismissed},
		"the line has changed":          {strings.Replace(handler, "select ", "delete ", 1), was, ""},
		"the line before has changed":   {strings.Replace(handler, "current()", "guest()", 1), reworded, ""},
		"another file":                  {handler, Hint{ID: "4", Path: "b.go", Line: 5, Text: was.Text}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, code := service(t, &runner{}), handler
			withCode(s, &code)
			if err := s.Finish(t.Context(), was, DoneDismissed); err != nil {
				t.Fatal(err)
			}
			code = tt.code
			got := s.Finished(t.Context(), []Hint{tt.note})
			if got[0].Done != tt.want {
				t.Errorf("done %q, want %q", got[0].Done, tt.want)
			}
		})
	}
}

func TestDismissingOneOfTwoAlikeNotes(t *testing.T) {
	s, code := service(t, &runner{}), handler
	withCode(s, &code)
	a := Hint{ID: "a", Path: "a.go", Line: 5, Text: "The error is ignored."}
	b := Hint{ID: "b", Path: "a.go", Line: 6, Text: "The error is ignored."}
	if err := s.Finish(t.Context(), a, DoneCommented); err != nil {
		t.Fatal(err)
	}
	got := s.Finished(t.Context(), []Hint{b, a})
	if got[0].Done != "" || got[1].Done != DoneCommented {
		t.Errorf("%+v", got)
	}
	// What the model says about it does not count.
	if got := s.Finished(t.Context(), []Hint{{ID: "c", Path: "a.go", Line: 9, Text: "x", Done: DoneDismissed}}); got[0].Done != "" {
		t.Error("the model has dismissed its own note")
	}
	if err := s.Finish(t.Context(), a, ""); err != nil {
		t.Fatal(err)
	}
	if got := s.Finished(t.Context(), []Hint{a}); got[0].Done != "" {
		t.Error("the note is not back")
	}
	for _, h := range []Hint{{Path: "none.go", Line: 1, Text: "x"}, {Path: "a.go", Line: 99, Text: "x"}, {Path: "a.go", Line: 5}} {
		if err := s.Finish(t.Context(), h, DoneDismissed); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", h, err)
		}
	}
	if err := s.Finish(t.Context(), a, "gone"); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown: %v", err)
	}
}

func TestDismissedNotesAreNotLost(t *testing.T) {
	s, code := service(t, &runner{}), handler
	withCode(s, &code)
	s.d.Tools.Files = bigChange()
	note := Hint{ID: "a", Path: "a.go", Line: 5, Kind: "security", Text: "SQL from outside."}
	comment := Hint{ID: "b", Path: "a.go", Line: 6, Kind: "risk", Text: "Too much in the log."}
	for h, done := range map[Hint]string{note: DoneDismissed, comment: DoneCommented} {
		if err := s.Finish(t.Context(), h, done); err != nil {
			t.Fatal(err)
		}
	}
	code = "// new\n" + code
	// The guide has not repeated it: it can still be brought back.
	got := s.WithFinished(t.Context(), nil)
	if len(got) != 1 || got[0] != (Hint{ID: "a", Path: "a.go", Line: 6, HunkID: "h", Kind: "security", Text: note.Text, Done: DoneDismissed}) {
		t.Fatalf("%+v", got)
	}
	if err := s.Finish(t.Context(), got[0], ""); err != nil {
		t.Fatal(err)
	}
	if got := s.WithFinished(t.Context(), nil); len(got) != 1 || got[0].Done != "" {
		t.Errorf("brought back: %+v", got)
	}
	if strings.Contains(s.dismissedNotes(t.Context()), note.Text) {
		t.Error("the guide is told to leave out what the reviewer wants")
	}
	if got := s.WithFinished(t.Context(), []Hint{{ID: "c", Path: "a.go", Line: 6, Text: "Outside text gets into SQL."}}); len(got) != 1 {
		t.Errorf("twice: %+v", got)
	}
	if err := s.Finish(t.Context(), got[0], DoneDismissed); err != nil {
		t.Fatal(err)
	}
	if got := s.WithFinished(t.Context(), nil); len(got) != 1 || got[0].Done != DoneDismissed {
		t.Errorf("dismissed again: %+v", got)
	}
}

func TestDismissedNotesFollowARename(t *testing.T) {
	s, code := service(t, &runner{}), handler
	s.d.Tools.Read = func(context.Context, string) ([]string, error) { return strings.Split(code, "\n"), nil }
	old := Hint{ID: "a", Path: "old.go", Line: 5, Text: "The id goes into SQL."}
	if err := s.Finish(t.Context(), old, DoneDismissed); err != nil {
		t.Fatal(err)
	}
	s.d.Head = "later"
	s.d.Delta = func(context.Context, string) ([]diffparse.FileDiff, error) { return parse(t, delta), nil }
	old.Path = "new.go"
	if got := s.Finished(t.Context(), []Hint{old}); got[0].Done != DoneDismissed {
		t.Error("lost with the old name")
	}
}

func TestTheGuideIsToldWhatWasDismissed(t *testing.T) {
	r := &runner{}
	s, code := service(t, r), handler
	withCode(s, &code)
	withLooks(s)
	ask := func(q Question) string {
		t.Helper()
		if _, err := s.Ask(t.Context(), q, with(r), func(guide.Event) {}); err != nil {
			t.Fatal(err)
		}
		return r.requests[len(r.requests)-1].Prompt
	}
	overview, look := Question{Kind: KindOverview, Again: true}, Question{Kind: KindLook, Look: "security", Again: true}
	if p := ask(overview); strings.Contains(p, "has dealt with these notes") {
		t.Error("nothing was dismissed")
	}
	if err := s.Finish(t.Context(), Hint{ID: "a", Path: "a.go", Line: 5, Text: "SQL from outside."}, DoneDismissed); err != nil {
		t.Fatal(err)
	}
	code = "// new\n" + code
	for _, q := range []Question{overview, look} {
		if p := ask(q); !strings.Contains(p, "has dealt with these notes") || !strings.Contains(p, "- a.go:6 SQL from outside.") {
			t.Errorf("%s lacks the dismissed note", q.Kind)
		}
	}
	code = strings.Replace(code, "db.Query", "db.Exec", 1)
	if p := ask(overview); strings.Contains(p, "SQL from outside.") {
		t.Error("the code has changed: the guide may say it again")
	}
}

func TestAnUpdateIsToldWhatWasDismissed(t *testing.T) {
	r := &scripted{text: "Now.\n" + hintsMark + "[]"}
	s, set := reviewed(t, r, delta, bigChange())
	code := handler
	withCode(s, &code)
	if err := s.Finish(t.Context(), Hint{ID: "a", Path: "a.go", Line: 5, Text: "SQL from outside."}, DoneDismissed); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ask(t.Context(), Question{Kind: KindOverview}, set, func(guide.Event) {}); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(r.requests, func(q guide.Request) bool {
		return strings.Contains(q.Prompt, "Your earlier overview") && strings.Contains(q.Prompt, "- a.go:5 SQL from outside.")
	}) {
		t.Error("the update lacks the dismissed note")
	}
}
