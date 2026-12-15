package store

import (
	"context"
	"errors"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func resetFree(p *domain.Price) {
	for _, f := range p.ApplicableFields() {
		v := *p.Field(f)
		if v == nil || *v != 0 {
			p.FreeConfirmed = false
			return
		}
	}
}
func (s *SQLStore) WritePrices(ctx context.Context, req domain.PricesWrite) (domain.Draft, error) {
	return s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		if len(req.Items) == 0 || len(req.Items) > domain.MaxModels {
			return nil, domain.Invalid("items", "invalid_count")
		}
		seen := map[string]bool{}
		events := []domain.AuditEvent{}
		for _, item := range req.Items {
			if seen[item.ModelID] {
				return nil, domain.Invalid("model_id", "duplicate")
			}
			seen[item.ModelID] = true
			pi := findPrice(c, item.ModelID)
			if pi < 0 || findModel(c, item.ModelID) < 0 {
				return nil, domain.Invalid("model_id", "not_found")
			}
			p := c.Prices[pi]
			if p.Tiered != nil {
				return nil, domain.Invalid("price", "tiered_requires_full_quote")
			}
			if item.BillingType != nil {
				p.BillingType = *item.BillingType
			}
			if item.CacheWriteMode != "" {
				if item.CacheWriteMode != "duration" {
					return nil, domain.Invalid("cache_write_mode", "invalid")
				}
				p = p.WithDurationCacheWrites()
			}
			for field := range item.Values {
				if field == "cache_write_1h_usd_per_million" || field == "cache_write_12h_usd_per_million" {
					p = p.WithDurationCacheWrites()
					break
				}
			}
			for field, value := range item.Values {
				dst := p.Field(field)
				if dst == nil {
					return nil, domain.Invalid("values", "unknown_price_field")
				}
				*dst = value
			}
			if item.FreeConfirmed != nil {
				p.FreeConfirmed = *item.FreeConfirmed
			}
			resetFree(&p)
			if err := p.ValidateDraft(); err != nil {
				return nil, err
			}
			if !equalJSON(c.Prices[pi], p) {
				c.Prices[pi] = p
				events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: item.ModelID})
			}
		}
		if len(events) == 0 {
			return nil, domain.ErrNoChange
		}
		return events, nil
	})
}
func previewPrices(c domain.BusinessConfig, req domain.BatchPriceRequest) (domain.BatchPriceResult, []domain.Price, error) {
	if req.CacheWriteMode != "" && req.CacheWriteMode != "duration" {
		return domain.BatchPriceResult{}, nil, domain.Invalid("cache_write_mode", "invalid")
	}
	out := domain.BatchPriceResult{DraftRevision: req.DraftRevision, Items: []domain.BatchPriceItem{}}
	if len(req.ModelIDs) == 0 || len(req.ModelIDs) > domain.MaxModels {
		return out, nil, domain.Invalid("model_ids", "invalid_count")
	}
	if len(req.Fields) == 0 || len(req.Fields) > len(domain.TokenPriceFields) {
		return out, nil, domain.Invalid("fields", "invalid_count")
	}
	if req.Value == nil {
		return out, nil, domain.Invalid("value", "missing")
	}
	if _, err := domain.AdjustPrice(0, req.Operation, *req.Value); err != nil {
		return out, nil, domain.Invalid("operation_or_value", "invalid")
	}
	fields := map[string]bool{}
	requestOnly := req.Fields[0] == domain.RequestPriceField
	dummy := domain.Price{}
	for _, f := range req.Fields {
		if dummy.Field(f) == nil || fields[f] || (f == domain.RequestPriceField) != requestOnly {
			return out, nil, domain.Invalid("fields", "invalid_or_mixed_billing")
		}
		fields[f] = true
	}
	models := map[string]domain.Model{}
	prices := map[string]domain.Price{}
	for _, m := range c.Models {
		models[m.ID] = m
	}
	for _, p := range c.Prices {
		prices[p.ModelID] = p
	}
	changed := []domain.Price{}
	seen := map[string]bool{}
	for _, id := range req.ModelIDs {
		model, ok := models[id]
		if !ok || seen[id] {
			return out, nil, domain.Invalid("model_ids", "missing_or_duplicate")
		}
		seen[id] = true
		p, ok := prices[id]
		if !ok {
			out.Items = append(out.Items, domain.BatchPriceItem{ModelID: id, PublicName: model.PublicName, Changes: []domain.PriceFieldChange{}, Skipped: "pricing_disabled"})
			continue
		}
		original := p
		item := domain.BatchPriceItem{ModelID: id, PublicName: model.PublicName, Changes: []domain.PriceFieldChange{}, FreeBefore: p.FreeConfirmed, FreeAfter: p.FreeConfirmed}
		if p.Tiered != nil {
			item.Skipped = "tiered_requires_full_quote"
			out.Items = append(out.Items, item)
			continue
		}
		if (p.BillingType == domain.RequestBilling) != requestOnly {
			item.Skipped = "billing_not_applicable"
			out.Items = append(out.Items, item)
			continue
		}
		for _, field := range req.Fields {
			if field == "cache_write_1h_usd_per_million" || field == "cache_write_12h_usd_per_million" || req.CacheWriteMode == "duration" && field == "cache_write_usd_per_million" {
				p = p.WithDurationCacheWrites()
				break
			}
		}
		for _, field := range req.Fields {
			before := *p.Field(field)
			entry := domain.PriceFieldChange{Field: field, Before: before, After: before, Difference: "0"}
			if before == nil && req.Operation != "set" {
				entry.Skipped = "missing_price"
				entry.Difference = "未配置"
				item.Changes = append(item.Changes, entry)
				continue
			}
			var old domain.Money
			if before != nil {
				old = *before
			}
			next, err := domain.AdjustPrice(old, req.Operation, *req.Value)
			if err != nil {
				return out, nil, domain.Invalid("value", "overflow_or_invalid")
			}
			entry.After = &next
			entry.Difference = domain.MoneyDifference(before, &next)
			*p.Field(field) = &next
			if before == nil || *before != next {
				out.ChangedFields++
			}
			item.Changes = append(item.Changes, entry)
		}
		if req.ConfirmFree {
			p.FreeConfirmed = true
		}
		resetFree(&p)
		item.FreeAfter = p.FreeConfirmed
		if !equalJSON(original, p) {
			changed = append(changed, p)
			out.ChangedModels++
		}
		out.Items = append(out.Items, item)
	}
	out.NoChanges = out.ChangedModels == 0
	return out, changed, nil
}
func (s *SQLStore) PreviewPrices(ctx context.Context, req domain.BatchPriceRequest) (domain.BatchPriceResult, error) {
	d, err := s.Draft(ctx)
	if err != nil {
		return domain.BatchPriceResult{}, err
	}
	if req.DraftRevision != d.Revision {
		return domain.BatchPriceResult{}, domain.ErrConflict
	}
	result, _, err := previewPrices(d.Config, req)
	return result, err
}
func (s *SQLStore) ApplyPrices(ctx context.Context, req domain.BatchPriceRequest) (domain.BatchPriceResult, error) {
	var result domain.BatchPriceResult
	d, err := s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		var changed []domain.Price
		var err error
		result, changed, err = previewPrices(*c, req)
		if err != nil {
			return nil, err
		}
		if len(changed) == 0 {
			return nil, domain.ErrNoChange
		}
		events := []domain.AuditEvent{}
		for _, p := range changed {
			idx := findPrice(c, p.ModelID)
			if idx < 0 {
				return nil, errors.New("missing price during transaction")
			}
			c.Prices[idx] = p
			events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: p.ModelID})
		}
		return events, nil
	})
	if err != nil {
		return domain.BatchPriceResult{}, err
	}
	result.DraftRevision = d.Revision
	return result, nil
}
