package store

import (
	"context"
	"fmt"
)

// SetReviewed marks or unmarks a hunk as reviewed. Idempotent.
func (s *Store) SetReviewed(ctx context.Context, key ReviewKey, hunkID string, reviewed bool) error {
	query := `DELETE FROM reviewed WHERE base_ref = ? AND head_ref = ? AND hunk_id = ?`
	if reviewed {
		query = `INSERT OR IGNORE INTO reviewed (base_ref, head_ref, hunk_id) VALUES (?, ?, ?)`
	}
	if _, err := s.db.ExecContext(ctx, query, key.BaseRef, key.HeadRef, hunkID); err != nil {
		return fmt.Errorf("save reviewed mark: %w", err)
	}
	return nil
}

// Reviewed returns the set of reviewed hunk IDs for key.
func (s *Store) Reviewed(ctx context.Context, key ReviewKey) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT hunk_id FROM reviewed WHERE base_ref = ? AND head_ref = ?`, key.BaseRef, key.HeadRef)
	if err != nil {
		return nil, fmt.Errorf("list reviewed marks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list reviewed marks: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}
