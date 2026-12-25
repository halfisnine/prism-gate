package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// Legacy default also used when backfilling timestamp-less orphan records.
const RequestRetention = domain.DefaultRequestLogRetentionDays * 24 * time.Hour
const AuditRetention = 30 * 24 * time.Hour
const storedTime = "2006-01-02T15:04:05.000000000Z"

var ErrLogBudget = errors.New("request log storage budget exhausted")
var ErrLogExpired = errors.New("request log retention expired")

func (s *SQLStore) now() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}
func (s *SQLStore) RequestLogRetentionDays(ctx context.Context) (int, error) {
	return s.readLogRetentionDays(ctx, s.config)
}

func (s *SQLStore) readLogRetentionDays(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (int, error) {
	expression := "json_extract(v.config_json,'$.settings.request_log_retention_days')"
	kindExpression := "json_type(v.config_json,'$.settings.request_log_retention_days')"
	if s.Shared() {
		expression = "(v.config_json::jsonb->'settings'->'request_log_retention_days')::text"
		kindExpression = "jsonb_typeof(v.config_json::jsonb->'settings'->'request_log_retention_days')"
	}
	var raw, kind sql.NullString
	err := db.QueryRowContext(ctx, "SELECT "+expression+","+kindExpression+" FROM app_meta a JOIN config_versions v ON v.id=a.active_version_id WHERE a.id=1").Scan(&raw, &kind)
	if err != nil {
		return 0, err
	}
	if !kind.Valid || kind.String == "null" {
		return domain.DefaultRequestLogRetentionDays, nil
	}
	if !raw.Valid || kind.String != "integer" && kind.String != "number" {
		return 0, domain.Invalid("request_log_retention_days", "invalid")
	}
	days, err := strconv.Atoi(raw.String)
	if err != nil || days < 1 || days > domain.MaxRequestLogRetentionDays {
		return 0, domain.Invalid("request_log_retention_days", "invalid")
	}
	return days, nil
}

func (s *SQLStore) logCutoff(ctx context.Context) (string, error) {
	days, err := s.RequestLogRetentionDays(ctx)
	if err != nil {
		return "", err
	}
	return s.now().Add(-time.Duration(days) * 24 * time.Hour).Format(storedTime), nil
}

// Hold the configuration mutation lock for a bounded cleanup batch. Publication
// and cleanup serialize so an in-flight old policy cannot delete after a newer
// retention extension is saved. SQLite has one config connection and a directory
// lock; PostgreSQL uses the same advisory transaction lock as publication.
func (s *SQLStore) cleanupRetention(ctx context.Context) (time.Duration, func(), error) {
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return 0, func() {}, err
	}
	days, err := s.readLogRetentionDays(ctx, tx)
	if err != nil {
		tx.Rollback()
		return 0, func() {}, err
	}
	return time.Duration(days) * 24 * time.Hour, func() { _ = tx.Rollback() }, nil
}

func recordLogExpiry(ctx context.Context, tx *dbTx, id, started string) error {
	if id == "" {
		return errors.New("missing request ID")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO log_expiry(request_id,started_at) VALUES(?,?) ON CONFLICT(request_id) DO UPDATE SET started_at=CASE WHEN excluded.started_at<log_expiry.started_at THEN excluded.started_at ELSE log_expiry.started_at END`, id, started)
	return err
}

// CleanupLogs runs on the same single bounded writer as log batches. One call
// touches at most 200 request identities, including orphan attempts/snapshots.
func (s *SQLStore) CleanupLogs(ctx context.Context, now time.Time) (int, error) {
	retention, release, err := s.cleanupRetention(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	tx, err := s.logs.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT request_id FROM log_expiry WHERE started_at<=? ORDER BY started_at LIMIT 200`, now.UTC().Add(-retention).Format(storedTime))
	if err != nil {
		return 0, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		for _, table := range []string{"failure_snapshots", "attempts", "requests", "log_expiry"} {
			if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE request_id=?`, id); err != nil {
				return 0, err
			}
		}
	}
	// At most 200 minute/channel records per pass; no full-table VACUUM.
	if _, err = tx.ExecContext(ctx, `DELETE FROM minute_stats WHERE (minute,channel_id) IN(SELECT minute,channel_id FROM minute_stats WHERE minute<? ORDER BY minute LIMIT 200)`, now.UTC().Add(-retention).Truncate(time.Minute).Format(time.RFC3339)); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	if !s.Shared() {
		var busy, total, done int
		if err := s.logs.QueryRowContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`).Scan(&busy, &total, &done); err == nil && busy == 0 && total == done {
			_, _ = s.logs.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
		}
	}
	return len(ids), nil
}
func (s *SQLStore) CleanupAudits(ctx context.Context, now time.Time) (int64, error) {
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM operation_audits WHERE id IN(SELECT id FROM operation_audits WHERE created_ns<=? ORDER BY created_ns LIMIT 200)`, now.Add(-AuditRetention).UnixNano())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// StorageBytes inspects only this store's three known SQLite files or the small
// PostgreSQL log schema catalog. Called by the 60 second sampler, never a page.
func (s *SQLStore) StorageBytes(ctx context.Context) (int64, error) {
	if s.Shared() {
		tx, err := s.logs.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		defer tx.Rollback()
		var n int64
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(pg_total_relation_size(c.oid)),0)::bigint FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='prismgate_logs' AND c.relkind IN('r','m') AND c.relname NOT IN('diagnostic_records','diagnostic_bodies','diagnostic_budget')`).Scan(&n); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE log_budget SET used_bytes=?,reserved_bytes=0 WHERE id=1`, n); err != nil {
			return 0, err
		}
		return n, tx.Commit()
	}
	var total int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(filepath.Join(s.dir, "logs.sqlite") + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		total += info.Size()
	}
	return total, nil
}

// logBudgetUsage discounts reusable main-file pages; otherwise a full but
// successfully cleaned database would permanently reject every new log batch.
// Pinned WAL frames remain fully charged. This is a bounded, approximate budget.
func (s *SQLStore) logBudgetUsage(ctx context.Context) (int64, error) {
	n, err := s.StorageBytes(ctx)
	if err != nil {
		return 0, err
	}
	var free, page int64
	if err = s.logs.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&free); err != nil {
		return 0, err
	}
	if err = s.logs.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&page); err != nil {
		return 0, err
	}
	return n - free*page, nil
}

// Backfill only orphan attempts: normal request rows already have canonical
// timestamps. Page keys stay independent of inserted expiry records so later
// pages can still lower the timestamp to the earliest known attempt.
func backfillOrphanLogExpiry(ctx context.Context, tx *dbTx, now time.Time) error {
	expression := `CASE WHEN json_valid(a.log_json) THEN json_extract(a.log_json,'$.started_at') ELSE NULL END`
	if tx.pg {
		expression = `a.log_json::jsonb->>'started_at'`
	}
	lastID := ""
	lastSequence := 0
	cutoff := now.UTC().Add(-RequestRetention).Format(storedTime)
	for {
		rows, err := tx.QueryContext(ctx, `SELECT a.request_id,a.sequence,`+expression+` FROM attempts a WHERE NOT EXISTS(SELECT 1 FROM requests r WHERE r.request_id=a.request_id) AND (a.request_id>? OR (a.request_id=? AND a.sequence>?)) ORDER BY a.request_id,a.sequence LIMIT 200`, lastID, lastID, lastSequence)
		if err != nil {
			return err
		}
		type entry struct {
			id       string
			sequence int
			started  sql.NullString
		}
		batch := make([]entry, 0, 200)
		for rows.Next() {
			var v entry
			if err = rows.Scan(&v.id, &v.sequence, &v.started); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, v := range batch {
			if at, e := time.Parse(time.RFC3339Nano, v.started.String); e == nil && !at.After(now) {
				if err = recordLogExpiry(ctx, tx, v.id, at.UTC().Format(storedTime)); err != nil {
					return err
				}
			}
			lastID, lastSequence = v.id, v.sequence
		}
		if len(batch) < 200 {
			break
		}
	}
	// A body without any timestamp cannot safely receive another seven days.
	for _, table := range []string{"attempts", "failure_snapshots"} {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO log_expiry SELECT DISTINCT request_id,? FROM `+table, cutoff); err != nil {
			return err
		}
	}
	return nil
}
