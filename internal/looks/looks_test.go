package looks

import (
	"errors"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	ok := Look{ID: "a1", Name: "Idempotent", Text: "Every consumer is idempotent.", Own: true}
	if err := Validate([]Look{ok, {ID: "a2", Name: "B", Text: "C", Own: true}}); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(*Look){
		"no name": func(l *Look) { l.Name = " " }, "no text": func(l *Look) { l.Text = "" }, "long name": func(l *Look) { l.Name = strings.Repeat("я", 61) },
		"two lines": func(l *Look) { l.Name = "a\nb" }, "long text": func(l *Look) { l.Text = strings.Repeat("x", 4001) }, "built in": func(l *Look) { l.ID = "security" }, "no id": func(l *Look) { l.ID = "" },
	} {
		l := ok
		change(&l)
		if err := Validate([]Look{l}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := Validate([]Look{ok, ok}); err == nil {
		t.Error("the same id twice")
	}
}

func TestKeyFollowsTheTextOfOwnLooks(t *testing.T) {
	a := Look{ID: "x", Name: "X", Text: "one", Own: true}
	b := a
	b.Name = "Renamed"
	c := a
	c.Text = "two"
	if a.Key() != b.Key() || a.Key() == c.Key() {
		t.Error(a.Key(), b.Key(), c.Key())
	}
	if k := Builtin()[0].Key(); k != "look:security" {
		t.Error(k)
	}
}
