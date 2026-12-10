// Package catalog renders published public models and exact silvermoon prices.
package catalog

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/halfisnine/prism-gate/internal/domain"
)

type Model struct {
	Name      string
	Protocols []domain.Protocol
}
type Catalog struct {
	models []Model
	prices json.RawMessage
}

func endpoints(ps []domain.Protocol) []string {
	out := []string{}
	for _, p := range ps {
		switch p {
		case domain.Chat:
			out = append(out, "openai")
		case domain.Responses:
			out = append(out, "openai-response")
		case domain.Messages:
			out = append(out, "anthropic")
		case domain.Gemini:
			out = append(out, "gemini")
		}
	}
	return out
}
func has(ps []domain.Protocol, p domain.Protocol) bool {
	for _, v := range ps {
		if v == p {
			return true
		}
	}
	return false
}
func number(n, d int64) json.RawMessage {
	s := new(big.Rat).SetFrac(big.NewInt(n), big.NewInt(d)).FloatString(40)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return json.RawMessage(s)
}
func Build(config domain.BusinessConfig) (*Catalog, error) {
	if e := config.ValidatePricingExport(); e != nil {
		return nil, e
	}
	c := &Catalog{models: []Model{}}
	byPrice := map[string]domain.Price{}
	for _, p := range config.Prices {
		byPrice[p.ModelID] = p
	}
	prices := []map[string]any{}
	for _, m := range config.Models {
		c.models = append(c.models, Model{m.PublicName, append([]domain.Protocol{}, m.Protocols...)})
		p, ok := byPrice[m.ID]
		if !ok {
			continue // Unpriced models remain discoverable; never invent a free quote.
		}
		if err := p.ValidatePublish(); err != nil {
			return nil, err
		}
		if p.Currency == "CNY" && config.Settings.PricingExport == nil {
			continue
		}
		row := map[string]any{"model_name": m.PublicName, "owner_by": "PrismGate", "enable_groups": []string{"default"}, "supported_endpoint_types": endpoints(m.Protocols), "billing_mode": "ratio"}
		if p.BillingType == domain.RequestBilling {
			row["quota_type"] = 1
			if p.Currency == "CNY" {
				row["model_price"] = number(int64(*p.PerRequest), int64(config.Settings.PricingExport.CNYPerUnit))
			} else {
				row["model_price"] = json.RawMessage(p.PerRequest.String())
			}
		} else {
			row["quota_type"] = 0
			if p.Currency == "CNY" {
				ratio := new(big.Rat).SetFrac(big.NewInt(int64(*p.Input)), new(big.Int).Mul(big.NewInt(2), big.NewInt(int64(config.Settings.PricingExport.CNYPerUnit))))
				row["model_ratio"] = json.RawMessage(ratio.FloatString(40))
			} else {
				row["model_ratio"] = number(int64(*p.Input), 2*domain.MoneyScale)
			}
			if *p.Input == 0 {
				row["completion_ratio"] = 1
				if p.CacheRead != nil {
					row["cache_ratio"] = 1
				}
				if p.CacheWrite != nil {
					row["create_cache_ratio"] = 1
				}
			} else {
				row["completion_ratio"] = number(int64(*p.Output), int64(*p.Input))
				if p.CacheRead != nil {
					row["cache_ratio"] = number(int64(*p.CacheRead), int64(*p.Input))
				}
				if p.CacheWrite != nil {
					row["create_cache_ratio"] = number(int64(*p.CacheWrite), int64(*p.Input))
				}
			}
		}
		prices = append(prices, row)
	}
	sort.Slice(c.models, func(i, j int) bool { return c.models[i].Name < c.models[j].Name })
	sort.Slice(prices, func(i, j int) bool { return prices[i]["model_name"].(string) < prices[j]["model_name"].(string) })
	raw, err := json.Marshal(prices)
	c.prices = raw
	return c, err
}
func (c *Catalog) Pricing(version domain.VersionID) ([]byte, error) {
	return json.Marshal(map[string]any{"success": true, "data": c.prices, "group_ratio": map[string]int{"default": 1}, "usable_group": map[string]string{"default": "默认分组"}, "config_version": version})
}
func openAI(m Model) map[string]any {
	return map[string]any{"id": m.Name, "object": "model", "created": 0, "owned_by": "PrismGate", "supported_endpoint_types": endpoints(m.Protocols)}
}
func messages(m Model) map[string]any {
	return map[string]any{"id": m.Name, "type": "model", "display_name": m.Name, "created_at": "1970-01-01T00:00:00Z"}
}
func gemini(m Model) map[string]any {
	return map[string]any{"name": "models/" + m.Name, "baseModelId": m.Name, "displayName": m.Name, "supportedGenerationMethods": []string{"generateContent", "streamGenerateContent"}}
}
func (c *Catalog) Single(name string, p domain.Protocol) ([]byte, bool) {
	for _, m := range c.models {
		if m.Name == name && (p == domain.Chat || has(m.Protocols, p)) {
			if p == domain.Messages {
				b, _ := json.Marshal(messages(m))
				return b, true
			}
			b, _ := json.Marshal(openAI(m))
			return b, true
		}
	}
	return nil, false
}

// Cursor binds pagination to its immutable version and native list format.
func cursor(version domain.VersionID, p domain.Protocol, index int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d/%s/%d", version, p, index)))
}
func (c *Catalog) List(version domain.VersionID, p domain.Protocol, token string, limit int, before string) ([]byte, error) {
	if limit < 1 || limit > 1000 {
		return nil, errors.New("invalid limit")
	}
	models := []Model{}
	for _, m := range c.models {
		if p == domain.Chat || has(m.Protocols, p) {
			models = append(models, m)
		}
	}
	start := 0
	if token != "" && !(p == domain.Messages && token == "after" && before != "") {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			return nil, errors.New("invalid cursor")
		}
		parts := strings.Split(string(raw), "/")
		if len(parts) != 3 || parts[0] != strconv.FormatInt(int64(version), 10) || parts[1] != string(p) {
			return nil, errors.New("cursor version or protocol mismatch")
		}
		start, err = strconv.Atoi(parts[2])
		if err != nil || start < 0 || start > len(models) {
			return nil, errors.New("invalid cursor")
		}
	}
	isBefore := p == domain.Messages && before != "" && token != "after"
	// Messages uses native after_id/before_id as public model identifiers.
	if p == domain.Messages && before != "" {
		idx := -1
		for i, m := range models {
			if m.Name == before {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, errors.New("unknown model cursor")
		}
		if token == "after" {
			start = idx + 1
			token = ""
		} else {
			end := idx
			if end > limit {
				start = end - limit
			}
			models = models[:end]
		}
	}
	end := start + limit
	if end > len(models) {
		end = len(models)
	}
	data := []map[string]any{}
	for _, m := range models[start:end] {
		switch p {
		case domain.Messages:
			data = append(data, messages(m))
		case domain.Gemini:
			data = append(data, gemini(m))
		default:
			data = append(data, openAI(m))
		}
	}
	more := end < len(models)
	if isBefore {
		more = start > 0
	}
	switch p {
	case domain.Messages:
		var first, last any
		if len(data) > 0 {
			first = models[start].Name
			last = models[end-1].Name
		}
		return json.Marshal(map[string]any{"data": data, "has_more": more, "first_id": first, "last_id": last, "config_version": version})
	case domain.Gemini:
		result := map[string]any{"models": data, "config_version": version}
		if more {
			result["nextPageToken"] = cursor(version, p, end)
		}
		return json.Marshal(result)
	default:
		// OpenAI's default 2000 model cap is handled by Complete, pagination is optional.
		result := map[string]any{"object": "list", "data": data, "config_version": version}
		if more {
			result["next_cursor"] = cursor(version, p, end)
		}
		return json.Marshal(result)
	}
}
func (c *Catalog) Complete(version domain.VersionID) ([]byte, error) {
	data := []map[string]any{}
	for _, m := range c.models {
		data = append(data, openAI(m))
	}
	return json.Marshal(map[string]any{"object": "list", "data": data, "config_version": version})
}
