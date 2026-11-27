package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

var ErrAffinityCapacity = errors.New("response affinity capacity exhausted")
var ErrAffinityCollision = errors.New("response ID already belongs to a different route")
var ErrAffinityExpired = errors.New("response affinity expired")

func (s *SQLStore) ResponseAffinity(ctx context.Context, p domain.Protocol, slot, hash string, now time.Time) (domain.ResponseAffinity, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var a domain.ResponseAffinity
	var raw string
	err := s.config.QueryRowContext(ctx, `SELECT affinity_json FROM response_affinities WHERE protocol=? AND upstream_slot=? AND response_hash=?`, p, slot, hash).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return a, domain.ErrNotFound
	}
	if err != nil {
		return a, err
	}
	if err = json.Unmarshal([]byte(raw), &a); err != nil {
		return a, err
	}
	if !now.Before(a.ExpiresAt) {
		return a, ErrAffinityExpired
	}
	return a, nil
}
func (s *SQLStore) SaveResponseAffinity(ctx context.Context, a domain.ResponseAffinity, capacity int) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if capacity < 1 || len(a.ResponseHash) != 64 || a.RouteIdentityID == "" || a.KeyID == "" || !a.ExpiresAt.After(a.CreatedAt) {
		return errors.New("invalid affinity")
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return err
	}
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT affinity_json FROM response_affinities WHERE protocol=? AND upstream_slot=? AND response_hash=?`, a.Protocol, a.UpstreamSlot, a.ResponseHash).Scan(&raw)
	if err == nil {
		var old domain.ResponseAffinity
		if err = json.Unmarshal([]byte(raw), &old); err != nil {
			return err
		}
		if a.CreatedAt.Before(old.ExpiresAt) {
			old.CreatedAt = a.CreatedAt
			old.ExpiresAt = a.ExpiresAt
			if old != a {
				return ErrAffinityCollision
			}
			return tx.Commit() // repeated SSE ID does not extend retention
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM response_affinities WHERE expires_at<=?`, a.CreatedAt.UnixNano()); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM response_affinities`).Scan(&count); err != nil {
		return err
	}
	if count >= capacity {
		return ErrAffinityCapacity
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO response_affinities(protocol,upstream_slot,response_hash,key_id,expires_at,affinity_json) VALUES(?,?,?,?,?,?)`, a.Protocol, a.UpstreamSlot, a.ResponseHash, a.KeyID, a.ExpiresAt.UnixNano(), string(data))
	if err != nil {
		return err
	}
	return tx.Commit()
}
