package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Settings are the choices made for one review; empty fields follow the defaults.
type Settings struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	FastProvider    string `json:"fastProvider"` // of FastModel; empty: Provider
	FastModel       string `json:"fastModel"`
	ExplainLanguage string `json:"explainLanguage"`
	ReportLanguage  string `json:"reportLanguage"`
}

// SetSettings replaces the settings of a review.
func (s *Store) SetSettings(ctx context.Context, key ReviewKey, v Settings) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO settings
		(base_ref, head_ref, provider, model, fast_provider, fast_model, explain_language, report_language) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		key.BaseRef, key.HeadRef, v.Provider, v.Model, v.FastProvider, v.FastModel, v.ExplainLanguage, v.ReportLanguage)
	if err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}

// Settings returns the settings of a review, empty when none were saved.
func (s *Store) Settings(ctx context.Context, key ReviewKey) (Settings, error) {
	var v Settings
	err := s.db.QueryRowContext(ctx, `SELECT provider, model, fast_provider, fast_model, explain_language, report_language FROM settings WHERE base_ref = ? AND head_ref = ?`,
		key.BaseRef, key.HeadRef).Scan(&v.Provider, &v.Model, &v.FastProvider, &v.FastModel, &v.ExplainLanguage, &v.ReportLanguage)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	return v, nil
}
