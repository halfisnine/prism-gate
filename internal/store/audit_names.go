package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func auditEntityNames(c domain.BusinessConfig) map[string]string {
	names := make(map[string]string, len(c.Channels)+len(c.Keys)+len(c.Models))
	for _, ch := range c.Channels {
		names[ch.ID] = ch.Name
	}
	for _, key := range c.Keys {
		names[key.ID] = key.Name
		if key.Name == "" {
			names[key.ID] = "未命名 Key"
		}
	}
	for _, model := range c.Models {
		names[model.ID] = model.PublicName
		if model.DisplayName != "" && model.DisplayName != model.PublicName {
			names[model.ID] = model.DisplayName + "（" + model.PublicName + "）"
		}
	}
	return names
}

func nameAuditEvents(events []domain.AuditEvent, before, after map[string]string) {
	for i := range events {
		if events[i].EntityName != "" {
			continue
		}
		events[i].EntityName = after[events[i].EntityID]
		if events[i].EntityName == "" {
			events[i].EntityName = before[events[i].EntityID]
		}
	}
}

func auditSystemName(id string) string {
	return map[string]string{"admin": "管理控制台", "config": "业务配置", "settings": "系统设置", "cluster": "网关集群", "resources": "历史配置资源", "prices": "模型报价"}[id]
}

func nameAuditInTransaction(ctx context.Context, tx *dbTx, event *domain.AuditEvent) error {
	if event.EntityName != "" {
		return nil
	}
	event.EntityName = auditSystemName(event.EntityID)
	if event.EntityName != "" || event.Action != domain.AuditEnable && event.Action != domain.AuditDisable && event.Action != domain.AuditKeyProtection {
		return nil
	}
	// State changes are immediate, independent of draft publication. Capture the
	// administrator's Key label in the very transaction that records the action.
	err := tx.QueryRowContext(ctx, `SELECT name FROM key_labels WHERE key_id=?`, event.EntityID).Scan(&event.EntityName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil && event.EntityName == "" {
		event.EntityName = "未命名 Key"
	}
	return err
}

// Backward compatibility is read-only and never borrows current entity names.
// Retain only one decoded historical version for a bounded audit page.
func (s *SQLStore) fillHistoricalAuditNames(ctx context.Context, records []domain.AuditRecord) {
	var cached domain.VersionID
	var names map[string]string
	for i := range records {
		a := &records[i]
		if a.EntityName != "" {
			continue
		}
		a.EntityName = auditSystemName(a.EntityID)
		if a.EntityName != "" {
			continue
		}
		version := a.VersionID
		if version == 0 && a.StateRevision > 0 {
			// Older state events did not store a config version. Only use an
			// explicitly recorded publication preceding this event, never latest.
			var raw string
			action := "json_extract(event_json,'$.action')"
			if s.Shared() {
				action = "(event_json::jsonb->>'action')"
			}
			err := s.config.QueryRowContext(ctx, `SELECT event_json FROM operation_audits WHERE created_ns<=? AND id<? AND `+action+` IN ('config.publish','config.rollback') ORDER BY created_ns DESC,id DESC LIMIT 1`, a.CreatedAt.UnixNano(), a.ID).Scan(&raw)
			var publication domain.AuditEvent
			if err == nil && json.Unmarshal([]byte(raw), &publication) == nil {
				version = publication.VersionID
			}
		}
		if version < 1 {
			continue
		}
		if cached != version {
			cached, names = version, nil
			raw, err := s.VersionConfig(ctx, version)
			var config domain.BusinessConfig
			if err == nil && json.Unmarshal([]byte(raw), &config) == nil {
				names = auditEntityNames(config)
			}
		}
		a.EntityName = names[a.EntityID]
	}
}
