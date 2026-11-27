package store

import (
	"context"
	"errors"
)

// CheckpointForOfflineBackup is used only by the offline CLI which owns the
// exclusive data-directory lock. Databases close while that lock stays held.
func (s *SQLStore) CheckpointForOfflineBackup(ctx context.Context) error {
	if s.Shared() {
		return errors.New("PostgreSQL backups require pg_dump")
	}
	for _, db := range []*database{s.config, s.logs} {
		var busy, total, done int
		if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &total, &done); err != nil {
			return err
		}
		if busy != 0 {
			return errors.New("SQLite backup checkpoint busy")
		}
	}
	return errors.Join(s.config.Close(), s.logs.Close())
}
