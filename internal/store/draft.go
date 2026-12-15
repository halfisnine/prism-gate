package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// MutateDraft commits the draft and its audit events together. The callback must
// only operate on this transaction's in-memory configuration, never perform IO.
func (s *SQLStore) MutateDraft(ctx context.Context, expected domain.DraftRevision, mutate func(*domain.BusinessConfig) ([]domain.AuditEvent, error)) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, expected, func(c *domain.BusinessConfig, _ *dbTx) ([]domain.AuditEvent, error) { return mutate(c) })
}
func (s *SQLStore) mutateDraftTx(ctx context.Context, expected domain.DraftRevision, mutate func(*domain.BusinessConfig, *dbTx) ([]domain.AuditEvent, error)) (domain.Draft, error) {
	var d domain.Draft
	if scope, ok := ctx.Value(immediateKey{}).(*immediateScope); ok {
		return s.mutateImmediate(ctx, expected, scope, mutate)
	}
	if expected < 1 || int64(expected) >= domain.MaxRevision {
		return d, domain.ErrConflict
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return d, err
	}
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT revision,base_version_id,config_json FROM config_drafts WHERE id=1`).Scan(&d.Revision, &d.BaseVersionID, &raw); err != nil {
		return d, err
	}
	if d.Revision != expected {
		return d, domain.ErrConflict
	}
	d.Config, err = domain.DecodeConfig([]byte(raw))
	if err != nil {
		return d, err
	}
	beforeNames := auditEntityNames(d.Config)
	before, err := domain.DecodeConfig([]byte(raw))
	if err != nil {
		return d, err
	}
	events, err := mutate(&d.Config, tx)
	if errors.Is(err, domain.ErrNoChange) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if len(events) == 0 || len(events) > domain.MaxModels+domain.MaxIPs+domain.MaxImportItems+1 {
		return d, errors.New("draft mutation requires bounded audit events")
	}
	domain.ReconcilePricingReview(&before, &d.Config)
	nameAuditEvents(events, beforeNames, auditEntityNames(d.Config))
	encoded, err := json.Marshal(d.Config)
	if err != nil {
		return d, err
	}
	if len(encoded) > domain.MaxConfigBytes {
		return d, &domain.ValidationError{Fields: []domain.FieldError{{Field: "config", Code: "too_large"}}}
	}
	result, err := tx.ExecContext(ctx, `UPDATE config_drafts SET revision=revision+1,config_json=? WHERE id=1 AND revision=?`, string(encoded), expected)
	if err != nil {
		return d, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return d, err
	}
	if count != 1 {
		return d, domain.ErrConflict
	}
	d.Revision++
	if err = tx.QueryRowContext(ctx, `SELECT base_version_id FROM config_drafts WHERE id=1`).Scan(&d.BaseVersionID); err != nil {
		return d, err
	}
	for _, event := range events {
		if event.DraftRevision == 0 {
			event.DraftRevision = d.Revision
		}
		if err = appendAudit(ctx, tx, event); err != nil {
			return d, err
		}
	}
	if err = tx.Commit(); err != nil {
		return d, err
	}
	return d, nil
}
func appendAudit(ctx context.Context, tx *dbTx, event domain.AuditEvent) error {
	if err := nameAuditInTransaction(ctx, tx, &event); err != nil {
		return err
	}
	if err := event.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	stamp := time.Now().UTC()
	_, err = tx.ExecContext(ctx, `INSERT INTO operation_audits(created_at,created_ns,event_json) VALUES (?,?,?)`, stamp.Format(time.RFC3339Nano), stamp.UnixNano(), string(raw))
	return err
}
func (s *SQLStore) Audits(ctx context.Context, q domain.PageQuery) (domain.AuditPage, error) {
	cutoff := s.now().Add(-AuditRetention).Add(time.Nanosecond)
	if q.Since.Before(cutoff) {
		q.Since = cutoff
	}
	page := domain.AuditPage{Items: []domain.AuditRecord{}}
	if q.Limit < 1 || q.Limit > 100 || q.Before < 0 || q.Action != "" && !domain.ValidAuditAction(q.Action) {
		return page, errors.New("invalid audit pagination")
	}
	query := `SELECT id,created_at,event_json FROM operation_audits`
	args := []any{}
	if !q.Since.IsZero() || !q.Until.IsZero() {
		query += ` INDEXED BY idx_operation_audits_ns`
	}
	query += ` WHERE (?=0 OR id<?)`
	args = append(args, q.Before, q.Before)
	if q.Action != "" {
		action := "json_extract(event_json,'$.action')"
		if s.config.pg {
			action = "(event_json::jsonb->>'action')"
		}
		query += ` AND ` + action + `=?`
		args = append(args, string(q.Action))
	}
	if !q.Since.IsZero() {
		query += ` AND created_ns>=?`
		args = append(args, q.Since.UnixNano())
	}
	if !q.Until.IsZero() {
		query += ` AND created_ns<=?`
		args = append(args, q.Until.UnixNano())
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, q.Limit+1)
	rows, err := s.config.QueryContext(ctx, query, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var record domain.AuditRecord
		var raw string
		var created string
		if err = rows.Scan(&record.ID, &created, &raw); err != nil {
			return page, err
		}
		record.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return page, err
		}
		if len(page.Items) == q.Limit {
			cursor := strconv.FormatInt(page.Items[len(page.Items)-1].ID, 10)
			page.NextCursor = &cursor
			break
		}
		if err = json.Unmarshal([]byte(raw), &record.AuditEvent); err != nil {
			return page, err
		}
		page.Items = append(page.Items, record)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	rows.Close()
	s.fillHistoricalAuditNames(ctx, page.Items)
	return page, nil
}
