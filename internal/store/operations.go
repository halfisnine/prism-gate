package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func (s *SQLStore) PoolStats() (domain.PoolStatus, domain.PoolStatus) {
	makeStatus := func(db *database) domain.PoolStatus {
		v := db.Stats()
		return domain.PoolStatus{Open: v.OpenConnections, InUse: v.InUse, Maximum: v.MaxOpenConnections, WaitCount: v.WaitCount}
	}
	return makeStatus(s.config), makeStatus(s.logs)
}
func (s *SQLStore) Heartbeat(ctx context.Context, node domain.NodeStatus) ([]domain.NodeStatus, error) {
	if !s.Shared() {
		return nil, errors.New("cluster mode required")
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return nil, err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM cluster_nodes WHERE sampled_ns<=?`, now.Add(-90*time.Second).UnixNano()); err != nil {
		return nil, err
	}
	var count int
	var existing bool
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cluster_nodes`).Scan(&count); err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cluster_nodes WHERE instance_id=?)`, s.cluster.InstanceID).Scan(&existing); err != nil {
		return nil, err
	}
	if count >= 64 && !existing {
		return nil, errors.New("cluster summary capacity reached")
	}
	node.InstanceID = s.cluster.InstanceID
	node.SampledAt = now.Format(time.RFC3339Nano)
	raw, _ := json.Marshal(node)
	if _, err = tx.ExecContext(ctx, `INSERT INTO cluster_nodes(instance_id,sampled_ns,summary_json) VALUES(?,?,?) ON CONFLICT(instance_id) DO UPDATE SET sampled_ns=excluded.sampled_ns,summary_json=excluded.summary_json`, node.InstanceID, now.UnixNano(), string(raw)); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT summary_json FROM cluster_nodes ORDER BY instance_id LIMIT 64`)
	if err != nil {
		return nil, err
	}
	out := []domain.NodeStatus{}
	for rows.Next() {
		var raw string
		var next domain.NodeStatus
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &next); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, next)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}
