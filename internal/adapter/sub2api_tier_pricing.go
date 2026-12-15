package adapter

import (
	"encoding/json"
	"strconv"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func parsePlazaIntervals(p domain.SourcePrice, m plazaModel, g plazaGroup, source domain.PricingSource, intervals []json.RawMessage) domain.SourcePrice {
	fail := func(message string) domain.SourcePrice {
		p.Tiered, p.PageTiered = nil, nil
		p.CacheWriteTierOptions = nil
		p.CacheWriteOptions = nil
		p.CacheWriteChoiceRequired = false
		p.SelectedCacheWrite = ""
		p.BillingKind, p.Error = "complex", message
		return p
	}
	if p.BillingType != domain.TokenBilling || len(intervals) > domain.MaxPriceTiers {
		return fail("上下文阶梯必须为按量计费，且不能超过32档")
	}
	p.Tiered = &domain.TieredQuote{Basis: "context_length"}
	p.PageTiered = &domain.TieredQuote{Basis: "context_length"}
	var previous int64
	for i, raw := range intervals {
		var bounds struct {
			Min *int64 `json:"min_tokens"`
			Max *int64 `json:"max_tokens"`
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &bounds) != nil || json.Unmarshal(raw, &fields) != nil || bounds.Min == nil || *bounds.Min != previous {
			return fail("上下文阶梯存在缺口、重叠或无效起点")
		}
		var upTo *int64
		if bounds.Max == nil {
			if i != len(intervals)-1 {
				return fail("只有最后一个上下文档位可以无上限")
			}
		} else {
			if i == len(intervals)-1 || *bounds.Max <= previous || *bounds.Max > domain.MaxTierTokens {
				return fail("上下文阶梯上限无效或缺少无上限终档")
			}
			// Sub2API ContextPricingSchedule exports (min, max] segments.
			// Keep the inclusive maximum; its plaza frontend currently disagrees.
			n := *bounds.Max
			upTo = &n
			previous = *bounds.Max
		}
		for _, key := range []string{"min_tokens", "max_tokens", "tier_label", "sort_order"} {
			delete(fields, key)
		}
		if presentPrice(fields["intervals"]) {
			return fail("不支持嵌套上下文阶梯")
		}
		if presentPrice(fields["billing_mode"]) {
			var mode string
			if json.Unmarshal(fields["billing_mode"], &mode) != nil || mode != "token" {
				return fail("阶梯内包含其他计费方式")
			}
		}
		fields["billing_mode"] = json.RawMessage(`"token"`)
		// Each interval must supply its own required prices. Never substitute
		// the model's first-tier price or an unrelated official tier.
		leaf := plazaModel{Name: m.Name, Platform: m.Platform, Pricing: fields}
		one := g
		one.Models = []plazaModel{leaf}
		payload, _ := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"groups": []plazaGroup{one}}})
		s := source
		s.Group = strconv.FormatInt(g.ID, 10)
		parsed, err := ParseSub2APIPricing(payload, s)
		if err != nil || len(parsed.Items) != 1 {
			return fail("上下文阶梯价格解析失败")
		}
		price := parsed.Items[0]
		if price.PagePrice == nil || price.Error != "" && !price.CacheWriteChoiceRequired {
			return fail("上下文阶梯价格不可用：" + price.Error)
		}
		p.Tiered.Tiers = append(p.Tiered.Tiers, domain.QuoteTier{UpTo: upTo, QuoteAmounts: price.QuoteAmounts})
		p.PageTiered.Tiers = append(p.PageTiered.Tiers, domain.QuoteTier{UpTo: upTo, QuoteAmounts: *price.PagePrice})
		p.CacheWriteTierOptions = append(p.CacheWriteTierOptions, domain.TierCacheWriteOptions{UpTo: upTo, Options: price.CacheWriteOptions})
		if i == 0 {
			p.CacheWriteOptions = price.CacheWriteOptions
			p.SelectedCacheWrite = price.SelectedCacheWrite
		}
		if price.SelectedCacheWrite != p.SelectedCacheWrite {
			p.SelectedCacheWrite = ""
		}
		if price.CacheWriteChoiceRequired {
			p.CacheWriteChoiceRequired = true
			p.Error = price.Error
		}
	}
	// One reference kind must cover every tier that supplies cache-write prices.
	// Never silently select standard in one tier and 1h in another.
	var common []domain.CacheWriteOption
	for _, tier := range p.CacheWriteTierOptions {
		if len(tier.Options) == 0 {
			continue
		}
		if common == nil {
			common = append([]domain.CacheWriteOption{}, tier.Options...)
			continue
		}
		kept := common[:0]
		for _, option := range common {
			for _, candidate := range tier.Options {
				if candidate.Kind == option.Kind {
					kept = append(kept, option)
					break
				}
			}
		}
		common = kept
	}
	p.CacheWriteOptions = common
	if source.CacheWriteChoices[m.Name] == "" {
		if len(common) > 0 {
			// Select the last common duration, then reapply it to every tier.
			// Per-tier defaults can differ when the available durations differ.
			p.SelectedCacheWrite = common[len(common)-1].Kind
			p.CacheWriteChoiceRequired, p.Error = false, ""
			for i, tier := range p.CacheWriteTierOptions {
				for _, option := range tier.Options {
					if option.Kind == p.SelectedCacheWrite {
						actual, page := option.Price, option.PagePrice
						p.Tiered.Tiers[i].CacheWrite = &actual
						p.PageTiered.Tiers[i].CacheWrite = &page
						break
					}
				}
			}
		} else {
			for _, tier := range p.CacheWriteTierOptions {
				if len(tier.Options) > 0 {
					p.SelectedCacheWrite = ""
					p.CacheWriteChoiceRequired = true
					p.Error = "各阶梯没有共同的缓存写参考类型，请手动报价"
					break
				}
			}
		}
	}
	if p.CacheWriteChoiceRequired {
		p.SelectedCacheWrite = ""
		for i := range p.Tiered.Tiers {
			p.Tiered.Tiers[i].CacheWrite = nil
			p.PageTiered.Tiers[i].CacheWrite = nil
		}
	}
	if len(intervals) == 1 {
		p.QuoteAmounts = p.Tiered.Tiers[0].QuoteAmounts
		p.PagePrice = &p.PageTiered.Tiers[0].QuoteAmounts
		p.Tiered, p.PageTiered = nil, nil
		p.CacheWriteTierOptions = nil
		return p
	}
	if p.Tiered.Validate(false) != nil {
		return fail("上下文阶梯价格或区间无效")
	}
	return p
}
