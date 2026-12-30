package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOutputs(t *testing.T) {
	s, _ := open(t)
	id, err := s.SaveOutput(ctx, "callers", "текст")
	if err != nil || !strings.HasPrefix(id, "o_") {
		t.Fatalf("%q, %v", id, err)
	}
	if o, err := s.Output(ctx, id); err != nil || o != (Output{ID: id, Tool: "callers", Text: "текст"}) {
		t.Errorf("%+v, %v", o, err)
	}
	for _, id := range []string{"o_nope", "", "' OR 1=1"} {
		if _, err := s.Output(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestOutputsAreSwept(t *testing.T) {
	s, _ := open(t)
	old, err := s.SaveOutput(ctx, "x", "old text")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE outputs SET created_at = ?`, time.Now().Add(-8*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	a, _ := s.SaveOutput(ctx, "x", strings.Repeat("a", 600))
	b, _ := s.SaveOutput(ctx, "x", strings.Repeat("b", 600))
	if err := s.SaveAnswer(ctx, "fresh", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.Sweep(ctx, 7*24*time.Hour, 1000, time.Hour); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{old: false, a: false, b: true} {
		if _, err := s.Output(ctx, id); (err == nil) != want {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := s.Answer(ctx, "fresh"); err != nil {
		t.Error("a fresh answer was deleted")
	}
	if err := s.Sweep(ctx, time.Hour, 1000, -time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Answer(ctx, "fresh"); err == nil {
		t.Error("an old answer stays forever")
	}
}

// Databases of version 0.7 get the new tables without losing anything.
func TestUpdateFromFirstSchema(t *testing.T) {
	db := t.TempDir() + "/review.db"
	all := migrations
	migrations = all[:1]
	s, _ := mustOpen(t, db, "")
	if _, err := s.db.ExecContext(ctx, `INSERT INTO comments VALUES (1, ?, ?, 'h1', 'a.go', 'old', 3, '', 'remark', 'x', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z')`, key1.BaseRef, key1.HeadRef); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings VALUES (?, ?, 'claude', 'opus', 'uk', 'en')`, key1.BaseRef, key1.HeadRef); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	migrations = all
	s, _ = mustOpen(t, db, "")
	if l, _ := s.ListComments(ctx, key1, ""); len(l) != 1 || l[0].Line != 3 || l[0].BaseSHA != "" {
		t.Errorf("comments: %+v", l)
	}
	if got, err := s.Settings(ctx, key1); err != nil || got != (Settings{Provider: "claude", Model: "opus", ExplainLanguage: "uk", ReportLanguage: "en"}) {
		t.Errorf("settings: %+v, %v", got, err)
	}
	if _, err := s.SaveOutput(ctx, "x", "y"); err != nil {
		t.Error(err)
	}
}
