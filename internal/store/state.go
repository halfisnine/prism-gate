package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"time"
)

func readState(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (domain.KeyState, error) {
	state := domain.KeyState{KeyID: id}
	err := q.QueryRowContext(ctx, `SELECT enabled,revision,reason,updated_at,prevent_auto_disable FROM key_states WHERE key_id=?`, id).Scan(&state.Enabled, &state.Revision, &state.Reason, &state.UpdatedAt, &state.PreventAutoDisable)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return state, err
}
func (s *SQLStore) ReadState(ctx context.Context, id string) (domain.KeyState, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return readState(ctx, s.config, id)
}
func (s *SQLStore) ChangeState(ctx context.Context, id string, expected domain.StateRevision, enabled bool, reason string, quota bool) (domain.KeyState, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out domain.KeyState
	if !domain.ValidID(id) || expected < 1 || int64(expected) >= domain.MaxRevision {
		return out, domain.ErrConflict
	}
	if len(reason) > 1024 {
		return out, domain.Invalid("reason", "too_long")
	}
	if quota && (enabled || reason == "") {
		return out, domain.Invalid("quota", "invalid")
	}
	if enabled {
		reason = ""
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return out, err
	}
	before, err := readState(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if before.Revision != expected || quota && !before.Enabled {
		return out, domain.ErrConflict
	}
	if quota && before.PreventAutoDisable {
		return before, nil
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE key_states SET enabled=?,revision=revision+1,reason=?,updated_at=? WHERE key_id=? AND revision=? AND (?=0 OR enabled=1)`, enabled, reason, stamp, id, expected, quota)
	if err != nil {
		return out, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return out, err
	}
	if n != 1 {
		return out, domain.ErrConflict
	}
	out = domain.KeyState{KeyID: id, Enabled: enabled, Revision: expected + 1, Reason: reason, UpdatedAt: stamp, PreventAutoDisable: before.PreventAutoDisable}
	action := domain.AuditDisable
	if enabled {
		action = domain.AuditEnable
	}
	if err = appendAudit(ctx, tx, domain.AuditEvent{Action: action, EntityID: id, StateRevision: out.Revision, Details: domain.AuditDetails{BeforeEnabled: &before.Enabled, AfterEnabled: &out.Enabled}}); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return out, nil
}
