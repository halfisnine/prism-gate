package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"time"
)

func (s *SQLStore) VersionConfig(ctx context.Context, id domain.VersionID) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var raw string
	err := s.config.QueryRowContext(ctx, `SELECT config_json FROM config_versions WHERE id=?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return raw, err
}
func (s *SQLStore) DraftDifference(ctx context.Context) (domain.DraftDifference, error) {
	return s.draftDifference(ctx, false)
}
func (s *SQLStore) DraftDifferenceValues(ctx context.Context) (domain.DraftDifference, error) {
	return s.draftDifference(ctx, true)
}
func (s *SQLStore) draftDifference(ctx context.Context, values bool) (domain.DraftDifference, error) {
	var out domain.DraftDifference
	tx, err := s.config.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var oldRaw, newRaw string
	if err = tx.QueryRowContext(ctx, `SELECT d.revision,v.id,v.config_json,d.config_json FROM config_drafts d JOIN app_meta a ON a.id=1 JOIN config_versions v ON v.id=a.active_version_id WHERE d.id=1`).Scan(&out.DraftRevision, &out.ActiveVersion, &oldRaw, &newRaw); err != nil {
		return out, err
	}
	old, err := domain.DecodeConfig([]byte(oldRaw))
	if err != nil {
		return out, err
	}
	next, err := domain.DecodeConfig([]byte(newRaw))
	if err != nil {
		return out, err
	}
	if values {
		out.Changes = domain.DifferencesWithValues(old, next)
	} else {
		out.Changes = domain.Differences(old, next)
	}
	return out, nil
}
func (s *SQLStore) PublishConfig(ctx context.Context, req domain.PublishRequest, candidate domain.BusinessConfig, maxSeconds int) (domain.PublicationResult, error) {
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return domain.PublicationResult{}, err
	}
	defer tx.Rollback()
	result, err := s.publishConfigTx(tx, ctx, req, candidate, maxSeconds)
	if err != nil {
		return result, err
	}
	if err = tx.Commit(); err != nil {
		return domain.PublicationResult{}, err
	}
	return result, nil
}
func (s *SQLStore) publishConfigTx(ctxTx *dbTx, ctx context.Context, req domain.PublishRequest, candidate domain.BusinessConfig, maxSeconds int) (domain.PublicationResult, error) {
	if !domain.FailoverSupported && candidate.HasFailover() {
		return domain.PublicationResult{}, domain.ErrFailoverUnsupported
	}
	var result domain.PublicationResult
	if req.ExpectedDraftRevision < 1 || int64(req.ExpectedDraftRevision) >= domain.MaxRevision || req.ExpectedActiveVersion < 1 || int64(req.ExpectedActiveVersion) >= domain.MaxRevision {
		return result, domain.ErrConflict
	}
	if len(req.Note) > 1024 || req.Note != "" && !domain.ValidName(req.Note, 1024) {
		return result, domain.Invalid("note", "invalid")
	}
	if err := domain.ValidateConfig(candidate, maxSeconds); err != nil {
		return result, err
	}
	tx := ctxTx
	var err error
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return result, err
	}
	var revision domain.DraftRevision
	var active domain.VersionID
	var expectedRaw string
	if err = tx.QueryRowContext(ctx, `SELECT d.revision,a.active_version_id,d.config_json FROM config_drafts d JOIN app_meta a ON a.id=1 WHERE d.id=1`).Scan(&revision, &active, &expectedRaw); err != nil {
		return result, err
	}
	if revision != req.ExpectedDraftRevision || active != req.ExpectedActiveVersion {
		return result, domain.ErrConflict
	}
	if req.SourceVersion != 0 {
		if req.SourceVersion < 1 || int64(req.SourceVersion) > domain.MaxRevision {
			return result, domain.Invalid("source_version", "invalid")
		}
		if err = tx.QueryRowContext(ctx, `SELECT config_json FROM config_versions WHERE id=?`, req.SourceVersion).Scan(&expectedRaw); errors.Is(err, sql.ErrNoRows) {
			return result, domain.ErrNotFound
		} else if err != nil {
			return result, err
		}
	}
	expected, err := domain.DecodeConfig([]byte(expectedRaw))
	if err != nil {
		return result, err
	}
	if req.SourceVersion != 0 {
		released, e := resourcesReleased(ctx, tx, req.SourceVersion)
		if e != nil {
			return result, e
		}
		if released {
			return result, domain.Invalid("source_version", "resources_released")
		}
	}
	var activeRaw string
	if err = tx.QueryRowContext(ctx, `SELECT config_json FROM config_versions WHERE id=?`, active).Scan(&activeRaw); err != nil {
		return result, err
	}
	activeConfig, err := domain.DecodeConfig([]byte(activeRaw))
	if err != nil {
		return result, err
	}
	if Immediate(ctx) {
		pruneRetiredBindings(&expected)
	}
	domain.AssignRouteIdentities(&expected, activeConfig, active)
	domain.AssignRouteIdentities(&candidate, activeConfig, active)
	if Immediate(ctx) && req.SourceVersion != 0 {
		// Immediate restore reconciles derived pricing review state against the
		// active mapping. Compare the historical source using the same derivation
		// without rewriting that source or relaxing revision checks.
		domain.ReconcilePricingReview(&activeConfig, &expected)
	}
	encoded, err := json.Marshal(candidate)
	if err != nil {
		return result, err
	}
	if !equalJSON(expected, candidate) {
		return result, domain.ErrConflict
	}
	for _, key := range candidate.Keys {
		var found bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM key_secrets WHERE id=? AND channel_id=? AND secret_ref=?)`, key.ID, key.ChannelID, key.SecretRef).Scan(&found); err != nil {
			return result, err
		}
		if !found {
			return result, domain.Invalid("secret_ref", "not_found")
		}
	}
	for _, ch := range candidate.Channels {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO route_identities(id,channel_id,fingerprint) VALUES(?,?,?)`, ch.RouteIdentityID, ch.ID, domain.RouteFingerprint(ch)); err != nil {
			return result, err
		}
		for key, ip := range ch.IPRewrite.Bindings {
			var found bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM key_secrets WHERE id=? AND channel_id=?)`, key, ch.ID).Scan(&found); err != nil {
				return result, err
			}
			if !found {
				return result, domain.Invalid("ip_bindings", "unknown_key")
			}
			if err = reserveIP(ctx, tx, ch.ID, ip, key); err != nil {
				return result, err
			}
		}
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO config_versions(created_at,note,config_json) VALUES(?,?,?) RETURNING id`, time.Now().UTC().Format(time.RFC3339Nano), req.Note, string(encoded)).Scan(&id)
	if err != nil {
		return result, err
	}
	if err = recordVersion(ctx, tx, domain.VersionID(id), candidate); err != nil {
		return result, err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return result, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE version_lifetimes SET retired_ns=?,retain_until=? + max_seconds*1000000000 WHERE version_id=? AND retired_ns=0`, now.UnixNano(), now.Add(RetirementMargin).UnixNano(), active); err != nil {
		return result, err
	}
	result.VersionID = domain.VersionID(id)
	result.SourceVersion = req.SourceVersion
	changed, err := tx.ExecContext(ctx, `UPDATE app_meta SET active_version_id=? WHERE id=1 AND active_version_id=?`, id, active)
	if err != nil {
		return result, err
	}
	n, err := changed.RowsAffected()
	if err != nil || n != 1 {
		if err != nil {
			return result, err
		}
		return result, domain.ErrConflict
	}
	changed, err = tx.ExecContext(ctx, `UPDATE config_drafts SET revision=revision+1,base_version_id=?,config_json=? WHERE id=1 AND revision=?`, id, string(encoded), revision)
	if err != nil {
		return result, err
	}
	n, err = changed.RowsAffected()
	if err != nil || n != 1 {
		if err != nil {
			return result, err
		}
		return result, domain.ErrConflict
	}
	action := domain.AuditPublish
	if req.SourceVersion != 0 {
		action = domain.AuditRollback
	}
	if err = appendAudit(ctx, tx, domain.AuditEvent{Action: action, EntityID: "config", VersionID: result.VersionID, DraftRevision: revision + 1, Details: domain.AuditDetails{PreviousVersion: active, SourceVersion: req.SourceVersion}}); err != nil {
		return result, err
	}
	result.Draft = domain.Draft{Revision: revision + 1, BaseVersionID: result.VersionID, Config: candidate}
	return result, nil
}
func (s *SQLStore) DiscardDraft(ctx context.Context, req domain.DiscardRequest) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.ExpectedDraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		var id domain.VersionID
		var raw string
		if err := tx.QueryRowContext(ctx, `SELECT v.id,v.config_json FROM app_meta a JOIN config_versions v ON v.id=a.active_version_id WHERE a.id=1`).Scan(&id, &raw); err != nil {
			return nil, err
		}
		if id != req.ExpectedActiveVersion {
			return nil, domain.ErrConflict
		}
		active, err := domain.DecodeConfig([]byte(raw))
		if err != nil {
			return nil, err
		}
		*c = active
		if _, err = tx.ExecContext(ctx, `UPDATE config_drafts SET base_version_id=? WHERE id=1`, id); err != nil {
			return nil, err
		}
		return []domain.AuditEvent{{Action: domain.AuditDiscard, EntityID: "config", VersionID: id}}, nil
	})
}
