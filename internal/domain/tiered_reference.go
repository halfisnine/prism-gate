package domain

import (
	"fmt"
	"sort"
	"strings"
)

func referenceTierAverage(rule ReferencePricing, items []ReferenceItem) (ReferenceResult, error) {
	out := ReferenceResult{Items: items, Snapshots: map[string]string{}}
	basis := ""
	boundaries := map[int64]bool{}
	for _, item := range items {
		if !item.Enabled || item.Weight == 0 || item.Status == "different_billing" {
			continue
		}
		if item.Status != "included" || item.Price == nil {
			out.Error = "参与目标缺少可用价格，请补齐或关闭参与。"
			return out, nil
		}
		if tiered := item.Price.Tiered; tiered != nil {
			if tiered.Validate(false) != nil || !item.Price.QuoteAmounts.Empty() {
				out.Error = "来源阶梯无效，请重新获取。"
				return out, nil
			}
			if basis != "" && basis != tiered.Basis {
				out.Error = "来源阶梯的上下文判断指标不同，无法直接加权。"
				return out, nil
			}
			basis = tiered.Basis
			for _, tier := range tiered.Tiers {
				if tier.UpTo != nil {
					boundaries[*tier.UpTo] = true
				}
			}
		}
	}
	if len(boundaries)+1 > MaxPriceTiers {
		out.Error = "合并后的阶梯超过32档，请减少来源或手动定价。"
		return out, nil
	}
	ordered := make([]int64, 0, len(boundaries))
	for n := range boundaries {
		ordered = append(ordered, n)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	base := FormalQuote{BillingType: TokenBilling, Tiered: &TieredQuote{Basis: basis}}
	suggested := FormalQuote{BillingType: TokenBilling, Tiered: &TieredQuote{Basis: basis}}
	start := int64(0)
	warnings := []string{}
	for i := 0; i <= len(ordered); i++ {
		flat := make([]ReferenceItem, len(items))
		copy(flat, items)
		for j := range flat {
			if p := flat[j].Price; p != nil && p.Tiered != nil {
				copy := *p
				copy.QuoteAmounts = p.Tiered.At(start)
				copy.Tiered = nil
				flat[j].Price = &copy
			}
		}
		result, err := ReferenceAverage(rule, flat)
		if err != nil {
			return out, err
		}
		if result.Error != "" {
			out.Error = fmt.Sprintf("第%d档：%s", i+1, result.Error)
			return out, nil
		}
		if result.Reference == nil || result.Suggested == nil {
			out.Error = "阶梯参考计算失败。"
			return out, nil
		}
		var upTo *int64
		if i < len(ordered) {
			n := ordered[i]
			upTo = &n
			start = n + 1
		}
		base.Tiered.Tiers = append(base.Tiered.Tiers, QuoteTier{UpTo: upTo, QuoteAmounts: result.Reference.QuoteAmounts})
		suggested.Tiered.Tiers = append(suggested.Tiered.Tiers, QuoteTier{UpTo: upTo, QuoteAmounts: result.Suggested.QuoteAmounts})
		if result.Warning != "" {
			warnings = append(warnings, fmt.Sprintf("第%d档：%s", i+1, result.Warning))
		}
	}
	out.Reference, out.Suggested = &base, &suggested
	out.Warning = strings.Join(warnings, " ")
	return out, nil
}
