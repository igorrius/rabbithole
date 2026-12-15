package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// SetPlace remembers where the reviewer is: open files, cursor and the like.
// The content belongs to the UI; the store only requires valid JSON.
func (s *Store) SetPlace(ctx context.Context, key ReviewKey, place json.RawMessage) error {
	if !json.Valid(place) {
		return fmt.Errorf("%w: place is not JSON", ErrInvalid)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO places (base_ref, head_ref, place) VALUES (?, ?, ?)`, key.BaseRef, key.HeadRef, string(place)); err != nil {
		return fmt.Errorf("save place: %w", err)
	}
	return nil
}

// Place returns what SetPlace stored for key, or nil.
func (s *Store) Place(ctx context.Context, key ReviewKey) (json.RawMessage, error) {
	var place string
	err := s.db.QueryRowContext(ctx, `SELECT place FROM places WHERE base_ref = ? AND head_ref = ?`, key.BaseRef, key.HeadRef).Scan(&place)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read place: %w", err)
	}
	return json.RawMessage(place), nil
}
