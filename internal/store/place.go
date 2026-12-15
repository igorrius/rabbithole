package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// SetPlace remembers where the reviewer is: open files, cursor and the like.
// The content belongs to the UI; the store only requires valid JSON.
func (s *Store) SetPlace(_ context.Context, key ReviewKey, place json.RawMessage) error {
	if !json.Valid(place) {
		return fmt.Errorf("%w: place is not JSON", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, had := s.d.Places[key.id()]
	s.d.Places[key.id()] = place
	if err := s.save(); err != nil {
		if delete(s.d.Places, key.id()); had {
			s.d.Places[key.id()] = prev
		}
		return err
	}
	return nil
}

// Place returns what SetPlace stored for key, or nil.
func (s *Store) Place(_ context.Context, key ReviewKey) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Places[key.id()], nil
}
