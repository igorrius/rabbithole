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
CREATE TABLE meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
) WITHOUT ROWID;
`, `
CREATE TABLE outputs (
	n          INTEGER PRIMARY KEY,
	id         TEXT NOT NULL UNIQUE,
	tool       TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	bytes      INTEGER NOT NULL,
	text       TEXT NOT NULL
);
CREATE TABLE answers (
	key        TEXT PRIMARY KEY,
	created_at INTEGER NOT NULL,
	answer     TEXT NOT NULL
) WITHOUT ROWID;
ALTER TABLE settings ADD COLUMN fast_model TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE analyses (
	key     TEXT PRIMARY KEY,
	used_at INTEGER NOT NULL,
	bytes   INTEGER NOT NULL,
	data    BLOB NOT NULL
);
`, `
CREATE TABLE threads (
	base_ref TEXT NOT NULL,
	head_ref TEXT NOT NULL,
	id       TEXT NOT NULL,
	thread   TEXT NOT NULL,
	PRIMARY KEY (base_ref, head_ref, id)
);
`, `
CREATE TABLE results (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	base_ref   TEXT NOT NULL,
	head_ref   TEXT NOT NULL,
	base_sha   TEXT NOT NULL,
	head_sha   TEXT NOT NULL,
	kind       TEXT NOT NULL,
	symbol     TEXT NOT NULL,
	provider   TEXT NOT NULL,
	model      TEXT NOT NULL,
	language   TEXT NOT NULL,
	prompt     INTEGER NOT NULL,
	analyzed   INTEGER NOT NULL,
	built_on   TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	text       TEXT NOT NULL
);
CREATE INDEX results_question ON results (base_sha, head_sha, kind, symbol, id);
CREATE INDEX results_review ON results (base_ref, head_ref, kind, id);
`, `
ALTER TABLE comments ADD COLUMN settled_at TEXT NOT NULL DEFAULT '';
CREATE TABLE checks (
	comment_id INTEGER NOT NULL,
	head_sha   TEXT NOT NULL,
	status     TEXT NOT NULL,
	reason     TEXT NOT NULL,
	by         TEXT NOT NULL,
	PRIMARY KEY (comment_id, head_sha)
) WITHOUT ROWID;
`, `
CREATE TABLE tasks (
	base_ref TEXT NOT NULL,
	head_ref TEXT NOT NULL,
	text     TEXT NOT NULL,
	PRIMARY KEY (base_ref, head_ref)
) WITHOUT ROWID;
`, `
CREATE TABLE drafts (
	id         TEXT PRIMARY KEY,
	base_ref   TEXT NOT NULL,
	head_ref   TEXT NOT NULL,
	module     TEXT NOT NULL,
	code       TEXT NOT NULL,
	by         TEXT NOT NULL,
	found      TEXT NOT NULL,
	proposed   INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
`, `
UPDATE settings SET provider = 'claude' WHERE provider = '' AND (model <> '' OR fast_model <> '');
`, `
ALTER TABLE settings ADD COLUMN fast_provider TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE dismissals (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	base_ref   TEXT NOT NULL,
	head_ref   TEXT NOT NULL,
	head_sha   TEXT NOT NULL,
	note_id    TEXT NOT NULL,
	path       TEXT NOT NULL,
	line       INTEGER NOT NULL,
	kind       TEXT NOT NULL,
	text       TEXT NOT NULL,
	done       TEXT NOT NULL,
	code       TEXT NOT NULL,
	center     INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	UNIQUE (base_ref, head_ref, head_sha, note_id)
);
`, `
CREATE TABLE sent (
	comment_id INTEGER PRIMARY KEY,
	link       TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`, `
ALTER TABLE sent ADD COLUMN resolved INTEGER NOT NULL DEFAULT 0;
CREATE TABLE discussion_checks (
	base_ref   TEXT NOT NULL,
	head_ref   TEXT NOT NULL,
	discussion TEXT NOT NULL,
	notes      INTEGER NOT NULL,
	head_sha   TEXT NOT NULL,
	status     TEXT NOT NULL,
	reason     TEXT NOT NULL,
	PRIMARY KEY (base_ref, head_ref, discussion, notes, head_sha)
) WITHOUT ROWID;
`, `
ALTER TABLE comments ADD COLUMN base_sha TEXT NOT NULL DEFAULT '';
`}

// legacyPending marks a database whose old file could not be imported yet.
const legacyPending = "legacy_pending"

// migrate creates or updates the schema. The old file is imported in the
// transaction that creates the database: exactly once, whoever comes first. A
// damaged file is tried again on later runs, in case it gets repaired.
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
		if version < len(migrations) {
			if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
				return err
			}
		}
		if legacyJSON == "" {
			return nil
		}
		pending := version == 0
		if !pending {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM meta WHERE key = ?`, legacyPending).Scan(&n); err != nil {
				return err
			}
			pending = n > 0
		}
		if !pending {
			return nil
		}
		old, err := readLegacy(legacyJSON)
		if damaged := (*damagedError)(nil); errors.As(err, &damaged) {
			warnings = append(warnings, fmt.Sprintf("earlier comments could not be taken over: %v. They will be once the file is repaired; delete it to stop this message", err))
			_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO meta VALUES (?, '')`, legacyPending)
			return err
		}
		if err != nil {
			return fmt.Errorf("take over earlier comments: %w", err) // try again rather than lose them
		}
		if err := old.importInto(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM meta WHERE key = ?`, legacyPending)
		return err
	})
	return warnings, err
}
