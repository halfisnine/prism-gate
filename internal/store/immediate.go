package store

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
)

type immediateKey struct{}
type immediateScope struct {
	source  domain.VersionID
	maximum int
	prepare func(domain.BusinessConfig) (func(domain.VersionID), error)
	preview bool
}

// WithImmediate selects the active configuration as the edit base. This private
// server context cannot be selected through arbitrary business JSON fields.
func WithImmediate(ctx context.Context, maximum int, prepare func(domain.BusinessConfig) (func(domain.VersionID), error)) context.Context {
	return context.WithValue(ctx, immediateKey{}, &immediateScope{maximum: maximum, prepare: prepare})
}
func Immediate(ctx context.Context) bool {
	scope, ok := ctx.Value(immediateKey{}).(*immediateScope)
	return ok && scope != nil
}
func WithLegacy(ctx context.Context) context.Context {
	return context.WithValue(ctx, immediateKey{}, false)
}
func WithCandidate(ctx context.Context) context.Context {
	return context.WithValue(ctx, immediateKey{}, &immediateScope{preview: true})
}

func (s *SQLStore) mutateImmediate(ctx context.Context, expected domain.DraftRevision, scope *immediateScope, mutate func(*domain.BusinessConfig, *dbTx) ([]domain.AuditEvent, error)) (domain.Draft, error) {
	var out domain.Draft
	if expected < 1 || int64(expected) >= domain.MaxRevision {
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
	var active domain.VersionID
	var activeRaw, legacyRaw string
	var legacyRev domain.DraftRevision
	var legacyBase domain.VersionID
	if err = tx.QueryRowContext(ctx, `SELECT v.id,v.config_json,d.revision,d.base_version_id,d.config_json FROM app_meta a JOIN config_versions v ON v.id=a.active_version_id JOIN config_drafts d ON d.id=1 WHERE a.id=1`).Scan(&active, &activeRaw, &legacyRev, &legacyBase, &legacyRaw); err != nil {
		return out, err
	}
	if expected != domain.DraftRevision(active) {
		return out, domain.ErrConflict
	}
	before, err := domain.DecodeConfig([]byte(activeRaw))
	if err != nil {
		return out, err
	}
	out = domain.Draft{Revision: expected, BaseVersionID: active}
	out.Config, err = domain.DecodeConfig([]byte(activeRaw))
	if err != nil {
		return out, err
	}
	// Retired bindings belong to retained versions, not to a new live version.
	// Normalize old active snapshots as well as newly retired/replaced members.
	pruneRetiredBindings(&out.Config)
	events, err := mutate(&out.Config, tx)
	if errors.Is(err, domain.ErrNoChange) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	pruneRetiredBindings(&out.Config)
	if scope.preview {
		return out, nil
	}
	if len(events) == 0 || len(events) > domain.MaxModels+domain.MaxIPs+domain.MaxImportItems+1 {
		return out, errors.New("immediate edit requires bounded audit events")
	}
	domain.AssignRouteIdentities(&out.Config, before, active)
	domain.ReconcilePricingReview(&before, &out.Config)
	if err = domain.ValidateConfig(out.Config, scope.maximum); err != nil {
		return out, err
	}
	if scope.source == 0 && equalJSON(before, out.Config) {
		return domain.Draft{Revision: expected, BaseVersionID: active, Config: before}, nil
	}
	if scope.prepare == nil {
		return out, errors.New("activation requires snapshot preparation")
	}
	finish, err := scope.prepare(out.Config)
	if err != nil {
		return out, err
	}
	defer func() { finish(0) }()
	encoded, err := json.Marshal(out.Config)
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE config_drafts SET revision=revision+1,base_version_id=?,config_json=? WHERE id=1`, active, string(encoded)); err != nil {
		return out, err
	}
	summary := domain.ChangeSummary(before, out.Config)
	result, err := s.publishConfigTx(tx, ctx, domain.PublishRequest{ExpectedDraftRevision: legacyRev + 1, ExpectedActiveVersion: active, Note: summary, SourceVersion: scope.source}, out.Config, scope.maximum)
	if err != nil {
		return out, err
	}
	// Legacy pending data stays intact and never becomes the input to a live edit.
	var baseRaw string
	// Read through this transaction (SQLite's connection is occupied here).
	if err = tx.QueryRowContext(ctx, `SELECT config_json FROM config_versions WHERE id=?`, legacyBase).Scan(&baseRaw); err != nil {
		return out, err
	}
	base, err := domain.DecodeConfig([]byte(baseRaw))
	if err != nil {
		return out, err
	}
	legacy, err := domain.DecodeConfig([]byte(legacyRaw))
	if err != nil {
		return out, err
	}
	if len(domain.Differences(base, legacy)) > 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE config_drafts SET base_version_id=?,config_json=? WHERE id=1`, legacyBase, legacyRaw); err != nil {
			return out, err
		}
	}
	nameAuditEvents(events, auditEntityNames(before), auditEntityNames(out.Config))
	for _, event := range events {
		event.VersionID = result.VersionID
		event.DraftRevision = result.Draft.Revision
		if err = appendAudit(ctx, tx, event); err != nil {
			return out, err
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.Draft{}, domain.ErrStateUncertain
	}
	finish(result.VersionID)
	finish = func(domain.VersionID) {}
	return domain.Draft{Revision: domain.DraftRevision(result.VersionID), BaseVersionID: result.VersionID, Config: out.Config}, nil
}

// RestoreImmediate creates a new active version without changing Key state or the retained legacy draft.
func (s *SQLStore) RestoreImmediate(ctx context.Context, expected domain.DraftRevision, source domain.VersionID) (domain.Draft, error) {
	scope, ok := ctx.Value(immediateKey{}).(*immediateScope)
	if !ok {
		return domain.Draft{}, domain.ErrConflict
	}
	copyScope := *scope
	copyScope.source = source
	ctx = context.WithValue(ctx, immediateKey{}, &copyScope)
	return s.mutateDraftTx(ctx, expected, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		released, err := resourcesReleased(ctx, tx, source)
		if err != nil {
			return nil, err
		}
		if released {
			return nil, domain.Invalid("source_version", "resources_released")
		}
		var raw string
		if err = tx.QueryRowContext(ctx, `SELECT config_json FROM config_versions WHERE id=?`, source).Scan(&raw); err != nil {
			return nil, err
		}
		*c, err = domain.DecodeConfig([]byte(raw))
		return []domain.AuditEvent{{Action: domain.AuditRollback, EntityID: "config"}}, err
	})
}

func pruneRetiredBindings(c *domain.BusinessConfig) {
	members := make(map[string]string, len(c.Keys))
	for _, k := range c.Keys {
		members[k.ID] = k.ChannelID
	}
	for i := range c.Channels {
		ch := &c.Channels[i]
		for key := range ch.IPRewrite.Bindings {
			if members[key] != ch.ID {
				delete(ch.IPRewrite.Bindings, key)
			}
		}
	}
}
