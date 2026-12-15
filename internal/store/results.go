package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Result is something a model has made, with everything that went into it.
// Results are only added: they cost money, and later steps build on them.
type Result struct {
	Review     ReviewKey
	Base, Head string // commits it is about
	Kind       string // of the question
	Symbol     string // if the question is about one
	Provider   string
	Model      string
	Language   string
	Prompt     int    // version of the instruction
	Analyzed   bool   // whether the analysis of the code was there
	BuiltOn    string // head commit of the earlier result it updates, if any
	CreatedAt  time.Time
	Text       string
}

// SaveResult adds a result.
func (s *Store) SaveResult(ctx context.Context, r Result) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO results (base_ref, head_ref, base_sha, head_sha, kind, symbol, provider, model, language, prompt, analyzed, built_on, created_at, text) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Review.BaseRef, r.Review.HeadRef, r.Base, r.Head, r.Kind, r.Symbol, r.Provider, r.Model, r.Language, r.Prompt, r.Analyzed, r.BuiltOn, time.Now().Unix(), r.Text); err != nil {
		return fmt.Errorf("save result: %w", err)
	}
	return nil
}

// LatestResult returns the newest result for the same commits and question,
// whatever model or instruction made it, or ErrNotFound.
func (s *Store) LatestResult(ctx context.Context, base, head, kind, symbol string) (Result, error) {
	return s.result(ctx, `base_sha = ? AND head_sha = ? AND kind = ? AND symbol = ?`, base, head, kind, symbol)
}

// PreviousResult returns the newest result of a review for the same question about another head commit, or ErrNotFound.
func (s *Store) PreviousResult(ctx context.Context, review ReviewKey, head, kind, symbol string) (Result, error) {
	return s.result(ctx, `base_ref = ? AND head_ref = ? AND head_sha <> ? AND kind = ? AND symbol = ?`, review.BaseRef, review.HeadRef, head, kind, symbol)
}

func (s *Store) result(ctx context.Context, where string, args ...any) (Result, error) {
	var r Result
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT base_ref, head_ref, base_sha, head_sha, kind, symbol, provider, model, language, prompt, analyzed, built_on, created_at, text FROM results WHERE `+where+` ORDER BY id DESC LIMIT 1`, args...).
		Scan(&r.Review.BaseRef, &r.Review.HeadRef, &r.Base, &r.Head, &r.Kind, &r.Symbol, &r.Provider, &r.Model, &r.Language, &r.Prompt, &r.Analyzed, &r.BuiltOn, &at, &r.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, fmt.Errorf("read result: %w", err)
	}
	r.CreatedAt = time.Unix(at, 0)
	return r, nil
}
