package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
)

// DeleteEntities removes an explicit, reviewed set in a single config transaction.
// Invalid or stale members abort the whole batch, including audits and activation.
func (s *SQLStore) DeleteEntities(ctx context.Context, kind string, req domain.BatchDeleteRequest) (domain.Draft, error) {
	limit := domain.MaxModels
	if kind == "channel" {
		limit = domain.MaxChannels
	} else if kind != "model" {
		return domain.Draft{}, domain.Invalid("kind", "invalid")
	}
	if len(req.IDs) == 0 || len(req.IDs) > limit {
		return domain.Draft{}, domain.Invalid("ids", "invalid_count")
	}
	ids := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if !domain.ValidID(id) || ids[id] {
			return domain.Draft{}, domain.Invalid("ids", "invalid_or_duplicate")
		}
		ids[id] = true
	}
	return s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for _, id := range req.IDs {
			if kind == "channel" && findChannel(c, id) < 0 || kind == "model" && findModel(c, id) < 0 {
				return nil, domain.ErrNotFound
			}
		}
		if kind == "channel" {
			return removeChannels(c, ids)
		}
		models := make([]domain.Model, 0, len(c.Models))
		prices := make([]domain.Price, 0, len(c.Prices))
		events := []domain.AuditEvent{}
		for _, m := range c.Models {
			if ids[m.ID] {
				events = append(events, domain.AuditEvent{Action: domain.AuditModel, EntityID: m.ID}, domain.AuditEvent{Action: domain.AuditPrice, EntityID: m.ID})
			} else {
				models = append(models, m)
			}
		}
		for _, p := range c.Prices {
			if !ids[p.ModelID] {
				prices = append(prices, p)
			}
		}
		c.Models, c.Prices = models, prices
		return events, nil
	})
}
func removeChannels(c *domain.BusinessConfig, ids map[string]bool) ([]domain.AuditEvent, error) {
	events := []domain.AuditEvent{}
	for i, m := range c.Models {
		bindings := []domain.ModelChannel{}
		changed := false
		for _, b := range m.Bindings() {
			if ids[b.ChannelID] {
				changed = true
			} else {
				bindings = append(bindings, b.Clone())
			}
		}
		if !changed {
			continue
		}
		m.ChannelBindings = bindings
		m.ChannelID, m.RoutingStrategy, m.Routes = "", "", []domain.TargetRoute{}
		m.RoutingIncomplete = !m.RoutingComplete(c.Channels)
		if err := m.Input().ValidateChannels(c.Channels); err != nil {
			return nil, err
		}
		domain.PruneReferenceTargets(&m)
		c.Models[i] = m
		events = append(events, domain.AuditEvent{Action: domain.AuditModel, EntityID: m.ID})
	}
	keys := []domain.KeyConfig{}
	retired := map[string]int{}
	for _, k := range c.Keys {
		if ids[k.ChannelID] {
			retired[k.ChannelID]++
		} else {
			keys = append(keys, k)
		}
	}
	channels := []domain.Channel{}
	for _, ch := range c.Channels {
		if ids[ch.ID] {
			events = append(events, domain.AuditEvent{Action: domain.AuditChannelDelete, EntityID: ch.ID, Details: domain.AuditDetails{Retired: retired[ch.ID]}})
		} else {
			channels = append(channels, ch)
		}
	}
	c.Keys, c.Channels = keys, channels
	return events, nil
}
