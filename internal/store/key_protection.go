package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"time"
)

func migrateKeyProtection(ctx context.Context, tx *dbTx) error {
	exists := false
	if tx.pg {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='key_states' AND column_name='prevent_auto_disable')`).Scan(&exists); err != nil {
			return err
		}
	} else {
		rows, err := tx.QueryContext(ctx, `PRAGMA table_info(key_states)`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var cid, notnull, pk int
			var name, kind string
			var value any
			if err = rows.Scan(&cid, &name, &kind, &notnull, &value, &pk); err != nil {
				rows.Close()
				return err
			}
			if name == "prevent_auto_disable" {
				exists = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
	}
	if !exists {
		_, err := tx.ExecContext(ctx, `ALTER TABLE key_states ADD COLUMN prevent_auto_disable INTEGER NOT NULL DEFAULT 0 CHECK(prevent_auto_disable IN (0,1))`)
		return err
	}
	return nil
}

func (s *SQLStore) SetKeyProtection(ctx context.Context, id string, expected domain.StateRevision, protect bool) (domain.KeyState, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out domain.KeyState
	if !domain.ValidID(id) || expected < 1 || int64(expected) >= domain.MaxRevision {
		return out, domain.ErrConflict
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
	if before.Revision != expected {
		return before, domain.ErrConflict
	}
	if before.PreventAutoDisable == protect {
		return before, nil
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `UPDATE key_states SET prevent_auto_disable=?,revision=revision+1,updated_at=? WHERE key_id=? AND revision=?`, protect, stamp, id, expected)
	if err != nil {
		return out, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return out, err
	}
	if n != 1 {
		return out, domain.ErrConflict
	}
	out = before
	out.PreventAutoDisable = protect
	out.Revision++
	out.UpdatedAt = stamp
	if err = appendAudit(ctx, tx, domain.AuditEvent{Action: domain.AuditKeyProtection, EntityID: id, StateRevision: out.Revision, Details: domain.AuditDetails{BeforeProtection: &before.PreventAutoDisable, AfterProtection: &protect}}); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
