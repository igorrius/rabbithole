// Package shelf keeps small programs of the user, each with its previous version,
// in directories of the application. What they do is the business of others.
package shelf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	codeFile     = "module.js"
	previousFile = "previous.js"
	metaFile     = "module.json"
)

// ErrNotFound means that there is no such program.
var ErrNotFound = errors.New("there is no such module or rule")

// Meta is kept next to the code.
type Meta struct {
	Facts     int       `json:"facts"` // version of the facts it was written for
	Version   int       `json:"version"`
	By        string    `json:"by"` // "you" for a file, or the provider that has written it
	ChangedAt time.Time `json:"changedAt"`
}

// Item is one program.
type Item struct {
	ID string
	Meta
	Code     string
	Previous bool // there is an earlier version to go back to
}

// Shelf is a directory of programs. It need not exist.
type Shelf struct {
	Dir string
	// Facts is the version of the facts programs are written for now.
	Facts int
	// Name checks the code and returns what it calls itself.
	Name func(ctx context.Context, id, code string) (string, error)
	// Taken reports IDs that are used elsewhere; it may be nil.
	Taken func(id string) bool
	// Word is the beginning of an ID if the name gives none.
	Word string

	mu sync.Mutex
}

// List returns all programs; whether they can still run is not checked.
func (s *Shelf) List() ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dirs, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.Dir, err)
	}
	var out []Item
	for _, d := range dirs {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		if i, err := s.read(d.Name()); err == nil { // otherwise half deleted, or not ours
			out = append(out, i)
		}
	}
	return out, nil
}

func (s *Shelf) read(id string) (Item, error) {
	o := Item{ID: id}
	code, err := os.ReadFile(filepath.Join(s.Dir, id, codeFile))
	if err != nil {
		return o, err
	}
	raw, err := os.ReadFile(filepath.Join(s.Dir, id, metaFile))
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(raw, &o.Meta); err != nil {
		return o, err
	}
	o.Code = string(code)
	_, err = os.Stat(filepath.Join(s.Dir, id, previousFile))
	o.Previous = err == nil
	return o, nil
}

// Add checks and keeps a new program and returns its ID.
func (s *Shelf) Add(ctx context.Context, code, by string) (string, error) {
	name, err := s.Name(ctx, "new", code)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := idFor(name, s.Word, func(id string) bool {
		_, err := os.Stat(filepath.Join(s.Dir, id))
		return err == nil || s.Taken != nil && s.Taken(id)
	})
	return id, s.write(id, code, nil, Meta{Facts: s.Facts, Version: 1, By: by, ChangedAt: time.Now().UTC()})
}

// Change replaces the code; the old one can be brought back.
func (s *Shelf) Change(ctx context.Context, id, code, by string) error {
	if _, err := s.Name(ctx, id, code); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.item(id)
	if err != nil {
		return err
	}
	return s.write(id, code, &old.Code, Meta{Facts: s.Facts, Version: old.Version + 1, By: by, ChangedAt: time.Now().UTC()})
}

// Restore swaps the current and the previous version.
func (s *Shelf) Restore(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.item(id)
	if err != nil {
		return err
	}
	code, err := os.ReadFile(filepath.Join(s.Dir, id, previousFile))
	if err != nil {
		return ErrNotFound
	}
	if _, err := s.Name(ctx, id, string(code)); err != nil {
		return err
	}
	return s.write(id, string(code), &old.Code, Meta{Facts: s.Facts, Version: old.Version + 1, By: old.By, ChangedAt: time.Now().UTC()})
}

// Delete removes a program for good.
func (s *Shelf) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.item(id); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(s.Dir, id)); err != nil {
		return fmt.Errorf("delete %s: %w", id, err)
	}
	return nil
}

func (s *Shelf) item(id string) (Item, error) {
	if !idPattern.MatchString(id) {
		return Item{}, ErrNotFound
	}
	o, err := s.read(id)
	if err != nil {
		return Item{}, ErrNotFound
	}
	return o, nil
}

func (s *Shelf) write(id, code string, previous *string, m Meta) error {
	dir := filepath.Join(s.Dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save %s: %w", id, err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	files := map[string]string{codeFile: code, metaFile: string(raw) + "\n"}
	if previous != nil {
		files[previousFile] = *previous
	}
	for _, name := range []string{previousFile, codeFile, metaFile} {
		text, ok := files[name]
		if !ok {
			continue
		}
		tmp := filepath.Join(dir, "."+name)
		if err := errors.Join(os.WriteFile(tmp, []byte(text), 0o600), os.Rename(tmp, filepath.Join(dir, name))); err != nil {
			return fmt.Errorf("save %s: %w", id, err)
		}
	}
	return nil
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// idFor makes an ID from a name.
func idFor(name, word string, taken func(string) bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if len(base) > 30 {
		base = strings.Trim(base[:30], "-")
	}
	if !idPattern.MatchString(base) {
		base = word
	}
	id := base
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// Plain makes a text of a program fit for a line in the UI.
func Plain(s string, limit int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}
