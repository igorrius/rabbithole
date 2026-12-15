package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SetTask keeps what the change was supposed to do, as the reviewer pasted it.
func (s *Store) SetTask(ctx context.Context, key ReviewKey, text string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO tasks (base_ref, head_ref, text) VALUES (?, ?, ?)`, key.BaseRef, key.HeadRef, text); err != nil {
		return fmt.Errorf("save task: %w", err)
	}
	return nil
}

// Task returns the task of a review, or "".
func (s *Store) Task(ctx context.Context, key ReviewKey) (string, error) {
	var text string
	err := s.db.QueryRowContext(ctx, `SELECT text FROM tasks WHERE base_ref = ? AND head_ref = ?`, key.BaseRef, key.HeadRef).Scan(&text)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read task: %w", err)
	}
	return text, nil
}
