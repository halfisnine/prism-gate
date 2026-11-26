package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// A separate integer clock makes nanosecond range queries exact even for older
// RFC3339Nano timestamps whose variable fractional width is not lexical order.
func migrateAuditClock(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(operation_audits)`)
	if err != nil {
		return err
	}
	exists := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var defaultValue any
		if err = rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "created_ns" {
			exists = true
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !exists {
		if _, err = tx.ExecContext(ctx, `ALTER TABLE operation_audits ADD COLUMN created_ns INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
		cursor := int64(0)
		for {
			type clock struct {
				id int64
				at string
			}
			batch := []clock{}
			rows, err = tx.QueryContext(ctx, `SELECT id,created_at FROM operation_audits WHERE id>? ORDER BY id LIMIT 1000`, cursor)
			if err != nil {
				return err
			}
			for rows.Next() {
				var c clock
				if err = rows.Scan(&c.id, &c.at); err != nil {
					rows.Close()
					return err
				}
				batch = append(batch, c)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return err
			}
			if len(batch) == 0 {
				break
			}
			for _, c := range batch {
				stamp, err := time.Parse(time.RFC3339Nano, c.at)
				if err != nil {
					return errors.New("invalid persisted audit clock")
				}
				ns := stamp.UnixNano()
				if !time.Unix(0, ns).Equal(stamp) {
					return errors.New("audit clock outside supported range")
				}
				if _, err = tx.ExecContext(ctx, `UPDATE operation_audits SET created_ns=? WHERE id=?`, ns, c.id); err != nil {
					return err
				}
				cursor = c.id
			}
		}
	}
	_, err = tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_operation_audits_ns ON operation_audits(created_ns,id)`)
	return err
}
