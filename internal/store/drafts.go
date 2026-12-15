package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// draftTTL is how long a draft nobody has decided about is kept.
const draftTTL = 30 * 24 * time.Hour

// Draft is an entry point module written by a model and not accepted yet.
type Draft struct {
	ID     string          `json:"id"`
	Module string          `json:"module"` // ID of the module it changes, or ""
	Code   string          `json:"code"`
	By     string          `json:"by"`
	Found  json.RawMessage `json:"found"` // what it found when it was tried
}

// SaveDraft keeps a draft and forgets very old ones.
func (s *Store) SaveDraft(ctx context.Context, key ReviewKey, d Draft) error {
	if !json.Valid(d.Found) {
		return fmt.Errorf("%w: a draft needs its results", ErrInvalid)
	}
	now := time.Now()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM drafts WHERE created_at < ?`, now.Add(-draftTTL).Unix()); err != nil {
			return fmt.Errorf("save draft: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO drafts (id, base_ref, head_ref, module, code, by, found, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			d.ID, key.BaseRef, key.HeadRef, d.Module, d.Code, d.By, string(d.Found), now.Unix()); err != nil {
			return fmt.Errorf("save draft: %w", err)
		}
		return nil
	})
}

// ProposeDraft shows a draft to the reviewer, instead of earlier proposals for
// the same module.
func (s *Store) ProposeDraft(ctx context.Context, key ReviewKey, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var module string
		err := tx.QueryRowContext(ctx, `SELECT module FROM drafts WHERE id = ? AND base_ref = ? AND head_ref = ?`, id, key.BaseRef, key.HeadRef).Scan(&module)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("propose draft: %w", err)
		}
		if module != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE drafts SET proposed = 0 WHERE module = ? AND base_ref = ? AND head_ref = ?`, module, key.BaseRef, key.HeadRef); err != nil {
				return fmt.Errorf("propose draft: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE drafts SET proposed = 1 WHERE id = ?`, id); err != nil {
			return fmt.Errorf("propose draft: %w", err)
		}
		return nil
	})
}

// ProposedDrafts returns what waits for the reviewer, the oldest first.
func (s *Store) ProposedDrafts(ctx context.Context, key ReviewKey) ([]Draft, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, module, code, by, found FROM drafts WHERE proposed = 1 AND base_ref = ? AND head_ref = ? ORDER BY created_at, id`, key.BaseRef, key.HeadRef)
	if err != nil {
		return nil, fmt.Errorf("read drafts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Draft{}
	for rows.Next() {
		var d Draft
		var found string
		if err := rows.Scan(&d.ID, &d.Module, &d.Code, &d.By, &found); err != nil {
			return nil, fmt.Errorf("read drafts: %w", err)
		}
		d.Found = json.RawMessage(found)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read drafts: %w", err)
	}
	return out, nil
}

// DeleteDraft forgets a draft.
func (s *Store) DeleteDraft(ctx context.Context, key ReviewKey, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM drafts WHERE id = ? AND base_ref = ? AND head_ref = ?`, id, key.BaseRef, key.HeadRef); err != nil {
		return fmt.Errorf("delete draft: %w", err)
	}
	return nil
}
