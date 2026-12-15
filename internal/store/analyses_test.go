package store

import (
	"bytes"
	"testing"
	"time"
)

func TestAnalyses(t *testing.T) {
	path := t.TempDir() + "/review.db"
	s, _ := mustOpen(t, path, "")
	if _, ok, err := s.Analysis(ctx, "k"); ok || err != nil {
		t.Fatalf("empty database: %v, %v", ok, err)
	}
	for _, data := range []string{"one", "two\x00"} { // the second replaces the first
		if err := s.SaveAnalysis(ctx, "k", []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()
	s, _ = mustOpen(t, path, "")
	if got, ok, err := s.Analysis(ctx, "k"); err != nil || !ok || string(got) != "two\x00" {
		t.Errorf("after reopening: %q, %v", got, err)
	}
}

func TestAnalysesLimits(t *testing.T) {
	s, _ := mustOpen(t, t.TempDir()+"/review.db", "")
	save := func(key string, size int) {
		t.Helper()
		if err := s.SaveAnalysis(ctx, key, bytes.Repeat([]byte("x"), size)); err != nil {
			t.Fatal(err)
		}
	}
	age := func(key string, d time.Duration) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, `UPDATE analyses SET used_at = ? WHERE key = ?`, time.Now().Add(-d).UnixMilli(), key); err != nil {
			t.Fatal(err)
		}
	}
	want := func(key string, kept bool) {
		t.Helper()
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM analyses WHERE key = ?`, key).Scan(&n); err != nil || (n == 1) != kept {
			t.Errorf("%s: %d rows, %v; want kept=%v", key, n, err, kept)
		}
	}
	defer func(n int64) { analysesMax = n }(analysesMax)
	analysesMax = 1000

	save("expired", 1)
	age("expired", analysisTTL+time.Hour)
	save("used", 400)
	age("used", 3*time.Hour)
	save("idle", 400)
	age("idle", 2*time.Hour)
	if _, ok, err := s.Analysis(ctx, "used"); err != nil || !ok { // now the idle one goes first
		t.Fatal(err)
	}
	save("new", 400)
	want("expired", false)
	want("idle", false)
	want("used", true)
	want("new", true)

	save("huge", 1001) // would push out everything else and still not fit
	want("huge", false)
	want("used", true)
	want("new", true)
}
