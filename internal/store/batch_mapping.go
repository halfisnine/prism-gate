package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"sort"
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

type mappingPlan struct {
	config  domain.BusinessConfig
	items   []domain.MappingBatchItem
	groups  []domain.MappingGroup
	indices []int
	events  []domain.AuditEvent
}

func batchTarget(m domain.Model, ch, name string) (domain.ModelChannel, domain.TargetRoute, bool) {
	for _, b := range m.Bindings() {
		if b.ChannelID == ch {
			for _, t := range b.Routes {
				if t.DownstreamName == name {
					return b, t, true
				}
			}
		}
	}
	return domain.ModelChannel{}, domain.TargetRoute{}, false
}
func batchRule(m domain.Model, billing domain.BillingType, multiplier domain.Money) domain.ReferencePricing {
	if m.ReferencePricing != nil {
		r := *m.ReferencePricing
		r.Targets = append([]domain.ReferenceTarget{}, r.Targets...)
		return r
	}
	return domain.ReferencePricing{BillingType: billing, Multiplier: multiplier, Targets: []domain.ReferenceTarget{}}
}
func targetCount(m domain.Model) int {
	n := 0
	for _, b := range m.Bindings() {
		n += len(b.Routes)
	}
	return n
}
func batchAction(original *domain.Model, ch, name string, count int) string {
	if original == nil {
		return "create"
	}
	if _, _, ok := batchTarget(*original, ch, name); !ok {
		return "append"
	}
	if count == 1 {
		return "modify"
	}
	return "weighted"
}
func sameProtocols(a, b []domain.Protocol) bool {
	a = append([]domain.Protocol{}, a...)
	b = append([]domain.Protocol{}, b...)
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	sort.Slice(b, func(i, j int) bool { return b[i] < b[j] })
	return reflect.DeepEqual(a, b)
}

func editBatchReferenceTargets(m domain.Model, rule *domain.ReferencePricing, edits []domain.ReferenceTargetEdit) error {
	if len(edits) > targetCount(m) {
		return domain.Invalid("reference_targets", "invalid_count")
	}
	seen := map[string]bool{}
	for _, edit := range edits {
		b, target, ok := batchTarget(m, edit.ChannelID, edit.DownstreamName)
		key := edit.ChannelID + "\x00" + edit.DownstreamName
		if !ok || seen[key] {
			return domain.Invalid("reference_targets", "invalid_reference_or_duplicate")
		}
		seen[key] = true
		next := domain.ReferenceTarget{AssociationID: b.ID, TargetID: target.ID, Enabled: edit.Enabled, Weight: edit.Weight, Multiplier: edit.Multiplier, Adjustment: edit.Adjustment}
		found := false
		for i, old := range rule.Targets {
			if old.AssociationID == b.ID && old.TargetID == target.ID {
				if next.Adjustment == nil {
					next.Adjustment = old.Adjustment
				}
				if next.Multiplier == nil {
					next.Multiplier = old.Multiplier
				}
				rule.Targets[i] = next
				found = true
				break
			}
		}
		if !found {
			rule.Targets = append(rule.Targets, next)
		}
	}
	return rule.Validate(m)
}

// Merge every active row before classification, reference calculation, or price writes.
func prepareMappings(c domain.BusinessConfig, req domain.MappingBatchRequest) (mappingPlan, error) {
	p := mappingPlan{config: cloneBusiness(c), items: []domain.MappingBatchItem{}, groups: []domain.MappingGroup{}, events: []domain.AuditEvent{}}
	if e := req.ValidateBatchSize(); e != nil {
		return p, e
	}
	if _, _, e := domain.ReplaceModelText("", req.FindText, req.ReplaceText); e != nil {
		return p, e
	}
	if findChannel(&c, req.ChannelID) < 0 {
		return p, domain.ErrNotFound
	}
	if req.Multiplier < 0 || (req.BillingType != domain.TokenBilling && req.BillingType != domain.RequestBilling) {
		return p, domain.Invalid("reference_pricing", "invalid")
	}
	settings := map[string]domain.MappingGroup{}
	for _, g := range req.Groups {
		if _, ok := settings[g.PublicName]; ok {
			return p, domain.Invalid("groups", "duplicate")
		}
		settings[g.PublicName] = g
	}
	seen := map[string]bool{}
	groupAt := map[string]int{}
	newProtocols := map[string][]domain.Protocol{}
	for _, row := range req.Rows {
		name, count, _ := domain.ReplaceModelText(row.DownstreamName, req.FindText, req.ReplaceText)
		if row.PublicName != nil {
			name = *row.PublicName
		}
		it := domain.MappingBatchItem{DownstreamName: row.DownstreamName, PublicName: name, Action: row.Action, Replacements: count, ReferenceStatus: "未计算"}
		old := byPublicName(&c, name)
		if old >= 0 {
			it.Existing = true
			it.ModelID = c.Models[old].ID
			if pi := findPrice(&c, it.ModelID); pi >= 0 {
				v := c.Prices[pi]
				it.CurrentPrice = &v
			}
		}
		p.items = append(p.items, it)
		if row.Action == "skip" {
			continue
		}
		if !domain.ValidName(name, 256) || !domain.ValidName(row.DownstreamName, 256) {
			return p, domain.Invalid("rows", "invalid_name")
		}
		identity := name + "\x00" + req.ChannelID + "\x00" + row.DownstreamName
		if seen[identity] {
			return p, domain.Invalid("rows", "duplicate_target")
		}
		seen[identity] = true
		gi, ok := groupAt[name]
		if !ok {
			gi = len(p.groups)
			groupAt[name] = gi
			g, exists := settings[name]
			if !exists {
				g = domain.MappingGroup{PublicName: name}
			}
			p.groups = append(p.groups, g)
		}
		if row.Price != nil {
			if p.groups[gi].Price != nil && !reflect.DeepEqual(p.groups[gi].Price, row.Price) {
				return p, domain.Invalid("price", "conflicting_model_group_prices")
			}
			p.groups[gi].Price = row.Price
		}
		mi := byPublicName(&p.config, name)
		if old < 0 {
			if protocols, found := newProtocols[name]; found && !sameProtocols(protocols, row.Protocols) {
				return p, domain.Invalid("protocols", "conflicting_model_group_protocols")
			}
			newProtocols[name] = row.Protocols
		}
		exists := false
		if mi >= 0 {
			_, _, exists = batchTarget(p.config.Models[mi], req.ChannelID, row.DownstreamName)
		}
		if !exists {
			more, e := writeModelConfig(&p.config, "", domain.ModelWrite{AppendOnly: mi >= 0, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: name, ChannelID: req.ChannelID, Protocols: row.Protocols, RoutingStrategy: domain.RoundRobin, RoutingPolicy: domain.DefaultRoutingPolicy(), Routes: []domain.TargetRoute{{DownstreamName: row.DownstreamName, Enabled: true, Weight: 1}}}})
			if e != nil && !errors.Is(e, domain.ErrNoChange) {
				return p, e
			}
			p.events = append(p.events, more...)
		}
	}
	for name := range settings {
		if _, ok := groupAt[name]; !ok {
			return p, domain.Invalid("groups", "inactive_model")
		}
	}
	for gi, g := range p.groups {
		mi := byPublicName(&p.config, g.PublicName)
		p.indices = append(p.indices, mi)
		m := &p.config.Models[mi]
		r := batchRule(*m, req.BillingType, req.Multiplier)
		if m.ReferencePricing == nil {
			r.Adjustment = req.Adjustment
		}
		if g.Adjustment != nil {
			r.Adjustment = g.Adjustment
		}
		if g.BillingType != nil {
			r.BillingType = *g.BillingType
		}
		if g.Multiplier != nil {
			r.Multiplier = *g.Multiplier
		}
		touched := (req.Adjustment != nil && m.ReferencePricing == nil) || g.Adjustment != nil || g.BillingType != nil || g.Multiplier != nil || len(g.ReferenceTargets) > 0
		for i, row := range req.Rows {
			if row.Action == "skip" || p.items[i].PublicName != g.PublicName {
				continue
			}
			oi := byPublicName(&c, g.PublicName)
			var original *domain.Model
			if oi >= 0 {
				original = &c.Models[oi]
			}
			action := batchAction(original, req.ChannelID, row.DownstreamName, targetCount(*m))
			p.items[i].Action = action
			if row.Action != action && row.Action != "auto" {
				return p, domain.Invalid("action", "inconsistent_mapping_identity")
			}
			// Explicit fields edit existing targets; legacy add_reference only adds absent rules.
			b, t, _ := batchTarget(*m, req.ChannelID, row.DownstreamName)
			ri := -1
			for j, v := range r.Targets {
				if v.AssociationID == b.ID && v.TargetID == t.ID {
					ri = j
					break
				}
			}
			if row.ReferenceEnabled != nil || row.ReferenceWeight != nil || row.AddReference && ri < 0 {
				if ri < 0 {
					ri = len(r.Targets)
					r.Targets = append(r.Targets, domain.ReferenceTarget{AssociationID: b.ID, TargetID: t.ID, Enabled: row.AddReference, Weight: domain.Money(domain.MoneyScale)})
				}
				if row.ReferenceEnabled != nil {
					r.Targets[ri].Enabled = *row.ReferenceEnabled
				}
				if row.ReferenceWeight != nil {
					r.Targets[ri].Weight = *row.ReferenceWeight
				}
				touched = true
			}
		}
		// Skipped current-channel rows cannot be changed through the group editor.
		for _, edit := range g.ReferenceTargets {
			if edit.ChannelID != req.ChannelID {
				continue
			}
			for i, row := range req.Rows {
				if row.Action == "skip" && p.items[i].PublicName == g.PublicName && row.DownstreamName == edit.DownstreamName {
					return p, domain.Invalid("reference_targets", "inactive_target")
				}
			}
		}
		if len(g.ReferenceTargets) > 0 {
			if e := editBatchReferenceTargets(*m, &r, g.ReferenceTargets); e != nil {
				return p, e
			}
		}
		if touched || m.ReferencePricing != nil || g.Price != nil {
			if e := r.Validate(*m); e != nil {
				return p, e
			}
			m.ReferencePricing = &r
		}
		if touched {
			p.events = append(p.events, domain.AuditEvent{Action: domain.AuditModel, EntityID: m.ID})
		}
		p.groups[gi] = g
	}
	return p, nil
}
func batchOriginal(c domain.BusinessConfig, name string) *domain.Model {
	if i := byPublicName(&c, name); i >= 0 {
		return &c.Models[i]
	}
	return nil
}
func batchBasis(m domain.Model, snapshots map[string]string, original *domain.Model, revision domain.DraftRevision) *domain.BatchQuoteBasis {
	if m.ReferencePricing == nil {
		return nil
	}
	r := m.ReferencePricing
	out := &domain.BatchQuoteBasis{Adjustment: r.Adjustment, BillingType: r.BillingType, Multiplier: r.Multiplier, Targets: []domain.BatchReferenceTarget{}, Snapshots: snapshots}
	if original != nil {
		out.ModelID = original.ID
	}
	for _, b := range m.Bindings() {
		for _, t := range b.Routes {
			v := domain.BatchReferenceTarget{Candidate: true, ChannelID: b.ChannelID, DownstreamName: t.DownstreamName, Weight: domain.Money(domain.MoneyScale)}
			if original != nil {
				if oldBinding, oldTarget, ok := batchTarget(*original, b.ChannelID, t.DownstreamName); ok {
					v.Candidate = false
					v.AssociationID = oldBinding.ID
					v.TargetID = oldTarget.ID
				}
			}
			if v.Candidate {
				out.CandidateRevision = revision
			}
			for _, rt := range r.Targets {
				if rt.AssociationID == b.ID && rt.TargetID == t.ID {
					v.Enabled = rt.Enabled
					v.Weight = rt.Weight
					v.Multiplier = rt.Multiplier
					v.Adjustment = rt.Adjustment
					break
				}
			}
			out.Targets = append(out.Targets, v)
		}
	}
	return out
}
func resolveBatchBasis(m domain.Model, basis *domain.BatchQuoteBasis, revision domain.DraftRevision) (domain.ReferencePricing, error) {
	r := domain.ReferencePricing{Adjustment: basis.Adjustment, BillingType: basis.BillingType, Multiplier: basis.Multiplier, Targets: []domain.ReferenceTarget{}}
	if basis.ModelID != "" && basis.ModelID != m.ID {
		return r, domain.ErrConflict
	}
	if len(basis.Targets) != targetCount(m) {
		return r, domain.ErrConflict
	}
	seen := map[string]bool{}
	for _, t := range basis.Targets {
		key := t.ChannelID + "\x00" + t.DownstreamName
		b, route, ok := batchTarget(m, t.ChannelID, t.DownstreamName)
		if !ok || seen[key] {
			return r, domain.ErrConflict
		}
		if t.Candidate {
			if basis.CandidateRevision != revision || t.AssociationID != "" || t.TargetID != "" {
				return r, domain.ErrConflict
			}
		} else if basis.ModelID == "" || t.AssociationID != b.ID || t.TargetID != route.ID {
			return r, domain.ErrConflict
		}
		seen[key] = true
		r.Targets = append(r.Targets, domain.ReferenceTarget{AssociationID: b.ID, TargetID: route.ID, Enabled: t.Enabled, Weight: t.Weight, Multiplier: t.Multiplier, Adjustment: t.Adjustment})
	}
	return r, r.Validate(m)
}
func batchReferenceWrite(m domain.Model, rule domain.ReferencePricing, price *domain.FormalQuote, basis *domain.BatchQuoteBasis, legacySnapshots map[string]string, revision domain.DraftRevision) (domain.ReferenceWrite, error) {
	req := domain.ReferenceWrite{Reference: rule, Price: price, Snapshots: legacySnapshots}
	if basis != nil {
		if len(basis.Snapshots) == 0 {
			return req, domain.Invalid("quote_basis", "incomplete_quote_basis")
		}
		if price == nil {
			return req, domain.Invalid("quote_basis", "requires_price")
		}
		r, e := resolveBatchBasis(m, basis, revision)
		if e != nil {
			return req, e
		}
		req.QuoteReference = &r
		req.QuoteMapping = m.ReferenceMappingFingerprint()
		req.Snapshots = basis.Snapshots
	}
	return req, nil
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
	copy.Groups = append([]domain.MappingGroup{}, req.Groups...)
	for i := range copy.Groups {
		copy.Groups[i].Price = nil
		copy.Groups[i].QuoteBasis = nil
	}
	copy.Rows = append([]domain.MappingRow{}, req.Rows...)
	for i := range copy.Rows {
		copy.Rows[i].Price = nil
	}
	return copy
}
func formalIdentity(req domain.FormalBatchRequest) any {
	ids := []any{}
	for _, r := range req.Rows {
		ids = append(ids, []any{r.ModelID, r.Selected == nil || *r.Selected, r.BillingType, r.Multiplier, r.Adjustment, r.ReferenceTargets})
	}
	return ids
}
func (s *SQLStore) referenceFromSnapshots(ctx context.Context, c domain.BusinessConfig, m domain.Model, cache map[string]domain.PricingResult) (domain.ReferenceResult, error) {
	if m.ReferencePricing == nil {
		return domain.ReferenceResult{Items: []domain.ReferenceItem{}, Error: "尚未配置参考规则，可手动填写正式价。", Snapshots: map[string]string{}}, nil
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
	out := domain.MappingBatchResult{DraftRevision: req.DraftRevision, Items: []domain.MappingBatchItem{}, Groups: []domain.MappingGroupResult{}, Snapshots: map[string]string{}, CanApply: true}
	p, e := prepareMappings(c, req)
	if e != nil {
		return out, e
	}
	out.Items = p.items
	cache := map[string]domain.PricingResult{}
	for gi, g := range p.groups {
		m := p.config.Models[p.indices[gi]]
		ref, e := s.referenceFromSnapshots(ctx, p.config, m, cache)
		if e != nil {
			return out, e
		}
		status := ref.Error
		if status == "" {
			status = ref.Warning
		}
		if status == "" {
			status = "参考计算完成"
		}
		gr := domain.MappingGroupResult{PublicName: g.PublicName, ModelID: m.ID, TargetCount: targetCount(m), BillingType: req.BillingType, Multiplier: req.Multiplier, Items: ref.Items, Reference: ref.Reference, Suggested: ref.Suggested, Status: status, Warning: ref.Warning, Basis: batchBasis(m, ref.Snapshots, batchOriginal(c, g.PublicName), req.DraftRevision)}
		if m.ReferencePricing != nil {
			gr.BillingType = m.ReferencePricing.BillingType
			gr.Multiplier = m.ReferencePricing.Multiplier
		}
		if g.Price != nil {
			if e := g.Price.Price(m.ID).ValidatePublish(); e != nil {
				gr.Error = "正式价不完整或无效，请检查金额及免费确认"
				out.CanApply = false
			}
		}

		out.Groups = append(out.Groups, gr)
		for i := range out.Items {
			if out.Items[i].PublicName == g.PublicName && out.Items[i].Action != "skip" {
				out.Items[i].Reference = ref.Reference
				out.Items[i].Suggested = ref.Suggested
				out.Items[i].ReferenceStatus = status
				out.Items[i].Error = gr.Error
			}
		}
		for ch, token := range ref.Snapshots {
			out.Snapshots[ch] = token
		}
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
		if e := checkPricingSnapshots(ctx, tx, *c, req.Snapshots); e != nil {
			return nil, e
		}
		p, e := prepareMappings(*c, req)
		if e != nil {
			return nil, e
		}
		*c = p.config
		for gi, g := range p.groups {
			m := c.Models[p.indices[gi]]
			if m.ReferencePricing == nil {
				continue
			}
			var legacy map[string]string
			if len(req.Groups) == 0 {
				legacy = req.Snapshots
			}
			write, e := batchReferenceWrite(m, *m.ReferencePricing, g.Price, g.QuoteBasis, legacy, req.DraftRevision)
			if e != nil {
				return nil, e
			}
			if len(req.Groups) > 0 {
				evidence, err := referenceEvidence(ctx, tx, *c, m, write.Reference, req.Snapshots)
				if err != nil {
					return nil, err
				}
				if evidence.Error == "" && evidence.Warning == "" && evidence.Suggested != nil {
					write.ReviewMode = "calculated"
					write.ReviewedMapping = m.ReferenceMappingFingerprint()
					write.ReviewSnapshots = req.Snapshots
				} else if write.Price != nil && write.QuoteReference == nil {
					write.ReviewMode = "manual"
					write.ReviewedMapping = m.ReferenceMappingFingerprint()
				}
			}
			more, e := writeReferenceConfig(ctx, tx, c, m.ID, write)
			if e != nil {
				return nil, e
			}
			p.events = append(p.events, more...)
		}
		if len(p.events) == 0 {
			return nil, domain.ErrNoChange
		}
		return p.events, nil
	})
}
func (s *SQLStore) PreviewFormalBatch(ctx context.Context, req domain.FormalBatchRequest) (domain.MappingBatchResult, error) {
	out := domain.MappingBatchResult{DraftRevision: req.DraftRevision, Items: []domain.MappingBatchItem{}, Snapshots: map[string]string{}, CanApply: true}
	if e := req.ValidateBatchSize(); e != nil {
		return out, e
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
		rule := batchRule(m, domain.RequestBilling, domain.Money(domain.MoneyScale))
		if row.Adjustment != nil {
			rule.Adjustment = row.Adjustment
		}
		if row.BillingType != nil {
			rule.BillingType = *row.BillingType
		}
		if row.Multiplier != nil {
			rule.Multiplier = *row.Multiplier
		}
		if row.Adjustment != nil || row.BillingType != nil || row.Multiplier != nil || len(row.ReferenceTargets) > 0 {
			if e := editBatchReferenceTargets(m, &rule, row.ReferenceTargets); e != nil {
				return out, e
			}
			if e := rule.Validate(m); e != nil {
				return out, e
			}
			m.ReferencePricing = &rule
		}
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
		out.Groups = append(out.Groups, domain.MappingGroupResult{PublicName: m.PublicName, ModelID: m.ID, TargetCount: targetCount(m), BillingType: rule.BillingType, Multiplier: rule.Multiplier, Items: result.Items, Reference: result.Reference, Suggested: result.Suggested, Status: item.ReferenceStatus, Warning: result.Warning, Basis: batchBasis(m, result.Snapshots, &m, req.DraftRevision), Error: item.Error})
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
		if e := req.ValidateBatchSize(); e != nil {
			return nil, e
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
			if r.Price == nil && r.BillingType == nil && r.Multiplier == nil && r.Adjustment == nil && len(r.ReferenceTargets) == 0 {
				continue
			}
			m := c.Models[mi]
			billing := domain.RequestBilling
			if r.Price != nil {
				billing = r.Price.BillingType
			}
			rule := batchRule(m, billing, domain.Money(domain.MoneyScale))
			if r.Adjustment != nil {
				rule.Adjustment = r.Adjustment
			}
			if r.BillingType != nil {
				rule.BillingType = *r.BillingType
			}
			if r.Multiplier != nil {
				rule.Multiplier = *r.Multiplier
			}
			if e := editBatchReferenceTargets(m, &rule, r.ReferenceTargets); e != nil {
				return nil, e
			}
			write, e := batchReferenceWrite(m, rule, r.Price, r.QuoteBasis, req.Snapshots, req.DraftRevision)
			if e != nil {
				return nil, e
			}
			more, e := writeReferenceConfig(ctx, tx, c, r.ModelID, write)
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
