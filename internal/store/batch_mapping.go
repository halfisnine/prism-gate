package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func cloneBusiness(c domain.BusinessConfig) domain.BusinessConfig {
	raw, _ := json.Marshal(c)
	var out domain.BusinessConfig
	_ = json.Unmarshal(raw, &out)
	return out
}
func byPublicName(c *domain.BusinessConfig, name string) int {
	for i, m := range c.Models {
		if m.PublicName == name {
			return i
		}
	}
	return -1
}
func mergeBatchReference(m *domain.Model, ch, name string, billing domain.BillingType, multiplier domain.Money) {
	rule := m.ReferencePricing
	if rule == nil {
		rule = &domain.ReferencePricing{BillingType: billing, Multiplier: multiplier, Targets: []domain.ReferenceTarget{}}
	} else {
		copy := *rule
		copy.Targets = append([]domain.ReferenceTarget{}, rule.Targets...)
		rule = &copy
	}
	for _, b := range m.Bindings() {
		if b.ChannelID != ch {
			continue
		}
		for _, target := range b.Routes {
			if target.DownstreamName != name {
				continue
			}
			found := false
			for _, t := range rule.Targets {
				found = found || t.AssociationID == b.ID && t.TargetID == target.ID
			}
			if !found {
				rule.Targets = append(rule.Targets, domain.ReferenceTarget{AssociationID: b.ID, TargetID: target.ID, Enabled: true, Weight: domain.Money(domain.MoneyScale)})
			}
		}
	}
	m.ReferencePricing = rule
}
func previewDigest(rev domain.DraftRevision, snapshots map[string]string, identity any) string {
	if snapshots == nil {
		snapshots = map[string]string{}
	}
	raw, _ := json.Marshal([]any{rev, snapshots, identity})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// previewDigest binds structure/rules and sources, while final manual price fields remain editable.
func mappingIdentity(req domain.MappingBatchRequest) any {
	copy := req
	copy.Snapshots = nil
	copy.PreviewToken = ""
	copy.Rows = append([]domain.MappingRow{}, req.Rows...)
	for i := range copy.Rows {
		copy.Rows[i].Price = nil
	}
	return copy
}
func formalIdentity(req domain.FormalBatchRequest) any {
	ids := []any{}
	for _, r := range req.Rows {
		ids = append(ids, []any{r.ModelID, r.Selected == nil || *r.Selected})
	}
	return ids
}
func (s *SQLStore) referenceFromSnapshots(ctx context.Context, c domain.BusinessConfig, m domain.Model, cache map[string]domain.PricingResult) (domain.ReferenceResult, error) {
	if m.ReferencePricing == nil {
		return domain.ReferenceResult{Error: "尚未配置参考规则，可手动填写正式价。", Snapshots: map[string]string{}}, nil
	}
	items := []domain.ReferenceItem{}
	tokens := map[string]string{}
	for _, t := range m.ReferencePricing.Targets {
		binding, target, ok := m.ReferenceTarget(t)
		if !ok {
			return domain.ReferenceResult{}, domain.Invalid("reference_pricing", "unknown_target")
		}
		ci := findChannel(&c, binding.ChannelID)
		it := domain.ReferenceItem{ReferenceTarget: t, ChannelID: binding.ChannelID, ChannelName: c.Channels[ci].Name, DownstreamName: target.DownstreamName, Status: "excluded"}
		if t.Enabled && t.Weight > 0 {
			source := c.Channels[ci].PricingSource
			it.Status = "未配置来源或没有有效快照"
			if source != nil {
				res, found := cache[binding.ChannelID]
				if !found {
					var e error
					res, e = s.PricingSnapshot(ctx, binding.ChannelID, source.Fingerprint())
					if e != nil && !errors.Is(e, domain.ErrNotFound) {
						return domain.ReferenceResult{}, e
					}
					cache[binding.ChannelID] = res
				}
				if res.Token != "" {
					tokens[binding.ChannelID] = res.Token
					it.FetchedAt = res.FetchedAt
					it.Status = "missing_price"
					for _, p := range res.Items {
						if p.ModelName == target.DownstreamName {
							copy := p
							it.Price = &copy
							switch {
							case p.BillingType != "" && p.BillingType != m.ReferencePricing.BillingType:
								it.Status = "different_billing"
							case p.Error != "":
								it.Status = p.Error
							default:
								it.Status = "included"
							}
							break
						}
					}
				}
			}
		}
		items = append(items, it)
	}
	out, e := domain.ReferenceAverage(*m.ReferencePricing, items)
	out.Snapshots = tokens
	return out, e
}
func (s *SQLStore) previewMappings(ctx context.Context, c domain.BusinessConfig, req domain.MappingBatchRequest) (domain.MappingBatchResult, error) {
	out := domain.MappingBatchResult{DraftRevision: req.DraftRevision, Items: []domain.MappingBatchItem{}, Snapshots: map[string]string{}, CanApply: true}
	if len(req.Rows) == 0 || len(req.Rows) > domain.MaxMappingBatch {
		return out, domain.Invalid("rows", "invalid_count")
	}
	if _, _, e := domain.ReplaceModelText("", req.FindText, req.ReplaceText); e != nil {
		return out, e
	}
	ci := findChannel(&c, req.ChannelID)
	if ci < 0 {
		return out, domain.ErrNotFound
	}
	if req.Multiplier < 0 || (req.BillingType != domain.TokenBilling && req.BillingType != domain.RequestBilling) {
		return out, domain.Invalid("reference_pricing", "invalid")
	}
	working := cloneBusiness(c)
	names := map[string]bool{}
	cache := map[string]domain.PricingResult{}
	for _, row := range req.Rows {
		name, count, _ := domain.ReplaceModelText(row.DownstreamName, req.FindText, req.ReplaceText)
		if row.PublicName != nil {
			name = *row.PublicName
		}
		item := domain.MappingBatchItem{DownstreamName: row.DownstreamName, PublicName: name, Action: row.Action, Replacements: count, ReferenceStatus: "未计算"}
		existing := byPublicName(&c, name)
		if existing >= 0 {
			item.Existing = true
			item.ModelID = c.Models[existing].ID
			if pi := findPrice(&c, item.ModelID); pi >= 0 {
				copy := c.Prices[pi]
				item.CurrentPrice = &copy
			}
		}
		if row.Action == "skip" {
			out.Items = append(out.Items, item)
			continue
		}
		switch {
		case !domain.ValidName(name, 256) || !domain.ValidName(row.DownstreamName, 256):
			item.Error = "模型名字无效或为空"
		case names[name] && !item.Existing:
			item.Error = "批量生成的对外名字重复"
		case row.Action != "create" && row.Action != "append":
			item.Error = "请选择新建、追加或跳过"
		case existing >= 0 && row.Action != "append":
			item.Error = "同名模型已存在，请逐行选择跳过或追加"
		case existing < 0 && row.Action == "append":
			item.Error = "未找到同名模型，请选择新建"
		}
		names[name] = true
		if item.Error == "" {
			_, e := writeModelConfig(&working, "", domain.ModelWrite{AppendOnly: row.Action == "append", ModelInput: domain.ModelInput{PublicName: name, ChannelID: req.ChannelID, Protocols: row.Protocols, RoutingStrategy: domain.RoundRobin, RoutingPolicy: domain.DefaultRoutingPolicy(), Routes: []domain.TargetRoute{{DownstreamName: row.DownstreamName, Enabled: true, Weight: 1}}}})
			if e != nil && !errors.Is(e, domain.ErrNoChange) {
				item.Error = "映射校验失败：请检查协议、目标及现有模型配置"
			} else {
				mi := byPublicName(&working, name)
				if row.AddReference {
					mergeBatchReference(&working.Models[mi], req.ChannelID, row.DownstreamName, req.BillingType, req.Multiplier)
				}
				ref, e := s.referenceFromSnapshots(ctx, working, working.Models[mi], cache)
				if e != nil {
					return out, e
				}
				item.Reference = ref.Reference
				item.Suggested = ref.Suggested
				item.ReferenceStatus = ref.Error
				if item.ReferenceStatus == "" {
					item.ReferenceStatus = ref.Warning
				}
				if item.ReferenceStatus == "" {
					item.ReferenceStatus = "参考计算完成"
				}
				for channel, token := range ref.Snapshots {
					out.Snapshots[channel] = token
				}
				if row.Price != nil {
					if e := row.Price.Price(working.Models[mi].ID).ValidatePublish(); e != nil {
						item.Error = "正式价不完整或无效，请检查金额、免费确认和零输入限制"
					}
				}
			}
		}
		if item.Error != "" {
			out.CanApply = false
		}
		out.Items = append(out.Items, item)
	}
	out.PreviewToken = previewDigest(req.DraftRevision, out.Snapshots, mappingIdentity(req))
	return out, nil
}
func (s *SQLStore) PreviewMappingBatch(ctx context.Context, req domain.MappingBatchRequest) (domain.MappingBatchResult, error) {
	d, e := s.Draft(ctx)
	if e != nil {
		return domain.MappingBatchResult{}, e
	}
	if d.Revision != req.DraftRevision {
		return domain.MappingBatchResult{}, domain.ErrConflict
	}
	return s.previewMappings(ctx, d.Config, req)
}
func (s *SQLStore) ApplyMappingBatch(ctx context.Context, req domain.MappingBatchRequest) (domain.Draft, error) {
	if req.PreviewToken == "" || req.PreviewToken != previewDigest(req.DraftRevision, req.Snapshots, mappingIdentity(req)) {
		return domain.Draft{}, domain.ErrConflict
	}
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		if len(req.Rows) == 0 || len(req.Rows) > domain.MaxMappingBatch {
			return nil, domain.Invalid("rows", "invalid_count")
		}
		if _, _, e := domain.ReplaceModelText("", req.FindText, req.ReplaceText); e != nil {
			return nil, e
		}
		if e := checkPricingSnapshots(ctx, tx, *c, req.Snapshots); e != nil {
			return nil, e
		}
		if findChannel(c, req.ChannelID) < 0 {
			return nil, domain.ErrNotFound
		}
		if req.Multiplier < 0 || (req.BillingType != domain.TokenBilling && req.BillingType != domain.RequestBilling) {
			return nil, domain.Invalid("reference_pricing", "invalid")
		}
		events := []domain.AuditEvent{}
		names := map[string]bool{}
		originalNames := map[string]bool{}
		for _, m := range c.Models {
			originalNames[m.PublicName] = true
		}
		for _, row := range req.Rows {
			if row.Action == "skip" {
				continue
			}
			name, _, _ := domain.ReplaceModelText(row.DownstreamName, req.FindText, req.ReplaceText)
			if row.PublicName != nil {
				name = *row.PublicName
			}
			mi := byPublicName(c, name)
			if row.Action != "create" && row.Action != "append" || mi >= 0 && row.Action != "append" || names[name] && !originalNames[name] || !originalNames[name] && row.Action == "append" {
				return nil, domain.Invalid("rows", "duplicate_or_invalid_action")
			}
			names[name] = true
			more, e := writeModelConfig(c, "", domain.ModelWrite{AppendOnly: row.Action == "append", ModelInput: domain.ModelInput{PublicName: name, ChannelID: req.ChannelID, Protocols: row.Protocols, RoutingStrategy: domain.RoundRobin, RoutingPolicy: domain.DefaultRoutingPolicy(), Routes: []domain.TargetRoute{{DownstreamName: row.DownstreamName, Enabled: true, Weight: 1}}}})
			if e != nil && !errors.Is(e, domain.ErrNoChange) {
				return nil, e
			}
			events = append(events, more...)
			mi = byPublicName(c, name)
			if row.AddReference {
				mergeBatchReference(&c.Models[mi], req.ChannelID, row.DownstreamName, req.BillingType, req.Multiplier)
				events = append(events, domain.AuditEvent{Action: domain.AuditModel, EntityID: c.Models[mi].ID})
			}
			if row.Price != nil {
				rule := c.Models[mi].ReferencePricing
				if rule == nil {
					rule = &domain.ReferencePricing{BillingType: req.BillingType, Multiplier: req.Multiplier, Targets: []domain.ReferenceTarget{}}
				}
				more, e = writeReferenceConfig(ctx, tx, c, c.Models[mi].ID, domain.ReferenceWrite{Reference: *rule, Price: row.Price, Snapshots: req.Snapshots})
				if e != nil {
					return nil, e
				}
				events = append(events, more...)
			}
		}
		if len(events) == 0 {
			return nil, domain.ErrNoChange
		}
		return events, nil
	})
}
func (s *SQLStore) PreviewFormalBatch(ctx context.Context, req domain.FormalBatchRequest) (domain.MappingBatchResult, error) {
	out := domain.MappingBatchResult{DraftRevision: req.DraftRevision, Items: []domain.MappingBatchItem{}, Snapshots: map[string]string{}, CanApply: true}
	if len(req.Rows) == 0 || len(req.Rows) > domain.MaxMappingBatch {
		return out, domain.Invalid("rows", "invalid_count")
	}
	d, e := s.Draft(ctx)
	if e != nil {
		return out, e
	}
	if d.Revision != req.DraftRevision {
		return out, domain.ErrConflict
	}
	seen := map[string]bool{}
	cache := map[string]domain.PricingResult{}
	for _, row := range req.Rows {
		if row.Selected != nil && !*row.Selected {
			out.Items = append(out.Items, domain.MappingBatchItem{ModelID: row.ModelID, Action: "skip", ReferenceStatus: "未选择，不参与本次操作"})
			continue
		}
		mi := findModel(&d.Config, row.ModelID)
		if mi < 0 || seen[row.ModelID] {
			return out, domain.Invalid("model_ids", "missing_or_duplicate")
		}
		seen[row.ModelID] = true
		m := d.Config.Models[mi]
		item := domain.MappingBatchItem{ModelID: m.ID, PublicName: m.PublicName, Existing: true, Action: "price"}
		if pi := findPrice(&d.Config, m.ID); pi >= 0 {
			copy := d.Config.Prices[pi]
			item.CurrentPrice = &copy
		}
		result, e := s.referenceFromSnapshots(ctx, d.Config, m, cache)
		if e != nil {
			return out, e
		}
		item.Reference = result.Reference
		item.Suggested = result.Suggested
		item.ReferenceStatus = result.Error
		if item.ReferenceStatus == "" {
			item.ReferenceStatus = result.Warning
		}
		for ch, token := range result.Snapshots {
			out.Snapshots[ch] = token
		}
		if row.Price != nil {
			if e := row.Price.Price(m.ID).ValidatePublish(); e != nil {
				item.Error = "正式报价无效，请补齐金额并检查免费确认"
				out.CanApply = false
			}
		}
		out.Items = append(out.Items, item)
	}
	out.PreviewToken = previewDigest(req.DraftRevision, out.Snapshots, formalIdentity(req))
	return out, nil
}
func (s *SQLStore) ApplyFormalBatch(ctx context.Context, req domain.FormalBatchRequest) (domain.Draft, error) {
	if req.PreviewToken == "" || req.PreviewToken != previewDigest(req.DraftRevision, req.Snapshots, formalIdentity(req)) {
		return domain.Draft{}, domain.ErrConflict
	}
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		if len(req.Rows) == 0 || len(req.Rows) > domain.MaxMappingBatch {
			return nil, domain.Invalid("rows", "invalid_count")
		}
		if e := checkPricingSnapshots(ctx, tx, *c, req.Snapshots); e != nil {
			return nil, e
		}
		events := []domain.AuditEvent{}
		seen := map[string]bool{}
		for _, r := range req.Rows {
			if r.Selected != nil && !*r.Selected {
				continue
			}
			mi := findModel(c, r.ModelID)
			if mi < 0 || seen[r.ModelID] {
				return nil, domain.Invalid("model_ids", "missing_or_duplicate")
			}
			seen[r.ModelID] = true
			if r.Price == nil {
				continue
			}
			rule := c.Models[mi].ReferencePricing
			if rule == nil {
				rule = &domain.ReferencePricing{BillingType: r.Price.BillingType, Multiplier: domain.Money(domain.MoneyScale), Targets: []domain.ReferenceTarget{}}
			}
			more, e := writeReferenceConfig(ctx, tx, c, r.ModelID, domain.ReferenceWrite{Reference: *rule, Price: r.Price, Snapshots: req.Snapshots})
			if e != nil {
				return nil, e
			}
			events = append(events, more...)
		}
		if len(events) == 0 {
			return nil, domain.ErrNoChange
		}
		return events, nil
	})
}
