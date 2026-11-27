package store

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

type ClusterStatus struct {
	Mode            string `json:"mode"`
	ClusterID       string `json:"cluster_id,omitempty"`
	InstanceID      string `json:"instance_id,omitempty"`
	AuthEpoch       int64  `json:"auth_epoch,omitempty"`
	Maintenance     bool   `json:"maintenance"`
	IdentityMatches bool   `json:"identity_matches"`
}

func (s *SQLStore) Shared() bool { return s.cluster != nil }
func (s *SQLStore) registerCluster(ctx context.Context) error {
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, _ := json.Marshal(s.cluster.Credentials)
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO cluster_auth(id,cluster_id,auth_epoch,credentials_json,master_id,maintenance) VALUES(1,?,?,?,?,0)`, s.cluster.ClusterID, s.cluster.AuthEpoch, string(raw), s.cluster.MasterID); err != nil {
		return err
	}
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *SQLStore) checkClusterTx(ctx context.Context, tx *dbTx, allowMaintenance bool) error {
	if s.cluster == nil {
		return nil
	}
	var replica bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_is_in_recovery()`).Scan(&replica); err != nil {
		return err
	}
	if replica {
		return errors.New("writable postgres primary required")
	}
	var id, raw, master string
	var epoch int64
	var maintenance int
	if err := tx.QueryRowContext(ctx, `SELECT cluster_id,auth_epoch,credentials_json,master_id,maintenance FROM cluster_auth WHERE id=1`).Scan(&id, &epoch, &raw, &master, &maintenance); err != nil {
		return err
	}
	var hashes [3]string
	if json.Unmarshal([]byte(raw), &hashes) != nil {
		return ErrClusterMismatch
	}
	matches := id == s.cluster.ClusterID && epoch == s.cluster.AuthEpoch && master == s.cluster.MasterID
	for i, v := range hashes {
		matches = matches && subtle.ConstantTimeCompare([]byte(v), []byte(s.cluster.Credentials[i])) == 1
	}
	if !matches {
		return ErrClusterMismatch
	}
	if maintenance != 0 && !allowMaintenance {
		return ErrMaintenance
	}
	return nil
}
func (s *SQLStore) ClusterStatus(ctx context.Context) (ClusterStatus, error) {
	if s.cluster == nil {
		return ClusterStatus{Mode: "standalone", IdentityMatches: true}, nil
	}
	status := ClusterStatus{Mode: "cluster", ClusterID: s.cluster.ClusterID, InstanceID: s.cluster.InstanceID}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return status, err
	}
	defer tx.Rollback()
	var maintenance int
	if err = tx.QueryRowContext(ctx, `SELECT auth_epoch,maintenance FROM cluster_auth WHERE id=1`).Scan(&status.AuthEpoch, &maintenance); err != nil {
		return status, err
	}
	status.Maintenance = maintenance != 0
	status.IdentityMatches = s.checkClusterTx(ctx, tx, true) == nil
	return status, tx.Commit()
}

// Maintenance operations are local CLI/database-authorized; normal admin HTTP
// cannot rotate the very credential which authenticates its request.
func (s *SQLStore) SetMaintenance(ctx context.Context, expected int64, enabled bool) error {
	if s.cluster == nil {
		return errors.New("cluster mode required")
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, master string
	var epoch int64
	if err = tx.QueryRowContext(ctx, `SELECT cluster_id,master_id,auth_epoch FROM cluster_auth WHERE id=1`).Scan(&id, &master, &epoch); err != nil {
		return err
	}
	if id != s.cluster.ClusterID || master != s.cluster.MasterID {
		return ErrClusterMismatch
	}
	if epoch != expected {
		return domain.ErrConflict
	}
	if !enabled {
		if err = s.checkClusterTx(ctx, tx, true); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE cluster_auth SET maintenance=? WHERE id=1`, enabled); err != nil {
		return err
	}
	if err = appendAudit(ctx, tx, domain.AuditEvent{Action: domain.AuditMaintenance, EntityID: "cluster", Details: domain.AuditDetails{AuthEpoch: epoch, Maintenance: &enabled}}); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *SQLStore) RotateCredentials(ctx context.Context, expected int64, hashes [3]string) error {
	if s.cluster == nil || expected < 1 || expected >= domain.MaxRevision {
		return domain.ErrConflict
	}
	for i, h := range hashes {
		if len(h) != 64 {
			return errors.New("invalid credential digests")
		}
		for j := 0; j < i; j++ {
			if h == hashes[j] {
				return errors.New("credential digests must be distinct")
			}
		}
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var maintenance int
	var epoch int64
	var id, master string
	if err = tx.QueryRowContext(ctx, `SELECT cluster_id,master_id,auth_epoch,maintenance FROM cluster_auth WHERE id=1`).Scan(&id, &master, &epoch, &maintenance); err != nil {
		return err
	}
	if id != s.cluster.ClusterID || master != s.cluster.MasterID {
		return ErrClusterMismatch
	}
	if epoch != expected {
		return domain.ErrConflict
	}
	if maintenance == 0 {
		return errors.New("rotation requires maintenance and external node drain")
	}
	raw, _ := json.Marshal(hashes)
	if _, err = tx.ExecContext(ctx, `UPDATE cluster_auth SET auth_epoch=auth_epoch+1,credentials_json=? WHERE id=1 AND auth_epoch=?`, string(raw), expected); err != nil {
		return err
	}
	if err = appendAudit(ctx, tx, domain.AuditEvent{Action: domain.AuditRotate, EntityID: "cluster", Details: domain.AuditDetails{AuthEpoch: epoch + 1}}); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *SQLStore) ActiveVersionAuthoritative(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, false); err != nil {
		return 0, err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, `SELECT active_version_id FROM app_meta WHERE id=1`).Scan(&id); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (s *SQLStore) DatabaseTLS() bool { return s.databaseTLS }

func (s *SQLStore) RuntimeVersion(ctx context.Context) (int64, error) {
	var id int64
	err := s.config.QueryRowContext(ctx, `SELECT active_version_id FROM app_meta WHERE id=1`).Scan(&id)
	return id, err
}
