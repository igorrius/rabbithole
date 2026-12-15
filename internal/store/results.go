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
	Base, Head string // commits it is about
	Kind       string // of the question
	Symbol     string // if the question is about one
	Provider   string
	Model      string
	Language   string
	Prompt     int  // version of the instruction
	Analyzed   bool // whether the analysis of the code was there
	CreatedAt  time.Time
	Text       string
}

// SaveResult adds a result.
func (s *Store) SaveResult(ctx context.Context, r Result) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO results (base_sha, head_sha, kind, symbol, provider, model, language, prompt, analyzed, created_at, text) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Base, r.Head, r.Kind, r.Symbol, r.Provider, r.Model, r.Language, r.Prompt, r.Analyzed, time.Now().Unix(), r.Text); err != nil {
		return fmt.Errorf("save result: %w", err)
	}
	return nil
}

// LatestResult returns the newest result for the same commits and question,
// whatever model or instruction made it, or ErrNotFound.
func (s *Store) LatestResult(ctx context.Context, base, head, kind, symbol string) (Result, error) {
	r := Result{Base: base, Head: head, Kind: kind, Symbol: symbol}
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT provider, model, language, prompt, analyzed, created_at, text FROM results WHERE base_sha = ? AND head_sha = ? AND kind = ? AND symbol = ? ORDER BY id DESC LIMIT 1`,
		base, head, kind, symbol).Scan(&r.Provider, &r.Model, &r.Language, &r.Prompt, &r.Analyzed, &at, &r.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, fmt.Errorf("read result: %w", err)
	}
	r.CreatedAt = time.Unix(at, 0)
	return r, nil
}
