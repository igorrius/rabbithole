package appdir

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDirOverride(t *testing.T) {
	want := filepath.Join(t.TempDir(), "home")
	t.Setenv("RABBITHOLE_HOME", want)
	got, err := Dir()
	if err != nil || got != want {
		t.Fatalf("Dir() = %q, %v", got, err)
	}
	fi, err := os.Stat(got)
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700) {
		t.Errorf("directory: %v, %v", fi, err)
	}
}

func TestDirDefault(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG is for Linux")
	}
	cfg := t.TempDir()
	t.Setenv("RABBITHOLE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", cfg)
	if got, err := Dir(); err != nil || got != filepath.Join(cfg, "rabbithole") {
		t.Errorf("Dir() = %q, %v", got, err)
	}
}

func TestReviewAndCacheDir(t *testing.T) {
	t.Setenv("RABBITHOLE_HOME", filepath.Join(t.TempDir(), "h"))
	t.Setenv("XDG_CACHE_HOME", "/cache")
	review, err := ReviewDir("/home/x/repo")
	if err != nil {
		t.Fatal(err)
	}
	cache, err := CacheDir("/home/x/repo")
	if err != nil {
		t.Fatal(err)
	}
	// The ID is how existing reviews are found: it must never change.
	const id = "32f42ee62410"
	if filepath.Base(review) != id || filepath.Base(filepath.Dir(review)) != "reviews" || cache != filepath.Join("/cache", "rabbithole", id) {
		t.Errorf("review %q, cache %q", review, cache)
	}
}
