package store

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// Statuses of a comment after new commits.
const (
	StatusFixed  = "fixed"
	StatusPartly = "partly"
	StatusOpen   = "open"
	StatusGone   = "gone" // the code it was about is not there any more
)

var statuses = []string{StatusFixed, StatusPartly, StatusOpen, StatusGone}

// Who has said it.
const (
	ByGuide    = "guide" // a proposal
	ByReviewer = "reviewer"
)

// Check says whether a comment is dealt with in a head commit.
type Check struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
	By     string `json:"by"`
}

// SetCheck keeps what is known about a comment for a head commit.
func (s *Store) SetCheck(ctx context.Context, comment int64, head string, c Check) error {
	if !slices.Contains(statuses, c.Status) {
		return fmt.Errorf("%w: status %q", ErrInvalid, c.Status)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO checks (comment_id, head_sha, status, reason, by) VALUES (?, ?, ?, ?, ?)`, comment, head, c.Status, c.Reason, c.By); err != nil {
		return fmt.Errorf("save check: %w", err)
	}
	return nil
}

// SettleComment records the decision of the reviewer. A comment that is not
// settled is open for head, whatever the guide has proposed.
func (s *Store) SettleComment(ctx context.Context, id int64, head string, settled bool) error {
	at := ""
	if settled {
		at = time.Now().UTC().Format(time.RFC3339Nano)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE comments SET settled_at = ? WHERE id = ?`, at, id)
	if err != nil {
		return fmt.Errorf("settle comment: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("comment %d: %w", id, ErrNotFound)
	}
	if settled {
		return nil
	}
	return s.SetCheck(ctx, id, head, Check{Status: StatusOpen, By: ByReviewer})
}

func (s *Store) checks(ctx context.Context, head string) (map[int64]*Check, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT comment_id, status, reason, by FROM checks WHERE head_sha = ?`, head)
	if err != nil {
		return nil, fmt.Errorf("read checks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]*Check{}
	for rows.Next() {
		var id int64
		var c Check
		if err := rows.Scan(&id, &c.Status, &c.Reason, &c.By); err != nil {
			return nil, fmt.Errorf("read checks: %w", err)
		}
		out[id] = &c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read checks: %w", err)
	}
	return out, nil
}
