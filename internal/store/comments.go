package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Comment kinds and sides.
var (
	Kinds = []string{"question", "remark", "blocker", "note"}
	sides = map[string]bool{"old": true, "new": true}
)

// Comment is a reviewer note anchored to a line of the diff.
type Comment struct {
	ID        int64     `json:"id"`
	Key       ReviewKey `json:"key"`
	HeadSHA   string    `json:"headSha"`
	Path      string    `json:"path"`
	Side      string    `json:"side"`
	Line      int       `json:"line"`
	HunkID    string    `json:"hunkId"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Outdated  bool      `json:"outdated"`
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

func validate(kind, body string) error {
	if !validKind(kind) {
		return fmt.Errorf("%w: kind %q (want one of %s)", ErrInvalid, kind, strings.Join(Kinds, ", "))
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("%w: empty body", ErrInvalid)
	}
	return nil
}

// AddComment validates and stores c, returning it with ID and timestamps set.
func (s *Store) AddComment(_ context.Context, c Comment) (Comment, error) {
	if err := validate(c.Kind, c.Body); err != nil {
		return Comment{}, err
	}
	if !sides[c.Side] {
		return Comment{}, fmt.Errorf("%w: side %q (want old or new)", ErrInvalid, c.Side)
	}
	if c.Path == "" || c.Line < 1 {
		return Comment{}, fmt.Errorf("%w: path and line are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	c.ID, c.CreatedAt, c.UpdatedAt, c.Outdated = s.d.NextID, now, now, false
	s.d.NextID++
	s.d.Comments = append(s.d.Comments, c)
	if err := s.save(); err != nil {
		s.d.Comments = s.d.Comments[:len(s.d.Comments)-1]
		return Comment{}, err
	}
	return c, nil
}

// UpdateComment changes kind and body of an existing comment.
func (s *Store) UpdateComment(_ context.Context, id int64, kind, body string) (Comment, error) {
	if err := validate(kind, body); err != nil {
		return Comment{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Comments {
		if s.d.Comments[i].ID == id {
			prev := s.d.Comments[i]
			s.d.Comments[i].Kind, s.d.Comments[i].Body, s.d.Comments[i].UpdatedAt = kind, body, time.Now().UTC()
			if err := s.save(); err != nil {
				s.d.Comments[i] = prev
				return Comment{}, err
			}
			return s.d.Comments[i], nil
		}
	}
	return Comment{}, fmt.Errorf("comment %d: %w", id, ErrNotFound)
}

// DeleteComment removes a comment.
func (s *Store) DeleteComment(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Comments {
		if s.d.Comments[i].ID == id {
			prev := append([]Comment(nil), s.d.Comments...)
			s.d.Comments = append(s.d.Comments[:i], s.d.Comments[i+1:]...)
			if err := s.save(); err != nil {
				s.d.Comments = prev
				return err
			}
			return nil
		}
	}
	return fmt.Errorf("comment %d: %w", id, ErrNotFound)
}

// ListComments returns comments of key ordered by path, line, id; Outdated is set
// for comments made on a head other than currentHead.
func (s *Store) ListComments(_ context.Context, key ReviewKey, currentHead string) ([]Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Comment{}
	for _, c := range s.d.Comments {
		if c.Key == key {
			c.Outdated = c.HeadSHA != currentHead
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.ID < b.ID
	})
	return out, nil
}
