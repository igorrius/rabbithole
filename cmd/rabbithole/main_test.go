package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStorePathUsesXDGCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/tmp/cachehome")
	p, err := storePath("/home/u/work/repo")
	if err != nil {
		t.Fatal(err)
	}
	dir, file := filepath.Split(p)
	if !strings.HasPrefix(dir, "/tmp/cachehome/rabbithole/") || file != "review.json" {
		t.Fatalf("got %s", p)
	}
	id := filepath.Base(filepath.Dir(p))
	if len(id) != 12 {
		t.Fatalf("repo id %q", id)
	}
	q, _ := storePath("/home/u/work/other")
	if p == q {
		t.Fatal("different repos share a store")
	}
}
