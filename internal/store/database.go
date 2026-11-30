package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

// database keeps dialect conversion at the SQL boundary; transactions retain
// database/sql cancellation and pooling semantics. No transaction spans HTTP.
type database struct {
	*sql.DB
	pg          bool
	lockID      int64
	afterCommit func(error) error
}
type dbTx struct {
	*sql.Tx
	pg          bool
	afterCommit func(error) error
}

var indexHint = regexp.MustCompile(` INDEXED BY [a-z_]+`)

func dialect(query string, pg bool) string {
	if !pg {
		return query
	}
	query = indexHint.ReplaceAllString(query, "")
	query = strings.ReplaceAll(query, "INTEGER PRIMARY KEY AUTOINCREMENT", "BIGSERIAL PRIMARY KEY")
	query = strings.ReplaceAll(query, "INTEGER PRIMARY KEY", "BIGSERIAL PRIMARY KEY")
	query = strings.ReplaceAll(query, "INTEGER", "BIGINT")
	query = strings.ReplaceAll(query, " BLOB", " BYTEA")
	ignore := strings.Contains(query, "INSERT OR IGNORE")
	query = strings.ReplaceAll(query, "INSERT OR IGNORE", "INSERT")
	if ignore {
		query += " ON CONFLICT DO NOTHING"
	}
	query = strings.ReplaceAll(query, "json_extract(r.log_json,'$.attempts')", "(r.log_json::jsonb->>'attempts')::bigint")
	query = strings.ReplaceAll(query, "json_extract(r.log_json,'$.duration_ms')", "(r.log_json::jsonb->>'duration_ms')::bigint")
	query = strings.ReplaceAll(query, "json_extract(r.log_json,'$.source')", "(r.log_json::jsonb->>'source')")
	for _, f := range []string{"requests", "success", "first_response_ms", "known_first", "attempts", "attempt_failed"} {
		query = strings.ReplaceAll(query, "json_extract(stats_json,'$."+f+"')", "(stats_json::jsonb->>'"+f+"')::bigint")
	}
	var out strings.Builder
	n := 0
	quote := false
	for i := 0; i < len(query); i++ {
		c := query[i]
		if c == '\'' {
			out.WriteByte(c)
			if quote && i+1 < len(query) && query[i+1] == '\'' {
				out.WriteByte(query[i+1])
				i++
				continue
			}
			quote = !quote
			continue
		}
		if c == '?' && !quote {
			n++
			fmt.Fprintf(&out, "$%d", n)
		} else {
			out.WriteByte(c)
		}
	}
	return out.String()
}
func dialectArgs(pg bool, args []any) []any {
	if !pg {
		return args
	}
	out := append([]any(nil), args...)
	for i, a := range out {
		if b, ok := a.(bool); ok {
			if b {
				out[i] = int64(1)
			} else {
				out[i] = int64(0)
			}
		}
	}
	return out
}
func (d *database) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return d.DB.ExecContext(ctx, dialect(q, d.pg), dialectArgs(d.pg, a)...)
}
func (d *database) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return d.DB.QueryContext(ctx, dialect(q, d.pg), dialectArgs(d.pg, a)...)
}
func (d *database) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	return d.DB.QueryRowContext(ctx, dialect(q, d.pg), dialectArgs(d.pg, a)...)
}
func (d *database) BeginTx(ctx context.Context, o *sql.TxOptions) (*dbTx, error) {
	tx, err := d.DB.BeginTx(ctx, o)
	if err != nil {
		return nil, err
	}
	// Serialize short configuration/log mutations across processes. Immediate
	// state authorization uses the same lock as enable/disable/publication.
	if d.pg && (o == nil || !o.ReadOnly) {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", d.lockID); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return &dbTx{Tx: tx, pg: d.pg, afterCommit: d.afterCommit}, nil
}
func (t *dbTx) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return t.Tx.ExecContext(ctx, dialect(q, t.pg), dialectArgs(t.pg, a)...)
}
func (t *dbTx) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return t.Tx.QueryContext(ctx, dialect(q, t.pg), dialectArgs(t.pg, a)...)
}
func (t *dbTx) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	return t.Tx.QueryRowContext(ctx, dialect(q, t.pg), dialectArgs(t.pg, a)...)
}

// afterCommit is an internal fault-injection seam: callers must reconcile a
// reported commit error even when the server transaction already committed.
func (t *dbTx) Commit() error {
	err := t.Tx.Commit()
	if t.afterCommit != nil {
		return t.afterCommit(err)
	}
	return err
}
