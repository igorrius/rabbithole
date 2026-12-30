package store

import (
	"context"
	"fmt"
	"slices"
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
	if _, err := s.db.ExecContext(ctx, `INSERT INTO sent (comment_id, link, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (comment_id) DO UPDATE SET link = excluded.link, updated_at = excluded.updated_at`, comment, link, updated.UTC().Format(time.RFC3339Nano)); err != nil {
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

// SeeResolved keeps whether the discussion of a sent comment is resolved in the merge
// request, and tells whether that has changed since it was last seen.
func (s *Store) SeeResolved(ctx context.Context, comment int64, resolved bool) (changed bool, err error) {
	res, err := s.db.ExecContext(ctx, `UPDATE sent SET resolved = ? WHERE comment_id = ? AND resolved <> ?`, resolved, comment, resolved)
	if err != nil {
		return false, fmt.Errorf("save what was resolved: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DiscussionState names a discussion of the merge request with a number of messages: a new
// one may change what was found out about it.
type DiscussionState struct {
	ID    string
	Notes int
}

// CheckDiscussion keeps what the guide says about a discussion for a head commit.
func (s *Store) CheckDiscussion(ctx context.Context, key ReviewKey, d DiscussionState, head string, c Check) error {
	if !slices.Contains(statuses, c.Status) {
		return fmt.Errorf("%w: status %q", ErrInvalid, c.Status)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO discussion_checks (base_ref, head_ref, discussion, notes, head_sha, status, reason) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		key.BaseRef, key.HeadRef, d.ID, d.Notes, head, c.Status, c.Reason); err != nil {
		return fmt.Errorf("save check: %w", err)
	}
	return nil
}

// DiscussionChecks returns what is known about the discussions for a head commit.
func (s *Store) DiscussionChecks(ctx context.Context, key ReviewKey, head string) (map[DiscussionState]*Check, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT discussion, notes, status, reason FROM discussion_checks WHERE base_ref = ? AND head_ref = ? AND head_sha = ?`, key.BaseRef, key.HeadRef, head)
	if err != nil {
		return nil, fmt.Errorf("read checks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[DiscussionState]*Check{}
	for rows.Next() {
		var d DiscussionState
		c := Check{By: ByGuide}
		if err := rows.Scan(&d.ID, &d.Notes, &c.Status, &c.Reason); err != nil {
			return nil, fmt.Errorf("read checks: %w", err)
		}
		out[d] = &c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read checks: %w", err)
	}
	return out, nil
}
