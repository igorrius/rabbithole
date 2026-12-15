package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// SetThread keeps a conversation with the guide. What is in it is up to the UI.
func (s *Store) SetThread(ctx context.Context, key ReviewKey, id string, thread json.RawMessage) error {
	if id == "" || !json.Valid(thread) {
		return fmt.Errorf("%w: a thread needs an ID and JSON", ErrInvalid)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO threads (base_ref, head_ref, id, thread) VALUES (?, ?, ?, ?)`, key.BaseRef, key.HeadRef, id, string(thread)); err != nil {
		return fmt.Errorf("save thread: %w", err)
	}
	return nil
}

// Threads returns all conversations of a review, ordered by ID.
func (s *Store) Threads(ctx context.Context, key ReviewKey) ([]json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT thread FROM threads WHERE base_ref = ? AND head_ref = ? ORDER BY id`, key.BaseRef, key.HeadRef)
	if err != nil {
		return nil, fmt.Errorf("read threads: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []json.RawMessage{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("read threads: %w", err)
		}
		out = append(out, json.RawMessage(t))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read threads: %w", err)
	}
	return out, nil
}

// DeleteThread forgets a conversation; a missing one is not an error.
func (s *Store) DeleteThread(ctx context.Context, key ReviewKey, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM threads WHERE base_ref = ? AND head_ref = ? AND id = ?`, key.BaseRef, key.HeadRef, id); err != nil {
		return fmt.Errorf("delete thread: %w", err)
	}
	return nil
}
