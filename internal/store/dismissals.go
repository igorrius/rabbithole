package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Dismissal is a note of the guide the reviewer has dealt with, with the code it
// was about: it holds as long as that code is there.
type Dismissal struct {
	ID      int64
	HeadSHA string
	NoteID  string
	Path    string
	Line    int
	Kind    string
	Text    string
	Done    string // how, see guidance; "": it was brought back
	// Code is the line of the note with its neighbours, Center the index of the line itself.
	Code   []string
	Center int
}

// AddDismissal keeps d; an earlier one of the same note in the same commit is replaced.
func (s *Store) AddDismissal(ctx context.Context, key ReviewKey, d Dismissal) error {
	code, err := json.Marshal(d.Code)
	if err != nil {
		return fmt.Errorf("save dismissed note: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO dismissals (base_ref, head_ref, head_sha, note_id, path, line, kind, text, done, code, center, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		key.BaseRef, key.HeadRef, d.HeadSHA, d.NoteID, d.Path, d.Line, d.Kind, d.Text, d.Done, string(code), d.Center, time.Now().Unix()); err != nil {
		return fmt.Errorf("save dismissed note: %w", err)
	}
	return nil
}

// Dismissals returns those of a review, the newest first.
func (s *Store) Dismissals(ctx context.Context, key ReviewKey) ([]Dismissal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, head_sha, note_id, path, line, kind, text, done, code, center FROM dismissals WHERE base_ref = ? AND head_ref = ? ORDER BY id DESC`, key.BaseRef, key.HeadRef)
	if err != nil {
		return nil, fmt.Errorf("read dismissed notes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Dismissal
	for rows.Next() {
		var d Dismissal
		var code string
		if err := rows.Scan(&d.ID, &d.HeadSHA, &d.NoteID, &d.Path, &d.Line, &d.Kind, &d.Text, &d.Done, &code, &d.Center); err != nil {
			return nil, fmt.Errorf("read dismissed notes: %w", err)
		}
		if err := json.Unmarshal([]byte(code), &d.Code); err != nil {
			return nil, fmt.Errorf("read dismissed notes: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read dismissed notes: %w", err)
	}
	return out, nil
}

// DeleteDismissal forgets what was decided about a note.
func (s *Store) DeleteDismissal(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM dismissals WHERE id = ?`, id); err != nil {
		return fmt.Errorf("forget a dismissed note: %w", err)
	}
	return nil
}
