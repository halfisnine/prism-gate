package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"time"
)

// Repository is independent of the SQL dialect. Cluster storage will implement
// this boundary plus the transactional revision operations introduced in phase 2.
type Repository interface {
	RequestLogRetentionDays(context.Context) (int, error)
	StartDiagnostics(context.Context, int64, int64) error
	WriteDiagnostics(context.Context, []domain.Diagnostic) error
	CleanupDiagnostics(context.Context, time.Time) (int, error)
	Diagnostics(context.Context, string) ([]domain.Diagnostic, error)
	DiagnosticBody(context.Context, string, int, string) ([]byte, error)
	DiagnosticPreview(context.Context, string, int) (domain.DiagnosticPreviewResult, error)
	WriteQualitySource(context.Context, string, domain.QualitySourceWrite) (domain.Draft, error)
	ResolveQualityHeaders(context.Context, string, string) (map[string]string, error)
	SaveQualitySnapshot(context.Context, string, domain.DraftRevision, string, int, int64, domain.QualitySnapshot) (domain.QualitySnapshot, error)
	QualitySnapshot(context.Context, string, string, int) (domain.QualitySnapshot, error)
	RecordAdminLogin(context.Context, string) error
	PreviewMappingBatch(context.Context, domain.MappingBatchRequest) (domain.MappingBatchResult, error)
	ApplyMappingBatch(context.Context, domain.MappingBatchRequest) (domain.Draft, error)
	PreviewFormalBatch(context.Context, domain.FormalBatchRequest) (domain.MappingBatchResult, error)
	ApplyFormalBatch(context.Context, domain.FormalBatchRequest) (domain.Draft, error)
	SavePricingSnapshot(context.Context, string, domain.DraftRevision, string, domain.PricingResult) (domain.PricingResult, error)
	PricingSnapshot(context.Context, string, string) (domain.PricingResult, error)
	WritePricingExport(context.Context, domain.PricingExportWrite) (domain.Draft, error)
	WritePricingSource(context.Context, string, domain.PricingSourceWrite) (domain.Draft, error)
	ResolvePricingHeaders(context.Context, string, string) (map[string]string, error)
	WriteReference(context.Context, string, domain.ReferenceWrite) (domain.Draft, error)
	CleanupAudits(context.Context, time.Time) (int64, error)
	StorageBytes(context.Context) (int64, error)
	PoolStats() (domain.PoolStatus, domain.PoolStatus)
	Heartbeat(context.Context, domain.NodeStatus) ([]domain.NodeStatus, error)

	AuthorizeTool(context.Context, domain.DraftRevision, string, string) error
	ClusterStatus(context.Context) (ClusterStatus, error)
	DatabaseTLS() bool
	RuntimeVersion(context.Context) (int64, error)
	CollectResources(context.Context, domain.DraftRevision, []domain.VersionID) (domain.ResourceCollection, error)
	VersionLifetimes(context.Context, domain.VersionID) ([]domain.VersionLifetime, error)
	IPReservations(context.Context, string) ([]domain.IPReservation, error)

	ResponseAffinity(context.Context, domain.Protocol, string, string, time.Time) (domain.ResponseAffinity, error)
	SaveResponseAffinity(context.Context, domain.ResponseAffinity, int) error
	StartLogs(context.Context, int64) (domain.LogHealth, error)
	WriteLogBatch(context.Context, domain.LogBatch) error
	FinishLogs(context.Context) error
	Logs(context.Context, domain.LogQuery) (domain.LogPage, error)
	LogDetail(context.Context, string, int, int) (domain.LogDetail, error)
	LogSnapshot(context.Context, string, string) (domain.FailureSnapshot, error)
	LogOverview(context.Context, string, string) (domain.LogOverview, error)
	ResolveSecret(context.Context, string, string) (string, error)
	VersionConfig(context.Context, domain.VersionID) (string, error)
	DraftDifference(context.Context) (domain.DraftDifference, error)
	DraftDifferenceValues(context.Context) (domain.DraftDifference, error)
	PublishConfig(context.Context, domain.PublishRequest, domain.BusinessConfig, int) (domain.PublicationResult, error)
	DiscardDraft(context.Context, domain.DiscardRequest) (domain.Draft, error)
	ReadState(context.Context, string) (domain.KeyState, error)
	ChangeState(context.Context, string, domain.StateRevision, bool, string, bool) (domain.KeyState, error)
	SetKeyProtection(context.Context, string, domain.StateRevision, bool) (domain.KeyState, error)
	WriteModel(context.Context, string, domain.ModelWrite) (domain.Draft, error)
	DeleteModel(context.Context, string, domain.DraftRevision) (domain.Draft, error)
	DeleteEntities(context.Context, string, domain.BatchDeleteRequest) (domain.Draft, error)
	RenameModels(context.Context, domain.BatchRenameRequest) (domain.Draft, error)
	Models(context.Context, string, string, int, int, domain.DraftRevision, string) (domain.ModelPage, error)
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
