package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
)

// RenameModels only changes public names. Validate the final namespace as a
// whole, allowing swaps without temporarily exposing duplicates.
func (s *SQLStore) RenameModels(ctx context.Context, req domain.BatchRenameRequest) (domain.Draft, error) {
	if len(req.Items) == 0 || len(req.Items) > domain.MaxModels {
		return domain.Draft{}, domain.Invalid("items", "invalid_count")
	}
	names := make(map[string]string, len(req.Items))
	for _, item := range req.Items {
		if !domain.ValidID(item.ModelID) {
			return domain.Draft{}, domain.Invalid("model_id", "invalid")
		}
		if _, ok := names[item.ModelID]; ok {
			return domain.Draft{}, domain.Invalid("items", "missing_or_duplicate")
		}
		if !domain.ValidName(item.PublicName, 256) || strings.TrimSpace(item.PublicName) != item.PublicName {
			return domain.Draft{}, domain.Invalid("public_name", "invalid")
		}
		names[item.ModelID] = item.PublicName
	}
	return s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for id := range names {
			if findModel(c, id) < 0 {
				return nil, domain.ErrNotFound
			}
		}
		seen := make(map[string]bool, len(c.Models))
		for _, m := range c.Models {
			name := m.PublicName
			if next, ok := names[m.ID]; ok {
				name = next
			}
			if seen[name] {
				return nil, domain.Invalid("public_name", "duplicate")
			}
			seen[name] = true
		}
		events := []domain.AuditEvent{}
		for i := range c.Models {
			m := &c.Models[i]
			if name, ok := names[m.ID]; ok && name != m.PublicName {
				m.PublicName = name
				events = append(events, domain.AuditEvent{Action: domain.AuditModel, EntityID: m.ID})
			}
		}
		if len(events) == 0 {
			return nil, domain.ErrNoChange
		}
		return events, nil
	})
}
