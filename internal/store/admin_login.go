package store

import (
	"context"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// RecordAdminLogin appends only an authentication event. It never edits or
// activates a business configuration and is also available during maintenance.
func (s *SQLStore) RecordAdminLogin(ctx context.Context, clientIP string) error {
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return err
	}
	if err = appendAudit(ctx, tx, domain.AuditEvent{Action: domain.AuditAdminLogin, EntityID: "admin", Details: domain.AuditDetails{ClientIP: clientIP}}); err != nil {
		return err
	}
	return tx.Commit()
}
