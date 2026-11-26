package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
)

// Repository is independent of the SQL dialect. Cluster storage will implement
// this boundary plus the transactional revision operations introduced in phase 2.
type Repository interface {
	Draft(context.Context) (domain.Draft, error)
	MutateDraft(context.Context, domain.DraftRevision, func(*domain.BusinessConfig) ([]domain.AuditEvent, error)) (domain.Draft, error)
	Audits(context.Context, domain.PageQuery) (domain.AuditPage, error)
	Releases(context.Context, int64, int) (domain.ReleasePage, error)
	ActiveVersion(context.Context) (int64, error)
	Ping(context.Context) error
	Close() error
}
