package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Output is a tool result that was too large to be sent whole to the model.
type Output struct {
	ID   string
	Tool string
	Text string
}

// OutputHit is a line of an output that matches a search.
type OutputHit struct {
	ID   string
	Line int // 1-based
	Text string
}

// SaveOutput keeps a result and returns a handle to it. Every line is indexed
// on its own, so a hit names its place.
func (s *Store) SaveOutput(ctx context.Context, tool, text string) (string, error) {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("save output: %w", err)
	}
	id := "o_" + hex.EncodeToString(b)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO outputs (id, tool, created_at, bytes, text) VALUES (?, ?, ?, ?, ?)`, id, tool, time.Now().Unix(), len(text), text)
		if err != nil {
			return err
		}
		n, err := res.LastInsertId()
		if err != nil {
			return err
		}
		insert, err := tx.PrepareContext(ctx, `INSERT INTO outputs_fts (text, n, line) VALUES (?, ?, ?)`)
		if err != nil {
			return err
		}
		defer func() { _ = insert.Close() }()
		for i, line := range strings.Split(text, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if _, err := insert.ExecContext(ctx, line, n, i+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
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

// SearchOutputs finds lines that contain query, ignoring case, in one output or
// in all of them when id is empty.
func (s *Store) SearchOutputs(ctx context.Context, id, query string, limit int) ([]OutputHit, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// A quoted phrase has no operators. The index needs three characters.
	where, arg := `outputs_fts MATCH ?`, `"`+strings.ReplaceAll(query, `"`, `""`)+`"`
	if utf8.RuneCountInString(query) < 3 {
		where, arg = `outputs_fts.text LIKE ? ESCAPE '\'`, "%"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(query)+"%"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, f.line, f.text FROM outputs_fts f JOIN outputs o ON o.n = f.n
		WHERE `+strings.ReplaceAll(where, "outputs_fts.text", "f.text")+` AND (? = '' OR o.id = ?) ORDER BY o.n DESC, f.line LIMIT ?`, arg, id, id, limit)
	if err != nil {
		return nil, fmt.Errorf("search outputs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []OutputHit
	for rows.Next() {
		var h OutputHit
		if err := rows.Scan(&h.ID, &h.Line, &h.Text); err != nil {
			return nil, fmt.Errorf("search outputs: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SweepOutputs deletes outputs older than ttl, then the oldest ones until the
// rest fits into maxBytes.
func (s *Store) SweepOutputs(ctx context.Context, ttl time.Duration, maxBytes int64) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM outputs WHERE created_at < ?`, time.Now().Add(-ttl).Unix()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM outputs WHERE n IN (
			SELECT n FROM (SELECT n, sum(bytes) OVER (ORDER BY n DESC) AS total FROM outputs) WHERE total > ?)`, maxBytes); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM outputs_fts WHERE n NOT IN (SELECT n FROM outputs)`)
		return err
	})
	if err != nil {
		return fmt.Errorf("clean up outputs: %w", err)
	}
	return nil
}
