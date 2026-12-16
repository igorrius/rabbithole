package store

import (
	"context"
	"fmt"
	"time"
)

// Sent tells where a comment is in the merge request.
type Sent struct {
	Link string `json:"link"`
	// Changed: the comment was edited here after it was sent.
	Changed bool `json:"changed"`
}

// MarkSent keeps that a comment, as it was at updated, is in the merge request now.
func (s *Store) MarkSent(ctx context.Context, comment int64, link string, updated time.Time) error {
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO sent (comment_id, link, updated_at) VALUES (?, ?, ?)`, comment, link, updated.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("save what was sent: %w", err)
	}
	return nil
}

// fillSent tells for every comment whether it was sent.
func (s *Store) fillSent(ctx context.Context, list []Comment) error {
	rows, err := s.db.QueryContext(ctx, `SELECT comment_id, link, updated_at FROM sent`)
	if err != nil {
		return fmt.Errorf("read what was sent: %w", err)
	}
	defer func() { _ = rows.Close() }()
	type row struct{ link, updated string }
	all := map[int64]row{}
	for rows.Next() {
		var id int64
		var r row
		if err := rows.Scan(&id, &r.link, &r.updated); err != nil {
			return fmt.Errorf("read what was sent: %w", err)
		}
		all[id] = r
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read what was sent: %w", err)
	}
	for i, c := range list {
		if r, ok := all[c.ID]; ok {
			list[i].Sent = &Sent{Link: r.link, Changed: r.updated != c.UpdatedAt.UTC().Format(time.RFC3339Nano)}
		}
	}
	return nil
}
