package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Comment kinds and sides.
var (
	Kinds = []string{"question", "remark", "blocker", "note"}
	sides = map[string]bool{"old": true, "new": true}
)

// Comment is a reviewer note anchored to a line of the diff.
type Comment struct {
	ID        int64     `json:"id"`
	Key       ReviewKey `json:"key"`
	HeadSHA   string    `json:"headSha"`
	BaseSHA   string    `json:"-"` // what HeadSHA was compared with; empty for those written up to v0.97.0
	Path      string    `json:"path"`
	Side      string    `json:"side"`
	Line      int       `json:"line"`
	HunkID    string    `json:"hunkId"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Outdated: the line it is about has changed since.
	Outdated bool `json:"outdated"`
	// MovedFrom is the file it was written in, if its function is in another one now.
	MovedFrom string `json:"movedFrom,omitempty"`
	// RenamedFrom is the name its function had then, if it has another one now.
	RenamedFrom string `json:"renamedFrom,omitempty"`
	// WrittenPath and WrittenLine are its place in HeadSHA, if Path and Line are those of now.
	WrittenPath string `json:"-"`
	WrittenLine int    `json:"-"`
	// Settled: the reviewer has confirmed that nothing is left to do.
	Settled bool `json:"settled"`
	// Check is what is known about it for the current head, or nil.
	Check *Check `json:"check"`
	// Sent tells where it is in the merge request, or nil.
	Sent *Sent `json:"sent,omitempty"`
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

func validate(kind, body string) error {
	if !validKind(kind) {
		return fmt.Errorf("%w: kind %q (want one of %s)", ErrInvalid, kind, strings.Join(Kinds, ", "))
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("%w: empty body", ErrInvalid)
	}
	return nil
}

// AddComment validates and stores c, returning it with ID and timestamps set.
func (s *Store) AddComment(ctx context.Context, c Comment) (Comment, error) {
	if err := validate(c.Kind, c.Body); err != nil {
		return Comment{}, err
	}
	if !sides[c.Side] {
		return Comment{}, fmt.Errorf("%w: side %q (want old or new)", ErrInvalid, c.Side)
	}
	if c.Path == "" || c.Line < 1 {
		return Comment{}, fmt.Errorf("%w: path and line are required", ErrInvalid)
	}
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt, c.Outdated = now, now, false
	id, err := insertComment(ctx, s.db, c, nil)
	if err != nil {
		return Comment{}, fmt.Errorf("save comment: %w", err)
	}
	c.ID = id
	return c, nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// insertComment stores c under the given ID; nil lets the database choose one.
func insertComment(ctx context.Context, db execer, c Comment, id any) (int64, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO comments
		(id, base_ref, head_ref, head_sha, base_sha, path, side, line, hunk_id, kind, body, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, c.Key.BaseRef, c.Key.HeadRef, c.HeadSHA, c.BaseSHA, c.Path, c.Side, c.Line, c.HunkID, c.Kind, c.Body,
		c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const commentColumns = `id, base_ref, head_ref, head_sha, base_sha, path, side, line, hunk_id, kind, body, created_at, updated_at, settled_at`

func scanComment(row interface{ Scan(...any) error }) (Comment, error) {
	var c Comment
	var created, updated, settled string
	err := row.Scan(&c.ID, &c.Key.BaseRef, &c.Key.HeadRef, &c.HeadSHA, &c.BaseSHA, &c.Path, &c.Side, &c.Line, &c.HunkID, &c.Kind, &c.Body, &created, &updated, &settled)
	if err != nil {
		return c, err
	}
	c.Settled = settled != ""
	var err1, err2 error
	c.CreatedAt, err1 = time.Parse(time.RFC3339Nano, created)
	c.UpdatedAt, err2 = time.Parse(time.RFC3339Nano, updated)
	return c, errors.Join(err1, err2)
}

// UpdateComment changes kind and body of an existing comment.
func (s *Store) UpdateComment(ctx context.Context, id int64, kind, body string) (Comment, error) {
	if err := validate(kind, body); err != nil {
		return Comment{}, err
	}
	c, err := scanComment(s.db.QueryRowContext(ctx, `UPDATE comments SET kind = ?, body = ?, updated_at = ? WHERE id = ? RETURNING `+commentColumns,
		kind, body, time.Now().UTC().Format(time.RFC3339Nano), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Comment{}, fmt.Errorf("comment %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return Comment{}, fmt.Errorf("save comment: %w", err)
	}
	// What was said about the old text may not fit the new one.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM checks WHERE comment_id = ?`, id); err != nil {
		return Comment{}, fmt.Errorf("save comment: %w", err)
	}
	return c, nil
}

// DeleteComment removes a comment.
func (s *Store) DeleteComment(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM comments WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("comment %d: %w", id, ErrNotFound)
	}
	return nil
}

// ListComments returns comments of key ordered by path, line, id; Outdated is set
// for comments made on a head other than currentHead.
func (s *Store) ListComments(ctx context.Context, key ReviewKey, currentHead string) ([]Comment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+commentColumns+` FROM comments WHERE base_ref = ? AND head_ref = ? ORDER BY path, line, id`, key.BaseRef, key.HeadRef)
	if err != nil {
		return nil, fmt.Errorf("list comments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Comment{}
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, fmt.Errorf("list comments: %w", err)
		}
		c.Outdated = c.HeadSHA != currentHead
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list comments: %w", err)
	}
	checks, err := s.checks(ctx, currentHead)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Check = checks[out[i].ID]
	}
	if err := s.fillSent(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}
