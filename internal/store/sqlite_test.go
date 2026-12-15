package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const legacyReview = `{
 "version": 1, "nextId": 8,
 "comments": [
  {"id": 3, "key": {"baseRef": "main", "headRef": "feat"}, "headSha": "aaa", "path": "a.go", "side": "new", "line": 4, "hunkId": "h", "kind": "question", "body": "чому?", "createdAt": "2026-12-14T10:00:00Z", "updatedAt": "2026-12-14T11:00:00.5Z"},
  {"id": 7, "key": {"baseRef": "main", "headRef": "other"}, "headSha": "bbb", "path": "b.go", "side": "old", "line": 1, "hunkId": "", "kind": "note", "body": "x", "createdAt": "2026-12-14T10:00:00Z", "updatedAt": "2026-12-14T10:00:00Z"}
 ],
 "reviewed": {"main\u0000feat": {"h1": true, "h2": true}, "main\u0000other": {"h3": true}},
 "places": {"main\u0000feat": {"tabs": ["a.go"]}}
}`

func legacyFile(t *testing.T, content string) (db, legacy string) {
	t.Helper()
	legacy = filepath.Join(t.TempDir(), "review.json")
	if err := os.WriteFile(legacy, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(t.TempDir(), "reviews", "x", "review.db"), legacy
}

func mustOpen(t *testing.T, db, legacy string) (*Store, []string) {
	t.Helper()
	s, warnings, err := Open(db, legacy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, warnings
}

func TestImportsLegacyOnce(t *testing.T) {
	db, legacy := legacyFile(t, legacyReview)
	s, warnings := mustOpen(t, db, legacy)
	if len(warnings) != 0 {
		t.Errorf("warnings: %q", warnings)
	}
	list, err := s.ListComments(ctx, key1, "aaa")
	if err != nil || len(list) != 1 {
		t.Fatalf("comments = %+v, %v", list, err)
	}
	c := list[0]
	want := time.Date(2026, 12, 14, 11, 0, 0, 5e8, time.UTC)
	if c.ID != 3 || c.Body != "чому?" || !c.UpdatedAt.Equal(want) || c.Key != key1 || c.Outdated {
		t.Errorf("comment = %+v", c)
	}
	if m, _ := s.Reviewed(ctx, key1); len(m) != 2 || !m["h1"] {
		t.Errorf("reviewed = %v", m)
	}
	if p, _ := s.Place(ctx, key1); !strings.Contains(string(p), "a.go") {
		t.Errorf("place = %s", p)
	}
	added, err := s.AddComment(ctx, sample())
	if err != nil || added.ID <= 7 {
		t.Errorf("new ID %d must not repeat an old one, %v", added.ID, err)
	}
	if err := s.DeleteComment(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	again, _ := mustOpen(t, db, legacy)
	if list, _ := again.ListComments(ctx, key1, "aaa"); len(list) != 1 || list[0].ID != added.ID {
		t.Errorf("a deleted comment came back: %+v", list)
	}
	if b, err := os.ReadFile(legacy); err != nil || string(b) != legacyReview {
		t.Errorf("the old file was changed: %v", err)
	}
}

func TestCorruptLegacyIsReported(t *testing.T) {
	for name, content := range map[string]string{"broken": `{"version":`, "newer": `{"version": 9}`} {
		t.Run(name, func(t *testing.T) {
			db, legacy := legacyFile(t, content)
			s, warnings := mustOpen(t, db, legacy)
			if len(warnings) != 1 || !strings.Contains(warnings[0], legacy) {
				t.Errorf("warnings: %q", warnings)
			}
			if _, err := s.AddComment(ctx, sample()); err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(legacy); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestRepairedLegacyIsImportedLater(t *testing.T) {
	db, legacy := legacyFile(t, `{"version":`)
	s, _ := mustOpen(t, db, legacy)
	own, err := s.AddComment(ctx, sample()) // takes an ID that the old file uses too
	for err == nil && own.ID < 3 {
		own, err = s.AddComment(ctx, sample())
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if s, warnings := mustOpen(t, db, legacy); len(warnings) != 1 {
		t.Errorf("the second run must warn too: %q", warnings)
	} else {
		_ = s.Close()
	}
	if err := os.WriteFile(legacy, []byte(legacyReview), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, warnings := mustOpen(t, db, legacy)
		list, err := s.ListComments(ctx, key1, "aaa")
		if err != nil || len(list) != 4 || len(warnings) != 0 {
			t.Errorf("%d comments, warnings %q, %v", len(list), warnings, err)
		}
		_ = s.Close()
	}
}

func TestUnreadableLegacyStopsTheStart(t *testing.T) {
	db, _ := legacyFile(t, "")
	dir := t.TempDir() // reading a directory fails like a file without permissions, also for root
	if _, _, err := Open(db, dir); err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("err = %v", err)
	}
	_, legacy := legacyFile(t, legacyReview)
	s, _ := mustOpen(t, db, legacy)
	if list, _ := s.ListComments(ctx, key1, "aaa"); len(list) != 1 {
		t.Errorf("comments were lost: %+v", list)
	}
}

func TestDuplicateLegacyIDs(t *testing.T) {
	db, legacy := legacyFile(t, strings.Replace(legacyReview, `"id": 7`, `"id": 3`, 1))
	s, _ := mustOpen(t, db, legacy)
	a, _ := s.ListComments(ctx, key1, "")
	b, _ := s.ListComments(ctx, key2, "")
	if len(a) != 1 || len(b) != 1 || a[0].ID == b[0].ID {
		t.Errorf("%+v %+v", a, b)
	}
}

func TestDamagedDatabaseIsExplained(t *testing.T) {
	db := filepath.Join(t.TempDir(), "review.db")
	if err := os.WriteFile(db, []byte(strings.Repeat("not a database ", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(db, ""); err == nil || !strings.Contains(err.Error(), "move it away") {
		t.Errorf("err = %v", err)
	}
}

func TestConcurrentOpenImportsOnce(t *testing.T) {
	db, legacy := legacyFile(t, legacyReview)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			s, _, err := Open(db, legacy)
			if err != nil {
				t.Error(err)
				return
			}
			_ = s.Close()
		})
	}
	wg.Wait()
	s, _ := mustOpen(t, db, legacy)
	if list, _ := s.ListComments(ctx, key1, "aaa"); len(list) != 1 {
		t.Errorf("comments = %+v", list)
	}
}

// Two windows on the same repository used to overwrite each other's comments.
func TestTwoStoresSeeEachOther(t *testing.T) {
	db := filepath.Join(t.TempDir(), "review.db")
	a, _ := mustOpen(t, db, "")
	b, _ := mustOpen(t, db, "")
	var wg sync.WaitGroup
	for i, s := range []*Store{a, b, a, b} {
		wg.Go(func() {
			for j := range 10 {
				c := sample()
				c.Body = fmt.Sprintf("%d-%d", i, j)
				if _, err := s.AddComment(ctx, c); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	for _, s := range []*Store{a, b} {
		if list, err := s.ListComments(ctx, key1, "aaa"); err != nil || len(list) != 40 {
			t.Errorf("%d comments, %v", len(list), err)
		}
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	db := filepath.Join(t.TempDir(), "review.db")
	s, _ := mustOpen(t, db, "")
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(db, ""); err == nil || !strings.Contains(err.Error(), "newer rabbithole") {
		t.Errorf("err = %v", err)
	}
}

func TestSettingsPerReview(t *testing.T) {
	s, path := open(t)
	if got, err := s.Settings(ctx, key1); err != nil || got != (Settings{}) {
		t.Errorf("nothing saved yet: %+v, %v", got, err)
	}
	want := Settings{Provider: "claude", Model: "opus", FastProvider: "openrouter", FastModel: "haiku", ExplainLanguage: "uk"}
	for _, v := range []Settings{{Model: "x"}, want} {
		if err := s.SetSettings(ctx, key1, v); err != nil {
			t.Fatal(err)
		}
	}
	again, _ := mustOpen(t, path, "")
	if got, _ := again.Settings(ctx, key1); got != want {
		t.Errorf("got %+v", got)
	}
	if got, _ := again.Settings(ctx, key2); got != (Settings{}) {
		t.Errorf("another review got %+v", got)
	}
}

func TestPathWithSpecialCharacters(t *testing.T) {
	db := filepath.Join(t.TempDir(), "за?mode=memory&x #1%20", "review.db")
	s, _ := mustOpen(t, db, "")
	if err := s.SetPlace(ctx, key1, json.RawMessage(`1`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(db); err != nil {
		t.Errorf("the database is somewhere else: %v", err)
	}
}

// Until version 8 of the schema Claude was the only provider, and a review could have a model of its own without naming it.
func TestModelsGetTheirProvider(t *testing.T) {
	db := t.TempDir() + "/review.db"
	all := migrations
	defer func() { migrations = all }()
	migrations = all[:8]
	s, _ := mustOpen(t, db, "")
	with, without := Settings{FastModel: "haiku"}, Settings{ExplainLanguage: "uk"}
	for key, v := range map[ReviewKey]Settings{key1: with, key2: without} {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO settings (base_ref, head_ref, provider, model, fast_model, explain_language, report_language) VALUES (?, ?, '', '', ?, ?, '')`,
			key.BaseRef, key.HeadRef, v.FastModel, v.ExplainLanguage); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()
	migrations = all
	s, _ = mustOpen(t, db, "")
	with.Provider = "claude"
	for key, want := range map[ReviewKey]Settings{key1: with, key2: without} {
		if got, err := s.Settings(ctx, key); got != want || err != nil {
			t.Errorf("%+v, %v; want %+v", got, err, want)
		}
	}
}
