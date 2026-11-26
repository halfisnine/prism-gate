package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
)

// Repository is independent of the SQL dialect. Cluster storage will implement
// this boundary plus the transactional revision operations introduced in phase 2.
type Repository interface {
	WriteChannel(context.Context, string, domain.ChannelWrite, int) (domain.Draft, error)
	DeleteChannel(context.Context, string, domain.DraftRevision) (domain.Draft, error)
	ImportKeys(context.Context, domain.KeyImport) (domain.ImportResult, error)
	EditKey(context.Context, string, domain.KeyEdit) (domain.Draft, error)
	RetireKey(context.Context, string, domain.DraftRevision) (domain.RetirementResult, error)
	ReplaceKey(context.Context, string, domain.KeyReplace) (domain.ReplacementResult, error)
	Keys(context.Context, string, string, domain.PageQuery) (domain.KeyPage, error)
	Draft(context.Context) (domain.Draft, error)
	MutateDraft(context.Context, domain.DraftRevision, func(*domain.BusinessConfig) ([]domain.AuditEvent, error)) (domain.Draft, error)
	Audits(context.Context, domain.PageQuery) (domain.AuditPage, error)
	Releases(context.Context, int64, int) (domain.ReleasePage, error)
	ActiveVersion(context.Context) (int64, error)
	Ping(context.Context) error
	Close() error
}
