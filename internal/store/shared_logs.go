package store

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func (s *SQLStore) startSharedLogs(ctx context.Context) (domain.LogHealth, error) {
	var h domain.LogHealth
	tx, err := s.logs.BeginTx(ctx, nil)
	if err != nil {
		return h, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE log_budget SET limit_bytes=CASE WHEN limit_bytes<? THEN limit_bytes ELSE ? END WHERE id=1`, s.logsLimit, s.logsLimit); err != nil {
		return h, err
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS log_nodes(instance_id TEXT PRIMARY KEY,running BIGINT NOT NULL)`); err != nil {
		return h, err
	}
	var running int
	err = tx.QueryRowContext(ctx, `SELECT running FROM log_nodes WHERE instance_id=?`, s.cluster.InstanceID).Scan(&running)
	if err == nil && running != 0 {
		h.UncleanShutdown = true
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO log_nodes VALUES(?,1) ON CONFLICT(instance_id) DO UPDATE SET running=1`, s.cluster.InstanceID); err != nil {
		return h, err
	}
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT health_json FROM log_health WHERE id=1`).Scan(&raw); err != nil {
		return h, err
	}
	var old domain.LogHealth
	if json.Unmarshal([]byte(raw), &old) == nil {
		h.UncleanShutdown = h.UncleanShutdown || old.UncleanShutdown
	}
	return h, tx.Commit()
}
func (s *SQLStore) finishSharedLogs(ctx context.Context) error {
	_, err := s.logs.ExecContext(ctx, `UPDATE log_nodes SET running=0 WHERE instance_id=?`, s.cluster.InstanceID)
	return err
}
