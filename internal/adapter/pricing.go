package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const MaxPricingBytes = 2 << 20

var priceNumber = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]{1,2})?$`)

func pricingNumber(raw json.RawMessage) (*big.Rat, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, errors.New("missing_price")
	}
	s := string(raw)
	if raw[0] == '"' {
		if json.Unmarshal(raw, &s) != nil {
			return nil, errors.New("invalid_number")
		}
	}
	if len(s) > 64 || !priceNumber.MatchString(s) {
		return nil, errors.New("invalid_number")
	}
	// API strings and expr literals use decimal integers. Rat.SetString alone
	// treats a leading zero as octal ("012" would incorrectly become 10).
	var r *big.Rat
	var ok bool
	if !strings.ContainsAny(s, ".eE") {
		var n *big.Int
		n, ok = new(big.Int).SetString(s, 10)
		if ok {
			r = new(big.Rat).SetInt(n)
		}
	} else {
		r, ok = new(big.Rat).SetString(s)
	}
	if !ok || r.Sign() < 0 {
		return nil, errors.New("invalid_number")
	}
	return r, nil
}
func (c *ToolClient) FetchPricing(ctx context.Context, source domain.PricingSource, headers map[string]string) ([]byte, error) {
	if e := source.Validate(); e != nil {
		return nil, e
	}
	if e := domain.ValidatePricingHeaders(headers); e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, "GET", source.URL, nil)
	if e != nil {
		return nil, errors.New("价格地址无效")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", domain.BrowserUserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, e := c.client.Do(req)
	if e != nil {
		return nil, errors.New("价格请求未完成，请检查地址、网络或认证配置")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		if source.Format == "sub2api" && resp.StatusCode == http.StatusNotFound {
			return nil, errors.New("Sub2API模型广场未开放或价格地址不存在，请向渠道方确认，或导入模型广场JSON")
		}
		return nil, fmt.Errorf("价格接口返回 HTTP %d，请检查登录状态、访问权限或价格地址", resp.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, MaxPricingBytes+1))
	if e != nil || len(raw) > MaxPricingBytes {
		return nil, errors.New("价格响应读取失败或超过2MiB")
	}
	return raw, nil
}

// ParseNewAPIPricing returns per-model errors without inventing prices for unsupported rows.
func ParseNewAPIPricing(raw []byte, source domain.PricingSource) (domain.PricingResult, error) {
	out := domain.PricingResult{Items: []domain.SourcePrice{}, Groups: map[string]domain.Money{}, FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(raw) > MaxPricingBytes {
		return out, errors.New("价格响应超过2MiB")
	}
	var doc struct {
		Success bool `json:"success"`
		Data    []struct {
			ModelName       string          `json:"model_name"`
			QuotaType       *int            `json:"quota_type"`
			ModelRatio      json.RawMessage `json:"model_ratio"`
			ModelPrice      json.RawMessage `json:"model_price"`
			Completion      json.RawMessage `json:"completion_ratio"`
			Cache           json.RawMessage `json:"cache_ratio"`
			CreateCache     json.RawMessage `json:"create_cache_ratio"`
			Audio           json.RawMessage `json:"audio_ratio"`
			AudioCompletion json.RawMessage `json:"audio_completion_ratio"`
			Groups          []string        `json:"enable_groups"`
			Endpoints       []string        `json:"supported_endpoint_types"`
			Mode            string          `json:"billing_mode"`
			Expr            string          `json:"billing_expr"`
		} `json:"data"`
		Groups map[string]json.RawMessage `json:"group_ratio"`
	}
	var extensions struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(raw, &extensions)
	if json.Unmarshal(raw, &doc) != nil || !doc.Success || doc.Data == nil || len(doc.Data) > 10000 {
		return out, errors.New("响应不是可用的NewAPI价格JSON，请检查登录状态和接口格式")
	}
	if source.UnitsPerCNY <= 0 || source.DisplayMultiplier <= 0 {
		return out, errors.New("请填写有效的渠道金额换算")
	}
	for k, v := range doc.Groups {
		r, e := pricingNumber(v)
		if e != nil {
			return out, errors.New("分组倍率格式无效")
		}
		m, e := domain.MoneyFromRat(r)
		if e != nil {
			return out, e
		}
		out.Groups[k] = m
	}
	groupRaw, groupExists := doc.Groups[source.Group]
	groupRatio, groupErr := pricingNumber(groupRaw)
	seen := map[string]bool{}
	for rowIndex, r := range doc.Data {
		if !domain.ValidName(r.ModelName, 256) || seen[r.ModelName] {
			return out, errors.New("价格清单包含无效或重复模型名称")
		}
		seen[r.ModelName] = true
		p := domain.SourcePrice{ModelName: r.ModelName, Groups: r.Groups, Protocols: []domain.Protocol{}}
		for _, ep := range r.Endpoints {
			var v domain.Protocol
			switch ep {
			case "openai":
				v = domain.Chat
			case "openai-response", "openai_responses":
				v = domain.Responses
			case "anthropic":
				v = domain.Messages
			case "gemini":
				v = domain.Gemini
			}
			if v != "" {
				found := false
				for _, old := range p.Protocols {
					found = found || old == v
				}
				if !found {
					p.Protocols = append(p.Protocols, v)
				}
			}
		}
		special := false
		for key, value := range extensions.Data[rowIndex] {
			if key == "image_ratio" || key == "pricing_tiers" || key == "tiers" || key == "image_prices" || key == "extra_price" {
				if string(value) != "null" {
					special = true
				}
			}
		}
		eligible := false
		for _, g := range r.Groups {
			eligible = eligible || g == source.Group
		}
		switch {
		case special:
			p.Error = "存在图像、音频或额外计费维度，请手动核对定价"
		case r.Mode != "" && r.Mode != "ratio" && r.Mode != "tiered_expr":
			p.Error = "未知定价格式，请手动定价"
		case !eligible:
			p.Error = "模型不属于所选价格分组"
		case !groupExists || groupErr != nil:
			p.Error = "所选分组缺少倍率，请检查价格来源"
		}
		if r.QuotaType == nil || (*r.QuotaType != 0 && *r.QuotaType != 1) {
			p.BillingType = ""
		} else if r.QuotaType != nil && *r.QuotaType == 1 {
			p.BillingType = domain.RequestBilling
		} else {
			p.BillingType = domain.TokenBilling
		}
		isExpression := r.Mode == "tiered_expr" || r.Expr != ""
		// Classification describes the source syntax, independently of the
		// selected group or whether its monetary amounts can be used here.
		p.BillingKind = "unknown"
		if special {
			p.BillingKind = "complex"
		} else if r.Mode == "" || r.Mode == "ratio" || r.Mode == "tiered_expr" {
			if isExpression {
				if parsed, err := parsePricingExpression(r.Expr); err == nil {
					p.BillingKind = string(parsed.billing)
				} else if _, err := parseTieredPricingExpression(r.Expr); err == nil {
					p.BillingKind = "token"
				} else {
					p.BillingKind = "complex"
				}
			} else if p.BillingType != "" {
				p.BillingKind = string(p.BillingType)
			}
		}
		if !isExpression && p.BillingType == "" && p.Error == "" {
			p.Error = "未知计费类型"
		}
		if p.Error == "" {
			factor := new(big.Rat).Mul(groupRatio, domain.MoneyRat(source.DisplayMultiplier))
			factor.Quo(factor, domain.MoneyRat(source.UnitsPerCNY))
			p.PagePrice = &domain.QuoteAmounts{}
			convert := func(v *big.Rat) (*domain.Money, error) {
				m, e := domain.MoneyFromRat(new(big.Rat).Mul(v, factor))
				if e != nil {
					return nil, e
				}
				if v.Sign() > 0 && factor.Sign() > 0 && m == 0 {
					return nil, errors.New("价格精度不足，请手动定价")
				}
				return &m, nil
			}
			if isExpression {
				prices, err := parsePricingExpression(r.Expr)
				if err != nil {
					if schedule, e := parseTieredPricingExpression(r.Expr); e == nil {
						p.Tiered, p.PageTiered, e = convertTierExpression(schedule, source, groupRatio)
						p.PagePrice = nil
						if e != nil {
							p.Error = "阶梯价格无效或超出精度范围，请手动核对"
						} else {
							p.BillingType = domain.TokenBilling
						}
					} else {
						p.Error = err.Error()
					}
				} else {
					p.BillingType = prices.billing
					p.CacheWriteMode = "duration"
					for name, dest := range map[string]**domain.Money{"input": &p.Input, "output": &p.Output, "cache_read": &p.CacheRead, "cache_write": &p.CacheWrite, "cache_write_1h": &p.CacheWrite1h, "cache_write_12h": &p.CacheWrite12h, "audio_input": &p.AudioInput, "audio_output": &p.AudioOutput, "per_request": &p.PerRequest} {
						if value, ok := prices.values[name]; ok {
							*dest, err = convert(value)
							if err != nil {
								p.Error = "表达式价格无效或超出精度范围，请手动定价"
								break
							}
						}
					}
				}
			} else if p.BillingType == domain.RequestBilling {
				v, e := pricingNumber(r.ModelPrice)
				if e == nil {
					p.PerRequest, e = convert(v)
				}
				if e != nil {
					p.Error = "按次价格缺失、无效或超出精度范围"
				}
			} else {
				input, e := pricingNumber(r.ModelRatio)
				if e == nil {
					input.Mul(input, big.NewRat(2, 1))
					p.Input, e = convert(input)
				}
				completion, ce := pricingNumber(r.Completion)
				if e == nil && ce == nil {
					p.Output, e = convert(new(big.Rat).Mul(input, completion))
				} else {
					e = errors.New("missing_price")
				}
				if e != nil {
					p.Error = "输入或输出价格缺失、无效或超出精度范围"
				} else {
					for i, field := range []json.RawMessage{r.Cache, r.CreateCache} {
						if len(field) == 0 || string(field) == "null" {
							continue
						}
						ratio, ce := pricingNumber(field)
						var value *domain.Money
						if ce == nil {
							value, ce = convert(new(big.Rat).Mul(input, ratio))
						}
						if ce != nil {
							p.Error = "缓存价格无效"
							break
						}
						if i == 0 {
							p.CacheRead = value
						} else {
							p.CacheWrite = value
						}
					}
				}
			}
		}
		// Audio coefficients are relative to ordinary input, independently of
		// completion pricing. Missing fields never invent an audio quote.
		if p.Error == "" && !isExpression && p.BillingType == domain.TokenBilling {
			hasInput := len(r.Audio) > 0 && string(r.Audio) != "null"
			hasOutput := len(r.AudioCompletion) > 0 && string(r.AudioCompletion) != "null"
			if hasInput || hasOutput {
				base, err := pricingNumber(r.ModelRatio)
				audio := big.NewRat(1, 1)
				if err == nil && hasInput {
					audio, err = pricingNumber(r.Audio)
				}
				factor := new(big.Rat).Mul(groupRatio, domain.MoneyRat(source.DisplayMultiplier))
				factor.Quo(factor, domain.MoneyRat(source.UnitsPerCNY))
				if err == nil {
					base.Mul(base, big.NewRat(2, 1)).Mul(base, audio)
					for i, dest := range []**domain.Money{&p.AudioInput, &p.AudioOutput} {
						if i == 0 && !hasInput || i == 1 && !hasOutput {
							continue
						}
						amount := new(big.Rat).Set(base)
						if i == 1 {
							var completion *big.Rat
							completion, err = pricingNumber(r.AudioCompletion)
							if err != nil {
								break
							}
							amount.Mul(amount, completion)
						}
						amount.Mul(amount, factor)
						var converted domain.Money
						converted, err = domain.MoneyFromRat(amount)
						if err != nil || amount.Sign() > 0 && converted == 0 {
							err = domain.ErrMoney
							break
						}
						*dest = &converted
					}
				}
				if err != nil {
					p.Error = "音频价格无效或超出精度范围，请手动核对定价"
				}
			}
		}

		if p.Error == "" && p.Tiered == nil {
			page := domain.QuoteAmounts{CacheWriteMode: p.CacheWriteMode}
			a := []*domain.Money{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.AudioInput, p.AudioOutput, p.CacheWrite1h, p.CacheWrite12h, p.PerRequest}
			b := []**domain.Money{&page.Input, &page.Output, &page.CacheRead, &page.CacheWrite, &page.AudioInput, &page.AudioOutput, &page.CacheWrite1h, &page.CacheWrite12h, &page.PerRequest}
			for i, v := range a {
				if v != nil {
					n, e := domain.MoneyFromRat(new(big.Rat).Mul(domain.MoneyRat(*v), domain.MoneyRat(source.UnitsPerCNY)))
					if e != nil {
						return out, e
					}
					*b[i] = &n
				}
			}
			p.PagePrice = &page
		}
		if p.Error != "" {
			p.Tiered, p.PageTiered = nil, nil
			p.QuoteAmounts = domain.QuoteAmounts{}
			p.PagePrice = nil
		}
		out.Items = append(out.Items, p)
	}
	return out, nil
}
