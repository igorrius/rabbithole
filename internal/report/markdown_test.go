package report

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/gitx"
	"github.com/igorrius/rabbithole/internal/store"
)

var update = flag.Bool("update", false, "rewrite golden files")

var res = gitx.Resolved{
	BaseRef: "origin/main", HeadRef: "feature/ORD-123",
	BaseSHA:      "1111111111111111111111111111111111111111",
	MergeBaseSHA: "2222222222222222222222222222222222222222",
	HeadSHA:      "3333333333333333333333333333333333333333",
}

func TestMarkdownGolden(t *testing.T) {
	comments := []store.Comment{
		{Path: "svc/create.go", Line: 13, Kind: "blocker", Body: "No upper bound check on Qty."},
		{Path: "svc/create.go", Line: 20, Kind: "question", Body: "Why not reuse pkg/orders.Validate?"},
		{Path: "repo/save.go", Line: 7, Kind: "remark", Body: "Retry has no backoff.\nUnder load this storms the DB.", Outdated: true},
		{Path: "repo/save.go", Line: 30, Kind: "note", Body: "Nice test."},
		{Path: "a.go", Line: 1, Kind: "blocker", Body: "Panics on nil ctx."},
	}
	got := Markdown(res, comments)
	golden := filepath.Join("testdata", "report.golden.md")
	if *update {
		if err := errors.Join(os.MkdirAll("testdata", 0o755), os.WriteFile(golden, []byte(got), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("mismatch:\n--- got\n%s\n--- want\n%s", got, want)
	}
}

func TestMarkdownEmpty(t *testing.T) {
	got := Markdown(res, nil)
	if !strings.HasPrefix(got, "# Review: feature/ORD-123 → origin/main\n") || !strings.Contains(got, "_No comments._") {
		t.Fatalf("got:\n%s", got)
	}
}
