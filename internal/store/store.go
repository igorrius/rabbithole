// Package store persists review comments and reviewed marks locally.
//
// M0 uses a single JSON file written atomically (temp file + rename). The API is
// storage-agnostic so it can move to SQLite later without touching callers.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid input")
)

// ReviewKey identifies one review: the refs as the user typed them.
type ReviewKey struct {
	BaseRef string `json:"baseRef"`
	HeadRef string `json:"headRef"`
}

func (k ReviewKey) id() string { return k.BaseRef + "\x00" + k.HeadRef }

const schemaVersion = 1

type data struct {
	Version  int                        `json:"version"`
	NextID   int64                      `json:"nextId"`
	Comments []Comment                  `json:"comments"`
	Reviewed map[string]map[string]bool `json:"reviewed"`         // key.id() -> hunkID -> true
	Places   map[string]json.RawMessage `json:"places,omitempty"` // key.id() -> see SetPlace
}

// Store is safe for concurrent use.
type Store struct {
	mu   sync.Mutex
	path string
	d    data
}

// Open loads (or creates) the store at path, creating parent directories.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	s := &Store{path: path, d: data{Version: schemaVersion, NextID: 1, Reviewed: map[string]map[string]bool{}, Places: map[string]json.RawMessage{}}}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("read store: %w", err)
	}
	if err := json.Unmarshal(raw, &s.d); err != nil {
		return nil, fmt.Errorf("parse store %s: %w", path, err)
	}
	if s.d.Version > schemaVersion {
		return nil, fmt.Errorf("store %s has newer schema %d", path, s.d.Version)
	}
	if s.d.Reviewed == nil {
		s.d.Reviewed = map[string]map[string]bool{}
	}
	if s.d.Places == nil {
		s.d.Places = map[string]json.RawMessage{}
	}
	if s.d.NextID < 1 {
		s.d.NextID = 1
	}
	return s, nil
}

// Close is a no-op kept for API stability; every mutation is flushed immediately.
func (s *Store) Close() error { return nil }

// save writes the data atomically. Caller holds mu.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.d, "", " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".review-*.json")
	if err != nil {
		return fmt.Errorf("write store: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close() // the write error is what matters
		os.Remove(tmp.Name())
		return fmt.Errorf("write store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("write store: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("write store: %w", err)
	}
	return nil
}
