// Package appdir knows where rabbithole keeps its files.
package appdir

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// Dir is the directory for settings and reviews, created on demand:
// $RABBITHOLE_HOME, or rabbithole in the user's configuration directory.
func Dir() (string, error) {
	dir := os.Getenv("RABBITHOLE_HOME")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("config dir: %w", err)
		}
		dir = filepath.Join(base, "rabbithole")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("config dir: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("config dir: %w", err)
	}
	return dir, nil
}

// ReviewDir holds the review database of one repository.
func ReviewDir(repoRoot string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "reviews", repoID(repoRoot)), nil
}

// CacheDir is for files of one repository that can be deleted at any time.
// Versions up to 0.6 also kept reviews there.
func CacheDir(repoRoot string) (string, error) {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		d, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("cache dir: %w", err)
		}
		base = d
	}
	return filepath.Join(base, "rabbithole", repoID(repoRoot)), nil
}

func repoID(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])[:12]
}
