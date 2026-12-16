package modules

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igorrius/rabbithole/internal/entries"
)

const (
	codeFile     = "module.js"
	previousFile = "previous.js"
	metaFile     = "module.json"
)

// ErrNotFound means that there is no such module of the user.
var ErrNotFound = errors.New("no such module")

// Meta is kept next to the code of a module.
type Meta struct {
	Facts     int       `json:"facts"` // version of the facts it was written for
	Version   int       `json:"version"`
	By        string    `json:"by"` // "you" for a file, or the provider that has written it
	ChangedAt time.Time `json:"changedAt"`
}

// Own is a module added by the user.
type Own struct {
	ID string
	Meta
	Code     string
	Previous bool // there is an earlier version to go back to
	// Module is nil if the code cannot be used; Problem says why.
	Module  *Script
	Problem string
}

// Store keeps the modules of the user for all reviews, in the application directory.
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore returns the store in a directory, which need not exist.
func NewStore(dir string) *Store { return &Store{dir: dir} }

// reserved are kinds of entry points that no module may take.
var reserved = []string{"main", "exported", "test", "unreached"}

func taken(dir, id string) bool {
	if slices.Contains(reserved, id) || slices.ContainsFunc(Builtin(), func(m entries.Module) bool { return m.Info().ID == id }) {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, id))
	return err == nil
}

// List returns all modules of the user, also those that cannot be used.
func (s *Store) List(ctx context.Context) ([]Own, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dirs, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read modules: %w", err)
	}
	var out []Own
	for _, d := range dirs {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		o, err := s.read(d.Name())
		if err != nil {
			continue // half deleted, or not ours
		}
		switch {
		case o.Facts != entries.Version:
			o.Problem = "It was written for another version of rabbithole."
		default:
			if o.Module, err = NewScript(ctx, o.ID, o.Code); err != nil {
				o.Module, o.Problem = nil, err.Error()
			}
		}
		out = append(out, o)
	}
	return out, nil
}

func (s *Store) read(id string) (Own, error) {
	o := Own{ID: id}
	code, err := os.ReadFile(filepath.Join(s.dir, id, codeFile))
	if err != nil {
		return o, err
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, id, metaFile))
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(raw, &o.Meta); err != nil {
		return o, err
	}
	o.Code = string(code)
	_, err = os.Stat(filepath.Join(s.dir, id, previousFile))
	o.Previous = err == nil
	return o, nil
}

// Add checks and keeps a new module and returns its ID.
func (s *Store) Add(ctx context.Context, code, by string) (string, error) {
	m, err := NewScript(ctx, "new", code)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := idFor(m.Info().Name, func(id string) bool { return taken(s.dir, id) })
	return id, s.write(id, code, nil, Meta{Facts: entries.Version, Version: 1, By: by, ChangedAt: time.Now().UTC()})
}

// Change replaces the code of a module; the old one can be brought back.
func (s *Store) Change(ctx context.Context, id, code, by string) error {
	if _, err := NewScript(ctx, id, code); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.own(id)
	if err != nil {
		return err
	}
	return s.write(id, code, &old.Code, Meta{Facts: entries.Version, Version: old.Version + 1, By: by, ChangedAt: time.Now().UTC()})
}

// Restore swaps the current and the previous version.
func (s *Store) Restore(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.own(id)
	if err != nil {
		return err
	}
	code, err := os.ReadFile(filepath.Join(s.dir, id, previousFile))
	if err != nil {
		return ErrNotFound
	}
	if _, err := NewScript(ctx, id, string(code)); err != nil {
		return err
	}
	return s.write(id, string(code), &old.Code, Meta{Facts: entries.Version, Version: old.Version + 1, By: old.By, ChangedAt: time.Now().UTC()})
}

// Delete removes a module of the user for good.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.own(id); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(s.dir, id)); err != nil {
		return fmt.Errorf("delete module: %w", err)
	}
	return nil
}

func (s *Store) own(id string) (Own, error) {
	if !idPattern.MatchString(id) {
		return Own{}, ErrNotFound
	}
	o, err := s.read(id)
	if err != nil {
		return Own{}, ErrNotFound
	}
	return o, nil
}

func (s *Store) write(id, code string, previous *string, m Meta) error {
	dir := filepath.Join(s.dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save module: %w", err)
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
			return fmt.Errorf("save module: %w", err)
		}
	}
	return nil
}

// Usable returns the built-in modules and those of the user that can run.
func Usable(own []Own) []entries.Module {
	all := Builtin()
	for _, o := range own {
		if o.Module != nil {
			all = append(all, o.Module)
		}
	}
	return all
}

//go:embed example.js
var example string

//go:embed guide.md
var guide string

// Guide tells how to write a module, with the example.
func Guide() string { return guide + "\nA complete module:\n```js\n" + Example + "```\n" }

// Example is the module for sarama in JavaScript: what a module looks like.
var Example = strings.TrimSpace(example) + "\n"
