package adapter

import (
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

type plazaModel struct {
	Name             string                     `json:"name"`
	Platform         string                     `json:"platform"`
	Pricing          map[string]json.RawMessage `json:"pricing"`
	Official         map[string]json.RawMessage `json:"official_pricing"`
	Time             json.RawMessage            `json:"time_pricing"`
	LongContextBasis string                     `json:"long_context_basis"`
}

type plazaGroup struct {
	ID       int64           `json:"id"`
	Name     string          `json:"name"`
	Rate     json.RawMessage `json:"rate_multiplier"`
	UserRate json.RawMessage `json:"user_rate_multiplier"`
	Peak     bool            `json:"peak_rate_enabled"`
	Models   []plazaModel    `json:"models"`
}

func presentPrice(raw json.RawMessage) bool {
	return len(raw) != 0 && string(raw) != "null"
}

// ParseSub2APIPricing consumes the public model-plaza contract. Token prices
// are per token, and pricing (not official_pricing) is the site's charge basis.
func ParseSub2APIPricing(raw []byte, source domain.PricingSource) (domain.PricingResult, error) {
	out := domain.PricingResult{Items: []domain.SourcePrice{}, Groups: map[string]domain.Money{}, GroupNames: map[string]string{}, FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(raw) > MaxPricingBytes {
		return out, errors.New("价格响应超过2MiB")
	}
	var doc struct {
		Code *int `json:"code"`
		Data struct {
			Groups []plazaGroup `json:"groups"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Code == nil || *doc.Code != 0 || doc.Data.Groups == nil || len(doc.Data.Groups) > 2000 {
		return out, errors.New("响应不是可用的Sub2API模型广场JSON，请检查模型广场是否开放及登录权限")
	}
	if source.UnitsPerCNY <= 0 || source.DisplayMultiplier <= 0 {
		return out, errors.New("请填写有效的渠道金额换算")
	}
	selected := -1
	nameMatches := 0
	total := 0
	for i, g := range doc.Data.Groups {
		id := strconv.FormatInt(g.ID, 10)
		if g.ID <= 0 || !domain.ValidName(g.Name, 256) || out.GroupNames[id] != "" {
			return out, errors.New("模型广场包含无效或重复分组ID")
		}
		rate := g.Rate
		// A user's negotiated rate replaces the default group rate.
		if presentPrice(g.UserRate) {
			rate = g.UserRate
		}
		ratio, err := pricingNumber(rate)
		if err != nil {
			return out, errors.New("模型广场分组倍率缺失或无效")
		}
		value, err := domain.MoneyFromRat(ratio)
		if err != nil || (ratio.Sign() > 0 && value == 0) {
			return out, errors.New("模型广场分组倍率超出精度范围")
		}
		out.Groups[id], out.GroupNames[id] = value, g.Name
		if source.Group == id {
			selected = i
		}
		if source.Group == g.Name {
			nameMatches++
		}
		total += len(g.Models)
		if total > 10000 {
			return out, errors.New("模型广场模型数量超过10000")
		}
		seen := map[string]bool{}
		for _, m := range g.Models {
			if !domain.ValidName(m.Name, 256) || seen[m.Name] {
				return out, errors.New("同一分组包含无效或重复模型名称")
			}
			seen[m.Name] = true
		}
	}
	if selected < 0 && nameMatches == 1 {
		for i, g := range doc.Data.Groups {
			if source.Group == g.Name {
				selected = i
			}
		}
	}
	if selected < 0 {
		// Return the catalog so a first test can populate the group picker.
		seen := map[string]bool{}
		for _, g := range doc.Data.Groups {
			for _, m := range g.Models {
				if !seen[m.Name] {
					out.Items = append(out.Items, domain.SourcePrice{ModelName: m.Name, BillingKind: "unknown", Error: "请先选择模型广场价格分组（建议使用分组ID），再重新获取"})
					seen[m.Name] = true
				}
			}
		}
		return out, nil
	}
	g := doc.Data.Groups[selected]
	id := strconv.FormatInt(g.ID, 10)
	rate := g.Rate
	if presentPrice(g.UserRate) {
		rate = g.UserRate
	}
	ratio, _ := pricingNumber(rate) // Validated above; retain precision before converting money.
	factor := new(big.Rat).Mul(ratio, domain.MoneyRat(source.DisplayMultiplier))
	for _, m := range g.Models {
		p := domain.SourcePrice{ModelName: m.Name, Groups: []string{id}, Protocols: []domain.Protocol{}, BillingKind: "unknown"}
		// Platform names alone do not prove support for a particular endpoint.
		var mode string
		_ = json.Unmarshal(m.Pricing["billing_mode"], &mode)
		switch mode {
		case "token":
			p.BillingType, p.BillingKind = domain.TokenBilling, "token"
		case "per_request":
			p.BillingType, p.BillingKind = domain.RequestBilling, "request"
		default:
			p.BillingKind, p.Error = "complex", "未提供可用的固定按量或按次价格，请手动定价"
		}
		if reason := unsupportedPlazaPricing(m, g); reason != "" {
			p.BillingKind, p.Error = "complex", reason
		}
		if p.Error == "" && presentPrice(m.Pricing["intervals"]) {
			var intervals []json.RawMessage
			if json.Unmarshal(m.Pricing["intervals"], &intervals) != nil {
				p.Error = "上下文阶梯格式无效，请核对来源"
			} else if len(intervals) > 0 {
				out.Items = append(out.Items, parsePlazaIntervals(p, m, g, source, intervals))
				continue
			}
		}
		if p.Error == "" {
			values := map[string]*big.Rat{}
			for _, key := range []string{"input_price", "output_price", "cache_read_price", "cache_write_price", "per_request_price"} {
				if mode == "token" && key == "per_request_price" || mode == "per_request" && key != "per_request_price" {
					continue
				}
				v, err := resolvedPlazaPrice(m, key)
				if err != nil {
					p.Error = "模型价格或倍率无效，请手动核对"
					break
				}
				if v != nil {
					values[key] = v
				}
			}
			if p.Error == "" && (mode == "token" && (values["input_price"] == nil || values["output_price"] == nil) || mode == "per_request" && values["per_request_price"] == nil) {
				p.Error = "模型缺少必要价格，未使用官方参考价替代"
			}
			if p.Error == "" {
				p.PagePrice = &domain.QuoteAmounts{}
				for key, dest := range map[string]**domain.Money{"input_price": &p.Input, "output_price": &p.Output, "cache_read_price": &p.CacheRead, "cache_write_price": &p.CacheWrite, "per_request_price": &p.PerRequest} {
					v := values[key]
					if v == nil {
						continue
					}
					v = new(big.Rat).Mul(v, factor)
					if mode == "token" {
						v.Mul(v, big.NewRat(1000000, 1))
					}
					page, err := checkedPlazaMoney(v)
					if err != nil {
						p.Error = "页面价格超出金额精度范围，请手动定价"
						break
					}
					actual, err := checkedPlazaMoney(new(big.Rat).Quo(v, domain.MoneyRat(source.UnitsPerCNY)))
					if err != nil {
						p.Error = "人民币价格超出金额精度范围，请手动定价"
						break
					}
					*dest = &actual
					switch key {
					case "input_price":
						p.PagePrice.Input = &page
					case "output_price":
						p.PagePrice.Output = &page
					case "cache_read_price":
						p.PagePrice.CacheRead = &page
					case "cache_write_price":
						p.PagePrice.CacheWrite = &page
					case "per_request_price":
						p.PagePrice.PerRequest = &page
					}
				}
			}
		}
		if p.Error != "" {
			p.QuoteAmounts, p.PagePrice = domain.QuoteAmounts{}, nil
		}
		if p.Error == "" && mode == "token" {
			applyPlazaCacheWrite(&p, m, source, factor)
		}
		out.Items = append(out.Items, p)
	}
	return out, nil
}

func checkedPlazaMoney(v *big.Rat) (domain.Money, error) {
	m, err := domain.MoneyFromRat(v)
	if err == nil && v.Sign() > 0 && m == 0 {
		err = errors.New("price_precision")
	}
	return m, err
}

func resolvedPlazaPrice(m plazaModel, key string) (*big.Rat, error) {
	if presentPrice(m.Pricing[key]) {
		return pricingNumber(m.Pricing[key])
	}
	multiplierKey := strings.TrimSuffix(key, "_price") + "_multiplier"
	if !presentPrice(m.Pricing[multiplierKey]) {
		return nil, nil
	}
	base, err := pricingNumber(m.Official[key])
	if err != nil {
		return nil, err
	}
	multiplier, err := pricingNumber(m.Pricing[multiplierKey])
	if err != nil {
		return nil, err
	}
	return new(big.Rat).Mul(base, multiplier), nil
}

func unsupportedPlazaPricing(m plazaModel, g plazaGroup) string {
	if strings.HasPrefix(strings.ToLower(m.Name), "deepseek-tools-") {
		return "按工具调用、字符或音频时长计费，不能作为每请求价格，请手动定价"
	}
	if g.Peak || presentPrice(m.Time) {
		return "存在峰谷或分时价格，无法同步为单一报价，请手动定价"
	}
	if m.LongContextBasis != "" && m.LongContextBasis != "whole_request" {
		return "该上下文计费规则不是整次分档，暂不能生成阶梯报价"
	}
	for key, raw := range m.Pricing {
		if !presentPrice(raw) {
			continue
		}
		switch key {
		case "billing_mode", "input_price", "output_price", "cache_read_price", "cache_write_price", "per_request_price", "input_multiplier", "output_multiplier", "cache_read_multiplier", "cache_write_multiplier", "intervals":
			continue
		case "cache_write_1h_price", "cache_write_12h_price":
			var mode string
			_ = json.Unmarshal(m.Pricing["billing_mode"], &mode)
			if mode != "token" {
				return "按次价格包含缓存写入维度，请手动核对定价"
			}
			continue
		case "image_input_price", "image_output_price":
			if zero, err := pricingNumber(raw); err == nil && zero.Sign() == 0 {
				continue
			}
			return "存在非零或无效的图片计费价格，请手动核对"
		default:
			return "存在图片、音频、视频或其他额外计费维度，请手动定价"
		}
	}
	return ""
}

// CacheWriteOptions retain each explicit duration. Only a resolved selection is
// copied to the single cache-write quote field consumed by reference pricing.
func applyPlazaCacheWrite(p *domain.SourcePrice, m plazaModel, source domain.PricingSource, factor *big.Rat) {
	p.CacheWrite, p.PagePrice.CacheWrite = nil, nil
	for _, variant := range []struct{ kind, key string }{{"standard", "cache_write_price"}, {"1h", "cache_write_1h_price"}, {"12h", "cache_write_12h_price"}} {
		v, err := resolvedPlazaPrice(m, variant.key)
		if err != nil {
			p.Error = "缓存写入价格无效，请手动核对"
			return
		}
		if v == nil {
			continue
		}
		pageValue := new(big.Rat).Mul(v, factor)
		pageValue.Mul(pageValue, big.NewRat(1000000, 1))
		page, err := checkedPlazaMoney(pageValue)
		if err != nil {
			p.Error = "缓存写入价格超出金额精度范围，请手动核对"
			return
		}
		actual, err := checkedPlazaMoney(new(big.Rat).Quo(pageValue, domain.MoneyRat(source.UnitsPerCNY)))
		if err != nil {
			p.Error = "缓存写入价格超出金额精度范围，请手动核对"
			return
		}
		p.CacheWriteOptions = append(p.CacheWriteOptions, domain.CacheWriteOption{Kind: variant.kind, PagePrice: page, Price: actual})
	}
	choice := source.CacheWriteChoices[m.Name]
	if choice == "" && len(p.CacheWriteOptions) > 0 {
		choice = p.CacheWriteOptions[len(p.CacheWriteOptions)-1].Kind
	}
	if choice != "" {
		for _, option := range p.CacheWriteOptions {
			if option.Kind == choice {
				p.SelectedCacheWrite = choice
				actual, page := option.Price, option.PagePrice
				p.CacheWrite, p.PagePrice.CacheWrite = &actual, &page
				return
			}
		}
		p.CacheWriteChoiceRequired = true
		p.Error = "原选缓存写入档位已不可用，请重新选择参考价"
	}
}
