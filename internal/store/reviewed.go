package store

import "context"

// SetReviewed marks or unmarks a hunk as reviewed. Idempotent.
func (s *Store) SetReviewed(_ context.Context, key ReviewKey, hunkID string, reviewed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.d.Reviewed[key.id()]
	if reviewed {
		if m == nil {
			m = map[string]bool{}
			s.d.Reviewed[key.id()] = m
		}
		if m[hunkID] {
			return nil
		}
		m[hunkID] = true
		if err := s.save(); err != nil {
			delete(m, hunkID)
			return err
		}
		return nil
	}
	if !m[hunkID] {
		return nil
	}
	delete(m, hunkID)
	if err := s.save(); err != nil {
		m[hunkID] = true
		return err
	}
	return nil
}

// Reviewed returns the set of reviewed hunk IDs for key.
func (s *Store) Reviewed(_ context.Context, key ReviewKey) (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for k := range s.d.Reviewed[key.id()] {
		out[k] = true
	}
	return out, nil
}
