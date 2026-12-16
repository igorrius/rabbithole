package modules

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/igorrius/rabbithole/internal/entries"
	"github.com/igorrius/rabbithole/internal/shelf"
)

// ErrNotFound means that there is no such module of the user.
var ErrNotFound = shelf.ErrNotFound

// Meta is kept next to the code of a module.
type Meta = shelf.Meta

// Own is a module added by the user.
type Own struct {
	shelf.Item
	// Module is nil if the code cannot be used; Problem says why.
	Module  *Script
	Problem string
}

// Store keeps the modules of the user for all reviews, in the application directory.
type Store struct{ *shelf.Shelf }

// reserved are kinds of entry points that no module may take.
var reserved = []string{"main", "exported", "test", "unreached"}

// NewStore returns the store in a directory, which need not exist.
func NewStore(dir string) *Store {
	return &Store{&shelf.Shelf{Dir: dir, Facts: entries.Version, Word: "module",
		Name: func(ctx context.Context, id, code string) (string, error) {
			m, err := NewScript(ctx, id, code)
			if err != nil {
				return "", err
			}
			return m.Info().Name, nil
		},
		Taken: func(id string) bool {
			return slices.Contains(reserved, id) || slices.ContainsFunc(Builtin(), func(m entries.Module) bool { return m.Info().ID == id })
		},
	}}
}

// List returns all modules of the user, also those that cannot be used.
func (s *Store) List(ctx context.Context) ([]Own, error) {
	items, err := s.Shelf.List()
	if err != nil {
		return nil, fmt.Errorf("read modules: %w", err)
	}
	var out []Own
	for _, i := range items {
		o := Own{Item: i}
		if o.Facts != entries.Version {
			o.Problem = "It was written for another version of rabbithole."
		} else if o.Module, err = NewScript(ctx, o.ID, o.Code); err != nil {
			o.Module, o.Problem = nil, err.Error()
		}
		out = append(out, o)
	}
	return out, nil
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
