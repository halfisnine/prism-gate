package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
)

// Repository is independent of the SQL dialect. Cluster storage will implement
// this boundary plus the transactional revision operations introduced in phase 2.
type Repository interface {
	ResolveSecret(context.Context, string, string) (string, error)
	VersionConfig(context.Context, domain.VersionID) (string, error)
	DraftDifference(context.Context) (domain.DraftDifference, error)
	PublishConfig(context.Context, domain.PublishRequest, domain.BusinessConfig, int) (domain.PublicationResult, error)
	DiscardDraft(context.Context, domain.DiscardRequest) (domain.Draft, error)
	ReadState(context.Context, string) (domain.KeyState, error)
	ChangeState(context.Context, string, domain.StateRevision, bool, string, bool) (domain.KeyState, error)
	WriteModel(context.Context, string, domain.ModelWrite) (domain.Draft, error)
	DeleteModel(context.Context, string, domain.DraftRevision) (domain.Draft, error)
	Models(context.Context, string, string, int, int, domain.DraftRevision) (domain.ModelPage, error)
	WritePrices(context.Context, domain.PricesWrite) (domain.Draft, error)
	PreviewPrices(context.Context, domain.BatchPriceRequest) (domain.BatchPriceResult, error)
	ApplyPrices(context.Context, domain.BatchPriceRequest) (domain.BatchPriceResult, error)
	WriteChannel(context.Context, string, domain.ChannelWrite, int) (domain.Draft, error)
	DeleteChannel(context.Context, string, domain.DraftRevision) (domain.Draft, error)
	ImportKeys(context.Context, domain.KeyImport) (domain.ImportResult, error)
	EditKey(context.Context, string, domain.KeyEdit) (domain.Draft, error)
	RetireKey(context.Context, string, domain.DraftRevision) (domain.RetirementResult, error)
	ReplaceKey(context.Context, string, domain.KeyReplace) (domain.ReplacementResult, error)
	Keys(context.Context, string, string, string, domain.PageQuery) (domain.KeyPage, error)
	Draft(context.Context) (domain.Draft, error)
	MutateDraft(context.Context, domain.DraftRevision, func(*domain.BusinessConfig) ([]domain.AuditEvent, error)) (domain.Draft, error)
	Audits(context.Context, domain.PageQuery) (domain.AuditPage, error)
	Releases(context.Context, int64, int) (domain.ReleasePage, error)
	ActiveVersion(context.Context) (int64, error)
	Ping(context.Context) error
	Close() error
}
