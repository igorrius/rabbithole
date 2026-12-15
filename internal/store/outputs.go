package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Output is a tool result that was too large to be sent whole to the model.
type Output struct {
	ID   string
	Tool string
	Text string
}

// SaveOutput keeps a result and returns a handle to it.
func (s *Store) SaveOutput(ctx context.Context, tool, text string) (string, error) {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("save output: %w", err)
	}
	id := "o_" + hex.EncodeToString(b)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO outputs (id, tool, created_at, bytes, text) VALUES (?, ?, ?, ?, ?)`, id, tool, time.Now().Unix(), len(text), text); err != nil {
		return "", fmt.Errorf("save output: %w", err)
	}
	return id, nil
}

// Output returns a kept result; one that expired is ErrNotFound.
func (s *Store) Output(ctx context.Context, id string) (Output, error) {
	o := Output{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT tool, text FROM outputs WHERE id = ?`, id).Scan(&o.Tool, &o.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Output{}, fmt.Errorf("output %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return Output{}, fmt.Errorf("read output: %w", err)
	}
	return o, nil
}

// Sweep deletes outputs older than outputTTL, the oldest ones beyond maxBytes in
// total, and answers nobody can need any more.
func (s *Store) Sweep(ctx context.Context, outputTTL time.Duration, maxBytes int64, answerTTL time.Duration) error {
	now := time.Now()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM outputs WHERE created_at < ?`, now.Add(-outputTTL).Unix()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM outputs WHERE n IN (
			SELECT n FROM (SELECT n, sum(bytes) OVER (ORDER BY n DESC) AS total FROM outputs) WHERE total > ?)`, maxBytes); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM answers WHERE created_at < ?`, now.Add(-answerTTL).Unix())
		return err
	})
	if err != nil {
		return fmt.Errorf("clean up: %w", err)
	}
	return nil
}
