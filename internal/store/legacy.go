package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// legacy is review.json, used up to version 0.6. Maps are keyed by "base\x00head".
type legacy struct {
	Version  int                        `json:"version"`
	NextID   int64                      `json:"nextId"`
	Comments []Comment                  `json:"comments"`
	Reviewed map[string]map[string]bool `json:"reviewed"`
	Places   map[string]json.RawMessage `json:"places"`
}

func readLegacy(path string) (legacy, error) {
	var l legacy
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		return l, err
	}
	if l.Version > 1 {
		return l, fmt.Errorf("unknown version %d", l.Version)
	}
	return l, nil
}

func (l legacy) importInto(ctx context.Context, tx *sql.Tx) error {
	for _, c := range l.Comments {
		if _, err := insertComment(ctx, tx, c, c.ID); err != nil {
			return fmt.Errorf("import comments: %w", err)
		}
	}
	if l.NextID > 1 {
		// IDs of deleted comments stay unused, as before.
		if _, err := tx.ExecContext(ctx, `DELETE FROM sqlite_sequence WHERE name = 'comments'`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES ('comments', ?)`, l.NextID-1); err != nil {
			return err
		}
	}
	for id, hunks := range l.Reviewed {
		base, head, _ := strings.Cut(id, "\x00")
		for hunk, on := range hunks {
			if !on {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO reviewed VALUES (?, ?, ?)`, base, head, hunk); err != nil {
				return fmt.Errorf("import reviewed marks: %w", err)
			}
		}
	}
	for id, place := range l.Places {
		base, head, _ := strings.Cut(id, "\x00")
		if _, err := tx.ExecContext(ctx, `INSERT INTO places VALUES (?, ?, ?)`, base, head, string(place)); err != nil {
			return fmt.Errorf("import places: %w", err)
		}
	}
	return nil
}
