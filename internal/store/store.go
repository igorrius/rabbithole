// Package store persists reviews locally: comments, reviewed marks, the place
// where the reviewer stopped and the settings of a review.
//
// It is a SQLite database per repository, so several rabbithole windows can work
// on the same repository at once.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"modernc.org/sqlite" // also registers the "sqlite" driver
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid input")
)

// ReviewKey identifies one review: the refs as the user typed them.
type ReviewKey struct {
	BaseRef string `json:"baseRef"`
	HeadRef string `json:"headRef"`
}

// Store is safe for concurrent use, also by several processes.
type Store struct {
	db *sql.DB
}

// Open opens or creates the database at path. A new database takes over the
// reviews of legacyJSON, the file used up to version 0.6, and leaves the file in
// place. Warnings tell about reviews that could not be taken over.
func Open(path, legacyJSON string) (*Store, []string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open reviews: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, fmt.Errorf("open reviews: %w", err)
	}
	name := filepath.ToSlash(path)
	if name[0] != '/' {
		name = "/" + name // C:/… on Windows
	}
	dsn := url.URL{Scheme: "file", Path: name, RawQuery: url.Values{
		"_pragma": {fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()), "journal_mode(wal)", "synchronous(normal)"},
		"_txlock": {"immediate"}, // take the write lock first instead of failing on upgrade
	}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, nil, fmt.Errorf("open reviews: %w", err)
	}
	db.SetMaxOpenConns(1) // one writer at a time anyway
	s := &Store{db: db}
	var warnings []string
	// SQLite does not wait for the lock while a new database is switched to WAL.
	for deadline := time.Now().Add(busyTimeout); ; time.Sleep(10 * time.Millisecond) {
		warnings, err = s.migrate(context.Background(), legacyJSON)
		if !hasCode(err, sqlite3.SQLITE_BUSY) || time.Now().After(deadline) {
			break
		}
	}
	if err != nil {
		_ = db.Close() // the first error is what matters
		if hasCode(err, sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT) {
			err = fmt.Errorf("the file is damaged; move it away to start with an empty one: %w", err)
		}
		return nil, nil, fmt.Errorf("open reviews %s: %w", path, err)
	}
	return s, warnings, nil
}

const busyTimeout = 5 * time.Second

func hasCode(err error, codes ...int) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && slices.Contains(codes, e.Code()&0xff)
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// inTx runs f in a transaction.
func (s *Store) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback() // the first error is what matters
		return err
	}
	return tx.Commit()
}
