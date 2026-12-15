package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func bigText() string {
	var b strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
		if i == 150 {
			b.WriteString("func handleAddComment(w http.ResponseWriter) // сюди пишемо \"коментар\"\n")
		}
	}
	return b.String()
}

func TestOutputs(t *testing.T) {
	s, _ := open(t)
	id, err := s.SaveOutput(ctx, "callers", bigText())
	if err != nil || !strings.HasPrefix(id, "o_") {
		t.Fatalf("%q, %v", id, err)
	}
	o, err := s.Output(ctx, id)
	if err != nil || o.Tool != "callers" || o.Text != bigText() {
		t.Errorf("tool %q, %d bytes, %v", o.Tool, len(o.Text), err)
	}
	for _, q := range []string{"AddComment", "handleaddcomment", "коментар", `"`, `(w http`, "Nope OR line", `* NEAR( "`, "ad"} {
		hits, err := s.SearchOutputs(ctx, id, q, 5)
		if err != nil {
			t.Errorf("%q: %v", q, err)
		}
		want := !strings.Contains(q, "Nope") && !strings.Contains(q, "NEAR")
		if want != (len(hits) > 0 && hits[0].Line == 151) {
			t.Errorf("%q: %+v", q, hits)
		}
	}
	if hits, _ := s.SearchOutputs(ctx, "", "AddComment", 5); len(hits) != 1 || hits[0].ID != id || !strings.Contains(hits[0].Text, "handleAddComment") {
		t.Errorf("search in all: %+v", hits)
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
	if err := s.SweepOutputs(ctx, 7*24*time.Hour, 1000); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{old: false, a: false, b: true} {
		if _, err := s.Output(ctx, id); (err == nil) != want {
			t.Errorf("%s: %v", id, err)
		}
	}
	if hits, err := s.SearchOutputs(ctx, "", "old text", 5); err != nil || len(hits) != 0 {
		t.Errorf("a swept output is still found: %+v, %v", hits, err)
	}
}

// Databases of version 0.7 get the new tables without losing anything.
func TestUpdateFromFirstSchema(t *testing.T) {
	db := t.TempDir() + "/review.db"
	all := migrations
	migrations = all[:1]
	s, _ := mustOpen(t, db, "")
	if _, err := s.AddComment(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings VALUES (?, ?, 'claude', 'opus', 'uk', 'en')`, key1.BaseRef, key1.HeadRef); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	migrations = all
	s, _ = mustOpen(t, db, "")
	if l, _ := s.ListComments(ctx, key1, ""); len(l) != 1 {
		t.Errorf("comments: %+v", l)
	}
	if got, err := s.Settings(ctx, key1); err != nil || got != (Settings{Provider: "claude", Model: "opus", ExplainLanguage: "uk", ReportLanguage: "en"}) {
		t.Errorf("settings: %+v, %v", got, err)
	}
	if _, err := s.SaveOutput(ctx, "x", "y"); err != nil {
		t.Error(err)
	}
}
