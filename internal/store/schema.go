package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// migrations[i] brings the database from version i to i+1. Released ones never change.
var migrations = []string{`
CREATE TABLE comments (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	base_ref   TEXT NOT NULL,
	head_ref   TEXT NOT NULL,
	head_sha   TEXT NOT NULL,
	path       TEXT NOT NULL,
	side       TEXT NOT NULL,
	line       INTEGER NOT NULL,
	hunk_id    TEXT NOT NULL,
	kind       TEXT NOT NULL,
	body       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX comments_review ON comments (base_ref, head_ref, path, line, id);
CREATE TABLE reviewed (
	base_ref TEXT NOT NULL,
	head_ref TEXT NOT NULL,
	hunk_id  TEXT NOT NULL,
	PRIMARY KEY (base_ref, head_ref, hunk_id)
) WITHOUT ROWID;
CREATE TABLE places (
	base_ref TEXT NOT NULL,
	head_ref TEXT NOT NULL,
	place    TEXT NOT NULL,
	PRIMARY KEY (base_ref, head_ref)
) WITHOUT ROWID;
CREATE TABLE settings (
	base_ref         TEXT NOT NULL,
	head_ref         TEXT NOT NULL,
	provider         TEXT NOT NULL,
	model            TEXT NOT NULL,
	explain_language TEXT NOT NULL,
	report_language  TEXT NOT NULL,
	PRIMARY KEY (base_ref, head_ref)
) WITHOUT ROWID;
`}

// migrate creates or updates the schema. The old file is imported in the
// transaction that creates the database: exactly once, whoever comes first.
func (s *Store) migrate(ctx context.Context, legacyJSON string) (warnings []string, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version > len(migrations) {
			return errors.New("the database was written by a newer rabbithole; run `rabbithole update`")
		}
		for v := version; v < len(migrations); v++ {
			if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
				return fmt.Errorf("update the database to version %d: %w", v+1, err)
			}
		}
		if version == len(migrations) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
			return err
		}
		if version > 0 || legacyJSON == "" {
			return nil
		}
		old, err := readLegacy(legacyJSON)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("earlier comments were not taken over from %s: %v", legacyJSON, err))
			return nil
		}
		return old.importInto(ctx, tx)
	})
	return warnings, err
}
