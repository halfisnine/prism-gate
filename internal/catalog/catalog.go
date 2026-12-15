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
		// The user's Silvermoon site uses CNY display with a site rate of 1.
		// Export exact absolute prices; never encode them as legacy ratios.
		row := map[string]any{"model_name": m.PublicName, "owner_by": "PrismGate", "enable_groups": []string{"default"}, "supported_endpoint_types": endpoints(m.Protocols), "billing_mode": "tiered_expr"}
		if p.BillingType == domain.RequestBilling {
			row["quota_type"] = 1
			row["billing_expr"] = `tier("request", fixed(` + p.PerRequest.String() + `))`
		} else {
			row["quota_type"] = 0
			if p.Tiered != nil {
				row["billing_expr"] = tieredExpression(*p.Tiered)
			} else {
				row["billing_expr"] = tokenExpression("base", p.Amounts())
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

var optionalTokenVariables = []string{"cr", "cc", "cc1h", "cc12h", "ai", "ao"}

func tokenCoefficients(q domain.QuoteAmounts) map[string]string {
	q = q.DurationAmounts()
	values := map[string]string{"p": q.Input.String(), "c": q.Output.String()}
	for i, amount := range []*domain.Money{q.CacheRead, q.CacheWrite, q.CacheWrite1h, q.CacheWrite12h, q.AudioInput, q.AudioOutput} {
		if amount != nil {
			values[optionalTokenVariables[i]] = amount.String()
		}
	}
	return values
}
func renderTokenExpression(name string, values map[string]string) string {
	expr := `tier("` + name + `", p * ` + values["p"] + ` + c * ` + values["c"]
	for _, variable := range optionalTokenVariables {
		if amount, ok := values[variable]; ok {
			expr += " + " + variable + " * " + amount
		}
	}
	return expr + ")"
}
func tokenExpression(name string, q domain.QuoteAmounts) string {
	return renderTokenExpression(name, tokenCoefficients(q))
}

// Silvermoon discovers variables across the entire expression before selecting
// a tier. Supply its standard fallback for an absent item in a duration quote
// when another tier declares that variable; otherwise the missing tier would
// silently charge zero. Legacy schedules retain their historical expression.
func tierTokenExpression(name string, q domain.QuoteAmounts, used map[string]bool) string {
	values := tokenCoefficients(q)
	for _, variable := range optionalTokenVariables {
		if _, ok := values[variable]; ok || !used[variable] {
			continue
		}
		amount := q.Input
		factor := big.NewRat(1, 1)
		switch variable {
		case "ao":
			amount = q.Output
		case "cc1h", "cc12h":
			if q.DurationAmounts().CacheWrite != nil {
				amount = q.CacheWrite
			}
			if variable == "cc1h" {
				factor = big.NewRat(8, 5)
			} else {
				factor = big.NewRat(2, 1)
			}
		}
		value := new(big.Rat).Mul(domain.MoneyRat(*amount), factor)
		// A 9-place amount times 1.6 has at most 10 decimal places. Render it
		// exactly rather than rounding an implicit fallback into a different quote.
		values[variable] = strings.TrimRight(strings.TrimRight(value.FloatString(10), "0"), ".")
	}
	return renderTokenExpression(name, values)
}

func tieredExpression(q domain.TieredQuote) string {
	variable := "len"
	if q.Basis == "input_tokens" {
		variable = "p"
	}
	used := map[string]bool{}
	duration := false
	for _, tier := range q.Tiers {
		duration = duration || tier.CacheWriteMode == "duration" || tier.CacheWrite1h != nil || tier.CacheWrite12h != nil
		for key := range tokenCoefficients(tier.QuoteAmounts) {
			used[key] = true
		}
	}
	expr := ""
	for i, tier := range q.Tiers {
		if tier.UpTo != nil {
			expr += variable + " <= " + strconv.FormatInt(*tier.UpTo, 10) + " ? "
		}
		if duration {
			expr += tierTokenExpression("tier_"+strconv.Itoa(i+1), tier.QuoteAmounts, used)
		} else {
			expr += tokenExpression("tier_"+strconv.Itoa(i+1), tier.QuoteAmounts)
		}
		if tier.UpTo != nil {
			expr += " : "
		}
	}
	return expr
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
