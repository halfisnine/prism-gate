package store

import (
	"context"
	"sort"
	"strings"

	"github.com/halfisnine/prism-gate/internal/domain"
)

type logRow struct {
	id  int64
	raw string
}

func (s *SQLStore) queryLogRows(ctx context.Context, where []string, args []any, limit int) ([]logRow, error) {
	args = append(append([]any(nil), args...), limit)
	rows, err := s.logs.QueryContext(ctx, "SELECT r.id,r.log_json FROM requests r WHERE "+strings.Join(where, " AND ")+" ORDER BY r.id DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []logRow{}
	for rows.Next() {
		var row logRow
		if err = rows.Scan(&row.id, &row.raw); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Reuse indexed caller metadata, including existing logs. No body reads, schema
// changes or additional persisted copies of the Silvermoon identifier are needed.
func (s *SQLStore) filteredLogRows(ctx context.Context, q domain.LogQuery, where []string, args []any, cutoff string) ([]logRow, error) {
	limit := q.Limit + 1
	if q.CallerRequestID == "" {
		return s.queryLogRows(ctx, where, args, limit)
	}
	if s.diagnostics == nil {
		return nil, nil
	}
	if s.Shared() {
		// PostgreSQL diagnostics share the logs schema and can filter in SQL.
		where = append(where, "EXISTS(SELECT 1 FROM diagnostic_records d WHERE d.caller_id=? AND d.request_id=r.request_id AND d.started_at>?)")
		args = append(args, q.CallerRequestID, cutoff)
		return s.queryLogRows(ctx, where, args, limit)
	}
	// SQLite keeps diagnostics in a separate database. Walk only matching ID
	// metadata in bounded batches; merge the newest page using the original log
	// sequence, not the caller/diagnostic ordering. Never truncate matching IDs.
	const batchSize = 200
	last := ""
	best := []logRow{}
	for {
		rows, err := s.diagnostics.QueryContext(ctx, `SELECT DISTINCT request_id FROM diagnostic_records WHERE caller_id=? AND started_at>? AND request_id>? ORDER BY request_id LIMIT ?`, q.CallerRequestID, cutoff, last, batchSize)
		if err != nil {
			return nil, err
		}
		ids := []any{}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
			last = id
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return best, nil
		}
		batchWhere := append(append([]string(nil), where...), "r.request_id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+")")
		batchArgs := append(append([]any(nil), args...), ids...)
		matches, err := s.queryLogRows(ctx, batchWhere, batchArgs, limit)
		if err != nil {
			return nil, err
		}
		best = append(best, matches...)
		sort.Slice(best, func(i, j int) bool { return best[i].id > best[j].id })
		if len(best) > limit {
			best = best[:limit]
		}
		if len(ids) < batchSize {
			return best, nil
		}
	}
}
