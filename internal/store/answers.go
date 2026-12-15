package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SaveAnswer caches an answer of the guide. The key says everything the answer depends on.
func (s *Store) SaveAnswer(ctx context.Context, key, answer string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO answers (key, created_at, answer) VALUES (?, ?, ?)`, key, time.Now().Unix(), answer); err != nil {
		return fmt.Errorf("save answer: %w", err)
	}
	return nil
}

// Answer returns a cached answer, or ErrNotFound.
func (s *Store) Answer(ctx context.Context, key string) (string, error) {
	var answer string
	err := s.db.QueryRowContext(ctx, `SELECT answer FROM answers WHERE key = ?`, key).Scan(&answer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read answer: %w", err)
	}
	return answer, nil
}

// DeleteAnswer forgets an answer, so that the question is asked again.
func (s *Store) DeleteAnswer(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM answers WHERE key = ?`, key); err != nil {
		return fmt.Errorf("delete answer: %w", err)
	}
	return nil
}
