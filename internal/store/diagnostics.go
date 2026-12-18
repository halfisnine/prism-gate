package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func (s *SQLStore) StartDiagnostics(ctx context.Context, summaryLimit, bodyLimit int64) error {
	if summaryLimit <= 0 {
		summaryLimit = 128 << 20
	}
	if bodyLimit <= 0 {
		bodyLimit = 512 << 20
	}
	if s.diagnostics == nil {
		if s.Shared() {
			s.diagnostics = s.logs
		} else {
			db, e := openDB(ctx, filepath.Join(s.dir, "diagnostics.sqlite"), "NORMAL")
			if e != nil {
				return e
			}
			s.diagnostics = db
		}
	}
	tx, e := s.diagnostics.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS diagnostic_records(request_id TEXT NOT NULL,attempt INTEGER NOT NULL,trace_id TEXT NOT NULL,caller_id TEXT NOT NULL,started_at TEXT NOT NULL,record_json TEXT NOT NULL,PRIMARY KEY(request_id,attempt))`,
		`CREATE INDEX IF NOT EXISTS idx_diagnostic_trace ON diagnostic_records(trace_id)`,
		`CREATE INDEX IF NOT EXISTS idx_diagnostic_caller ON diagnostic_records(caller_id)`,
		`CREATE INDEX IF NOT EXISTS idx_diagnostic_expiry ON diagnostic_records(started_at,request_id,attempt)`,
		`CREATE TABLE IF NOT EXISTS diagnostic_bodies(request_id TEXT NOT NULL,attempt INTEGER NOT NULL,kind TEXT NOT NULL,data BLOB NOT NULL,PRIMARY KEY(request_id,attempt,kind))`,
		`CREATE TABLE IF NOT EXISTS diagnostic_budget(id INTEGER PRIMARY KEY CHECK(id=1),summary_limit INTEGER NOT NULL,body_limit INTEGER NOT NULL,summary_used INTEGER NOT NULL,body_used INTEGER NOT NULL)`,
		`INSERT OR IGNORE INTO diagnostic_budget VALUES(1,134217728,536870912,0,0)`,
	} {
		if _, e = tx.ExecContext(ctx, q); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE diagnostic_budget SET summary_limit=?,body_limit=? WHERE id=1`, summaryLimit, bodyLimit); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *SQLStore) WriteDiagnostics(ctx context.Context, records []domain.Diagnostic) error {
	if s.diagnostics == nil {
		return errors.New("diagnostic storage unavailable")
	}
	tx, e := s.diagnostics.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var sl, bl, su, bu int64
	if e = tx.QueryRowContext(ctx, `SELECT summary_limit,body_limit,summary_used,body_used FROM diagnostic_budget WHERE id=1`).Scan(&sl, &bl, &su, &bu); e != nil {
		return e
	}
	for _, record := range records {
		var exists bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM diagnostic_records WHERE request_id=? AND attempt=?)`, record.RequestID, record.Attempt).Scan(&exists); e != nil {
			return e
		}
		if exists {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, record.StartedAt)
		if err != nil {
			return err
		}
		record.StartedAt = at.UTC().Format(storedTime)
		for kind, b := range map[string]*domain.DiagnosticBody{"inbound": &record.Inbound, "outbound": &record.Outbound} {
			if b.State != "pending" {
				continue
			}
			if b.OriginalBytes > diagnostic.BodyLimit || b.OriginalBytes < 0 || b.Encoding != "gzip" || len(b.Data) == 0 || len(b.Data) > diagnostic.BodyLimit+(64<<10) {
				return errors.New("invalid diagnostic body")
			}
			if bu+int64(len(b.Data)) > bl {
				b.State = "storage_budget"
				b.Data = nil
				continue
			}
			if _, e = tx.ExecContext(ctx, `INSERT INTO diagnostic_bodies VALUES(?,?,?,?)`, record.RequestID, record.Attempt, kind, b.Data); e != nil {
				return e
			}
			bu += int64(len(b.Data))
			b.State = "stored"
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return err
		}
		if len(raw) > 128<<10 {
			return errors.New("diagnostic summary exceeds bound")
		}
		if su+int64(len(raw)) > sl {
			return errors.New("diagnostic summary budget exhausted")
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO diagnostic_records VALUES(?,?,?,?,?,?)`, record.RequestID, record.Attempt, record.TraceID, record.CallerRequestID, record.StartedAt, string(raw)); e != nil {
			return e
		}
		su += int64(len(raw))
	}
	if _, e = tx.ExecContext(ctx, `UPDATE diagnostic_budget SET summary_used=?,body_used=? WHERE id=1`, su, bu); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *SQLStore) Diagnostics(ctx context.Context, id string) ([]domain.Diagnostic, error) {
	if s.diagnostics == nil {
		return nil, domain.ErrNotFound
	}
	rows, e := s.diagnostics.QueryContext(ctx, `SELECT record_json,started_at FROM diagnostic_records WHERE request_id=? OR trace_id=? OR caller_id=? ORDER BY started_at,request_id,attempt LIMIT 101`, id, id, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Diagnostic{}
	expired := false
	for rows.Next() {
		var raw, at string
		if e = rows.Scan(&raw, &at); e != nil {
			return nil, e
		}
		if at <= s.logCutoff() {
			expired = true
			continue
		}
		var d domain.Diagnostic
		if e = json.Unmarshal([]byte(raw), &d); e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if len(out) == 0 {
		if expired {
			return nil, ErrLogExpired
		}
		return nil, domain.ErrNotFound
	}
	if len(out) > 100 {
		return nil, domain.Invalid("id", "ambiguous_diagnostic_id")
	}
	return out, nil
}
func (s *SQLStore) DiagnosticBody(ctx context.Context, id string, attempt int, kind string) ([]byte, error) {
	if s.diagnostics == nil {
		return nil, domain.ErrNotFound
	}
	var record, at string
	if e := s.diagnostics.QueryRowContext(ctx, `SELECT record_json,started_at FROM diagnostic_records WHERE request_id=? AND attempt=?`, id, attempt).Scan(&record, &at); errors.Is(e, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	} else if e != nil {
		return nil, e
	}
	if at <= s.logCutoff() {
		return nil, ErrLogExpired
	}
	var d domain.Diagnostic
	if e := json.Unmarshal([]byte(record), &d); e != nil {
		return nil, e
	}
	b := d.Inbound
	if kind == "outbound" {
		b = d.Outbound
	} else if kind != "inbound" {
		return nil, domain.ErrNotFound
	}
	if b.State != "stored" {
		return nil, domain.ErrNotFound
	}
	if e := s.diagnostics.QueryRowContext(ctx, `SELECT data FROM diagnostic_bodies WHERE request_id=? AND attempt=? AND kind=?`, id, attempt, kind).Scan(&b.Data); e != nil {
		return nil, e
	}
	return diagnostic.Decode(b)
}
func (s *SQLStore) CleanupDiagnostics(ctx context.Context, now time.Time) (int, error) {
	if s.diagnostics == nil {
		return 0, nil
	}
	tx, e := s.diagnostics.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	sizeExpr := "length(CAST(record_json AS BLOB))"
	if tx.pg {
		sizeExpr = "octet_length(record_json)"
	}
	rows, e := tx.QueryContext(ctx, `SELECT request_id,attempt,`+sizeExpr+` FROM diagnostic_records WHERE started_at<=? ORDER BY started_at LIMIT 200`, now.UTC().Add(-RequestRetention).Format(storedTime))
	if e != nil {
		return 0, e
	}
	type expired struct {
		id      string
		attempt int
		size    int64
	}
	items := []expired{}
	for rows.Next() {
		var v expired
		if e = rows.Scan(&v.id, &v.attempt, &v.size); e != nil {
			rows.Close()
			return 0, e
		}
		items = append(items, v)
	}
	err := rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	for _, v := range items {
		var size int64
		if e = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(length(data)),0) FROM diagnostic_bodies WHERE request_id=? AND attempt=?`, v.id, v.attempt).Scan(&size); e != nil {
			return 0, e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM diagnostic_bodies WHERE request_id=? AND attempt=?`, v.id, v.attempt); e != nil {
			return 0, e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM diagnostic_records WHERE request_id=? AND attempt=?`, v.id, v.attempt); e != nil {
			return 0, e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE diagnostic_budget SET summary_used=summary_used-?,body_used=body_used-? WHERE id=1`, v.size, size); e != nil {
			return 0, e
		}
	}
	return len(items), tx.Commit()
}
