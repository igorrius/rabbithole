package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// analysisTTL is how long an unused analysis is kept.
const analysisTTL = 30 * 24 * time.Hour

// analysesMax limits the analyses of one repository, in bytes. One takes about 5 MB
// for a thousand Go files.
var analysesMax int64 = 64 << 20

// SaveAnalysis keeps the packed result of a code analysis. The key says everything
// the result depends on. Analyses that were not used for long are deleted, and the
// least recently used ones when there are too many; one that is too large alone is
// not kept.
func (s *Store) SaveAnalysis(ctx context.Context, key string, data []byte) error {
	if int64(len(data)) > analysesMax {
		return nil
	}
	now := time.Now()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO analyses (key, used_at, bytes, data) VALUES (?, ?, ?, ?)`, key, now.UnixMilli(), len(data), data); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM analyses WHERE used_at < ?`, now.Add(-analysisTTL).UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM analyses WHERE key IN (
			SELECT key FROM (SELECT key, sum(bytes) OVER (ORDER BY key = ? DESC, used_at DESC, key) AS total FROM analyses) WHERE total > ?)`, key, analysesMax)
		return err
	})
	if err != nil {
		return fmt.Errorf("save analysis: %w", err)
	}
	return nil
}

// Analysis returns a kept analysis, if there is one, and marks it as used.
func (s *Store) Analysis(ctx context.Context, key string) (data []byte, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `UPDATE analyses SET used_at = ? WHERE key = ? RETURNING data`, time.Now().UnixMilli(), key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read analysis: %w", err)
	}
	return data, true, nil
}
