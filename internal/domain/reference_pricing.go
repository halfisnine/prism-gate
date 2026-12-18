package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const BrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0"

type CacheWriteOption struct {
	Kind      string `json:"kind"`
	PagePrice Money  `json:"page_price"`
	Price     Money  `json:"price"`
}

type PricingSource struct {
	// Empty preserves historical NewAPI source fingerprints.
	Format            string            `json:"format,omitempty"`
	CacheWriteChoices map[string]string `json:"cache_write_choices,omitempty"`
	Mode              string            `json:"mode"`
	URL               string            `json:"url"`
	Group             string            `json:"group"`
	UnitsPerCNY       Money             `json:"units_per_cny"`
	DisplayMultiplier Money             `json:"display_multiplier"`
	SecretRef         string            `json:"secret_ref,omitempty"`
	HeaderNames       []string          `json:"header_names,omitempty"`
}
type PricingHeadersView struct {
	Headers map[string]string `json:"headers"`
}
type PricingSourceWrite struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Source        PricingSource `json:"source"`
	// Updates are patches: omitted/empty object preserves existing values; null deletes a header.
	Headers      map[string]*string `json:"headers,omitempty"`
	ClearHeaders bool               `json:"clear_headers,omitempty"`
}
type QuoteAmounts struct {
	Input          *Money `json:"input"`
	Output         *Money `json:"output"`
	CacheRead      *Money `json:"cache_read"`
	CacheWrite     *Money `json:"cache_write"`
	CacheWrite1h   *Money `json:"cache_write_1h,omitempty"`
	CacheWrite12h  *Money `json:"cache_write_12h,omitempty"`
	CacheWriteMode string `json:"cache_write_mode,omitempty"`
	AudioInput     *Money `json:"audio_input,omitempty"`
	AudioOutput    *Money `json:"audio_output,omitempty"`
	PerRequest     *Money `json:"per_request"`
}
type FormalQuote struct {
	Tiered      *TieredQuote `json:"tiered,omitempty"`
	BillingType BillingType  `json:"billing_type"`
	QuoteAmounts
	FreeConfirmed bool `json:"free_confirmed"`
}

func (q FormalQuote) Price(id string) Price {
	return Price{Tiered: q.Tiered, Currency: "CNY", ModelID: id, BillingType: q.BillingType, Input: q.Input, Output: q.Output, CacheRead: q.CacheRead, CacheWrite: q.CacheWrite, CacheWrite1h: q.CacheWrite1h, CacheWrite12h: q.CacheWrite12h, CacheWriteMode: q.CacheWriteMode, AudioInput: q.AudioInput, AudioOutput: q.AudioOutput, PerRequest: q.PerRequest, FreeConfirmed: q.FreeConfirmed}
}
func (p Price) Amounts() QuoteAmounts {
	return QuoteAmounts{Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite: p.CacheWrite, CacheWrite1h: p.CacheWrite1h, CacheWrite12h: p.CacheWrite12h, CacheWriteMode: p.CacheWriteMode, AudioInput: p.AudioInput, AudioOutput: p.AudioOutput, PerRequest: p.PerRequest}
}

type PricingExport struct {
	Mode       string `json:"mode"`
	CNYPerUnit Money  `json:"cny_per_unit"`
}
type PricingExportWrite struct {
	DraftRevision DraftRevision  `json:"draft_revision"`
	Export        *PricingExport `json:"export"`
}

func (e *PricingExport) Validate() error {
	if e == nil {
		return nil
	}
	if e.CNYPerUnit <= 0 || (e.Mode != "legacy_usd" && e.Mode != "cny") || (e.Mode == "cny" && e.CNYPerUnit != Money(MoneyScale)) {
		return Invalid("pricing_export", "invalid_mode_or_unit")
	}
	return nil
}

// Historical export settings remain decodable but do not affect direct pricing.
func (c BusinessConfig) ValidatePricingExport() error {
	return c.Settings.PricingExport.Validate()
}

type SourcePrice struct {
	Tiered                   *TieredQuote            `json:"tiered,omitempty"`
	PageTiered               *TieredQuote            `json:"page_tiered,omitempty"`
	CacheWriteTierOptions    []TierCacheWriteOptions `json:"cache_write_tier_options,omitempty"`
	CacheWriteOptions        []CacheWriteOption      `json:"cache_write_options,omitempty"`
	SelectedCacheWrite       string                  `json:"selected_cache_write,omitempty"`
	CacheWriteChoiceRequired bool                    `json:"cache_write_choice_required,omitempty"`
	BillingKind              string                  `json:"billing_kind,omitempty"`
	ModelName                string                  `json:"model_name"`
	BillingType              BillingType             `json:"billing_type,omitempty"`
	QuoteAmounts
	PagePrice *QuoteAmounts `json:"page_price,omitempty"`
	Groups    []string      `json:"groups"`
	Protocols []Protocol    `json:"protocols"`
	Error     string        `json:"error,omitempty"`
}

type TierCacheWriteOptions struct {
	UpTo    *int64             `json:"up_to"`
	Options []CacheWriteOption `json:"options"`
}

func (p *SourcePrice) UnmarshalJSON(raw []byte) error {
	// Earlier snapshots serialized an empty billing_type on unsupported rows.
	// Keep those rows readable without weakening formal quote enum validation.
	type plain SourcePrice
	var value struct {
		*plain
		Billing json.RawMessage `json:"billing_type"`
	}
	*p = SourcePrice{}
	value.plain = (*plain)(p)
	if e := json.Unmarshal(raw, &value); e != nil {
		return e
	}
	if len(value.Billing) == 0 {
		return nil
	}
	var kind string
	if e := json.Unmarshal(value.Billing, &kind); e != nil {
		return e
	}
	if kind == "" && p.Error != "" {
		return nil
	}
	return json.Unmarshal(value.Billing, &p.BillingType)
}

type PricingResult struct {
	GroupNames        map[string]string `json:"group_names,omitempty"`
	Items             []SourcePrice     `json:"items"`
	Groups            map[string]Money  `json:"groups"`
	FetchedAt         string            `json:"fetched_at"`
	Token             string            `json:"token"`
	SourceFingerprint string            `json:"source_fingerprint"`
}
type PricingFetchRequest struct {
	DraftRevision DraftRevision       `json:"draft_revision"`
	Candidate     *PricingSourceWrite `json:"candidate,omitempty"`
	Content       string              `json:"content,omitempty"`
}
type ReferenceTarget struct {
	Adjustment *QuoteAdjustment `json:"adjustment,omitempty"`
	// Missing multiplier inherits the legacy model multiplier, never multiplies it again.
	Multiplier    *Money `json:"multiplier,omitempty"`
	AssociationID string `json:"association_id"`
	TargetID      string `json:"target_id"`
	Enabled       bool   `json:"enabled"`
	Weight        Money  `json:"weight"`
}
type ReferencePricing struct {
	Adjustment  *QuoteAdjustment  `json:"adjustment,omitempty"`
	BillingType BillingType       `json:"billing_type"`
	Multiplier  Money             `json:"multiplier"`
	Targets     []ReferenceTarget `json:"targets"`
}
type ReferenceWrite struct {
	QuoteMapping    string            `json:"quote_mapping,omitempty"`
	ReviewSnapshots map[string]string `json:"review_snapshots,omitempty"`
	PricingEnabled  *bool             `json:"pricing_enabled,omitempty"`
	ReviewedMapping string            `json:"reviewed_mapping,omitempty"`
	ReviewMode      string            `json:"review_mode,omitempty"`
	QuoteReference  *ReferencePricing `json:"quote_reference,omitempty"`
	DraftRevision   DraftRevision     `json:"draft_revision"`
	Reference       ReferencePricing  `json:"reference"`
	Price           *FormalQuote      `json:"price,omitempty"`
	Snapshots       map[string]string `json:"snapshots,omitempty"`
	Refresh         bool              `json:"refresh,omitempty"`
}
type ReferenceResult struct {
	MappingFingerprint string            `json:"mapping_fingerprint,omitempty"`
	Items              []ReferenceItem   `json:"items"`
	Reference          *FormalQuote      `json:"reference,omitempty"`
	Suggested          *FormalQuote      `json:"suggested,omitempty"`
	Snapshots          map[string]string `json:"snapshots"`
	Error              string            `json:"error,omitempty"`
	Warning            string            `json:"warning,omitempty"`
}
type ReferenceItem struct {
	ReferenceTarget
	ChannelID      string       `json:"channel_id"`
	ChannelName    string       `json:"channel_name"`
	DownstreamName string       `json:"downstream_name"`
	Price          *SourcePrice `json:"price,omitempty"`
	Status         string       `json:"status"`
	FetchedAt      string       `json:"fetched_at,omitempty"`
}

func (s PricingSource) Fingerprint() string {
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (s PricingSource) Validate() error {
	if len(s.CacheWriteChoices) > 10000 {
		return Invalid("pricing_source", "too_many_cache_write_choices")
	}
	for model, kind := range s.CacheWriteChoices {
		if !ValidName(model, 256) || (kind != "standard" && kind != "1h" && kind != "12h") {
			return Invalid("pricing_source", "invalid_cache_write_choice")
		}
	}
	if s.Format != "" && s.Format != "sub2api" {
		return Invalid("pricing_source", "invalid_format")
	}
	if s.Mode != "remote" && s.Mode != "import" {
		return Invalid("pricing_source", "invalid_mode")
	}
	if s.Mode == "remote" || s.URL != "" {
		u, e := url.Parse(s.URL)
		if e != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(s.URL) > 2048 || strings.ContainsAny(s.URL, "\r\n\t ") {
			return Invalid("pricing_source", "invalid_url")
		}
		q, e := url.ParseQuery(u.RawQuery)
		if e != nil {
			return Invalid("pricing_source", "invalid_url")
		}
		for k := range q {
			if credentialQueryName(k) {
				return Invalid("pricing_source", "credential_query")
			}
		}
	}
	if !ValidName(s.Group, 128) || s.UnitsPerCNY <= 0 || s.DisplayMultiplier <= 0 {
		return Invalid("pricing_source", "invalid_conversion_or_group")
	}
	return nil
}
func ValidatePricingHeaders(headers map[string]string) error {
	if len(headers) > 32 {
		return Invalid("pricing_headers", "too_many")
	}
	total := 0
	seen := map[string]bool{}
	for k, v := range headers {
		total += len(k) + len(v)
		key := strings.ToLower(k)
		valid := len(k) > 0
		for _, c := range k {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", c)) {
				valid = false
			}
		}
		if !valid || seen[key] || strings.ContainsAny(v, "\r\n\x00") || key == "host" || key == "connection" || key == "content-length" || key == "transfer-encoding" || strings.HasPrefix(key, "proxy-") || key == "user-agent" && strings.TrimSpace(v) == "" {
			return Invalid("pricing_headers", "invalid_or_duplicate")
		}
		seen[key] = true
	}
	if total > 16384 {
		return Invalid("pricing_headers", "too_large")
	}
	return nil
}
func PatchPricingHeaders(old map[string]string, updates map[string]*string, clear bool) (map[string]string, error) {
	out := map[string]string{}
	if !clear {
		for k, v := range old {
			out[http.CanonicalHeaderKey(k)] = v
		}
	}
	seen := map[string]bool{}
	for k, v := range updates {
		key := http.CanonicalHeaderKey(k)
		if e := ValidatePricingHeaders(map[string]string{k: "placeholder"}); e != nil {
			return nil, e
		}
		if seen[strings.ToLower(key)] {
			return nil, Invalid("pricing_headers", "duplicate")
		}
		seen[strings.ToLower(key)] = true
		if v == nil {
			delete(out, key)
		} else {
			if e := ValidatePricingHeaders(map[string]string{k: *v}); e != nil {
				return nil, e
			}
			out[key] = *v
		}
	}
	return out, ValidatePricingHeaders(out)
}
func (r ReferencePricing) Validate(m Model) error {
	if e := r.Adjustment.Validate(); e != nil {
		return e
	}
	if (r.BillingType != RequestBilling && r.BillingType != TokenBilling) || r.Multiplier < 0 || len(r.Targets) > MaxModelRoutes*MaxChannels {
		return Invalid("reference_pricing", "invalid")
	}
	seen := map[string]bool{}
	for _, t := range r.Targets {
		if e := t.Adjustment.Validate(); e != nil {
			return e
		}
		key := t.AssociationID + "/" + t.TargetID
		if t.Multiplier != nil && *t.Multiplier < 0 {
			return Invalid("reference_pricing", "invalid_multiplier")
		}
		if seen[key] || t.Weight < 0 || t.Weight > Money(1000000*MoneyScale) || int64(t.Weight)%1000 != 0 {
			return Invalid("reference_pricing", "invalid_weight_or_duplicate")
		}
		seen[key] = true
		if _, _, ok := m.ReferenceTarget(t); !ok {
			return Invalid("reference_pricing", "unknown_target")
		}
	}
	return nil
}
func (m Model) ReferenceTarget(t ReferenceTarget) (ModelChannel, TargetRoute, bool) {
	for _, b := range m.Bindings() {
		if b.ID == t.AssociationID {
			for _, v := range b.Routes {
				if v.ID == t.TargetID {
					return b, v, true
				}
			}
		}
	}
	return ModelChannel{}, TargetRoute{}, false
}
func MoneyFromRat(v *big.Rat) (Money, error) {
	if v.Sign() < 0 {
		return 0, ErrMoney
	}
	n := new(big.Int).Mul(v.Num(), big.NewInt(MoneyScale))
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(n, v.Denom(), r)
	if new(big.Int).Lsh(r, 1).Cmp(v.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, ErrMoney
	}
	return Money(q.Int64()), nil
}
func MoneyRat(v Money) *big.Rat {
	return new(big.Rat).SetFrac(big.NewInt(int64(v)), big.NewInt(MoneyScale))
}
func ReferenceAverage(rule ReferencePricing, items []ReferenceItem) (ReferenceResult, error) {
	if rule.BillingType == TokenBilling {
		for _, item := range items {
			if item.Enabled && item.Weight > 0 && item.Status != "different_billing" && item.Price != nil && item.Price.Tiered != nil {
				return referenceTierAverage(rule, items)
			}
		}
	}
	out := ReferenceResult{Items: items, Snapshots: map[string]string{}}
	sums := make([]*big.Rat, 8)
	for i := range sums {
		sums[i] = new(big.Rat)
	}
	scaledSums := make([]*big.Rat, len(sums))
	for i := range scaledSums {
		scaledSums[i] = new(big.Rat)
	}
	weight := new(big.Rat)
	missing := [6]int{}
	present := [6]int{}
	for _, it := range items {
		if !it.Enabled || it.Weight == 0 || it.Status == "different_billing" {
			continue
		}
		if it.Status != "included" || it.Price == nil {
			out.Error = "参与目标缺少可用价格，请补齐或关闭参与。"
			return out, nil
		}
		factor := rule.Multiplier
		if it.Multiplier != nil {
			factor = *it.Multiplier
		}
		if factor < 0 {
			return out, Invalid("reference_pricing", "invalid_multiplier")
		}
		adjustment := it.Adjustment
		if adjustment == nil {
			adjustment = rule.Adjustment
		}
		p := it.Price
		q := p.QuoteAmounts.DurationAmounts()
		values := []*Money{q.Input, q.Output, q.CacheRead, q.CacheWrite, q.AudioInput, q.AudioOutput, q.CacheWrite1h, q.CacheWrite12h}
		if rule.BillingType == RequestBilling {
			values = []*Money{p.PerRequest}
		}
		w := MoneyRat(it.Weight)
		weight.Add(weight, w)
		for i, v := range values {
			if v == nil {
				if i < 2 {
					out.Error = "参与目标缺少必要价格。"
					return out, nil
				}
				missing[i-2]++
				continue
			}
			if i >= 2 {
				present[i-2]++
			}
			term := new(big.Rat).Mul(MoneyRat(*v), w)
			sums[i].Add(sums[i], term)
			field := QuoteAmountFields[i]
			if rule.BillingType == RequestBilling {
				field = "per_request"
			}
			adjusted, e := AdjustQuoteAmount(*v, factor, adjustment, field)
			if e != nil {
				out.Error = "来源价调整无效：请核对加减金额，结果不能为负数或超出范围。"
				return out, nil
			}
			scaledSums[i].Add(scaledSums[i], new(big.Rat).Mul(adjusted, w))
		}
	}
	if weight.Sign() == 0 {
		out.Error = "没有同类且权重大于0的参与目标。"
		return out, nil
	}
	base := FormalQuote{BillingType: rule.BillingType}
	if rule.BillingType == TokenBilling {
		base.CacheWriteMode = "duration"
	}
	suggested := base
	for i := 0; i < len(sums); i++ {
		if rule.BillingType == RequestBilling && i > 0 {
			break
		}
		if rule.BillingType == TokenBilling && i >= 2 && missing[i-2] > 0 {
			if present[i-2] > 0 {
				if i < 4 || i >= 6 {
					out.Warning = "部分参与目标缺少缓存价格，该项参考不完整，请手工确定。"
				} else {
					out.Warning += "部分参与目标缺少音频价格，该项参考不完整，请手工确定。"
				}
			}
			continue
		}
		avg := new(big.Rat).Quo(sums[i], weight)
		v, e := MoneyFromRat(avg)
		if e != nil {
			out.Error = "参考计算金额超出范围，请手动填写正式报价。"
			return out, nil
		}
		scaled := new(big.Rat).Quo(scaledSums[i], weight)
		n, e := MoneyFromRat(scaled)
		if e != nil {
			out.Error = "参考计算金额超出范围，请手动填写正式报价。"
			return out, nil
		}
		if avg.Sign() > 0 && v == 0 || scaled.Sign() > 0 && n == 0 {
			out.Error = "参考金额精度不足，请手动确定正式报价。"
			return out, nil
		}
		bp := []**Money{&base.Input, &base.Output, &base.CacheRead, &base.CacheWrite, &base.AudioInput, &base.AudioOutput, &base.CacheWrite1h, &base.CacheWrite12h}
		sp := []**Money{&suggested.Input, &suggested.Output, &suggested.CacheRead, &suggested.CacheWrite, &suggested.AudioInput, &suggested.AudioOutput, &suggested.CacheWrite1h, &suggested.CacheWrite12h}
		if rule.BillingType == RequestBilling {
			bp = []**Money{&base.PerRequest}
			sp = []**Money{&suggested.PerRequest}
		}
		*bp[i] = &v
		*sp[i] = &n
	}
	out.Reference = &base
	out.Suggested = &suggested
	return out, nil
}
func PruneReferenceTargets(m *Model) {
	if m.ReferencePricing == nil {
		return
	}
	r := *m.ReferencePricing
	r.Targets = []ReferenceTarget{}
	for _, t := range m.ReferencePricing.Targets {
		if _, _, ok := m.ReferenceTarget(t); ok {
			r.Targets = append(r.Targets, t)
		}
	}
	m.ReferencePricing = &r
}

// ReferenceEvidence keeps only the selected rows used for this explicit save, never authentication or the full remote response.
type ReferenceEvidence struct {
	Warning            string            `json:"warning,omitempty"`
	MappingFingerprint string            `json:"mapping_fingerprint,omitempty"`
	Rule               *ReferencePricing `json:"rule,omitempty"`
	Error              string            `json:"error,omitempty"`
	Snapshots          map[string]string `json:"snapshots"`
	SourceFingerprints map[string]string `json:"source_fingerprints"`
	Items              []ReferenceItem   `json:"items"`
	Reference          *FormalQuote      `json:"reference,omitempty"`
	Suggested          *FormalQuote      `json:"suggested,omitempty"`
}

// ReferenceMappingFingerprint excludes routing order, weights, enable flags and
// display aliases: none of these alter the identity used for reference prices.
func (m Model) ReferenceMappingFingerprint() string {
	rows := []string{}
	for _, b := range m.Bindings() {
		for _, t := range b.Routes {
			raw, _ := json.Marshal([]string{b.ID, b.ChannelID, t.ID, t.DownstreamName})
			rows = append(rows, string(raw))
		}
	}
	sort.Strings(rows)
	raw, _ := json.Marshal(rows)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ReconcilePricingReview is called inside every configuration transaction, so
// channel deletion, append and imports obey the same persistent reminder rule.
func ReconcilePricingReview(before, after *BusinessConfig) {
	old := map[string]Model{}
	evidence := map[string]bool{}
	for _, m := range before.Models {
		old[m.ID] = m
	}
	for _, p := range before.Prices {
		evidence[p.ModelID] = p.ReferenceEvidence != nil
	}
	for i := range after.Models {
		m := &after.Models[i]
		m.refreshLegacyAssociationID()
		previous, exists := old[m.ID]
		current := m.ReferenceMappingFingerprint()
		needsReview := exists && (previous.RepricingRequired || (previous.ReferencePricing != nil || evidence[m.ID]) && previous.ReferenceMappingFingerprint() != current)
		if needsReview && m.PricingReviewedMapping != current {
			m.RepricingRequired = true
		}
		m.PricingReviewedMapping = ""
		m.PricingMappingFingerprint = current
	}
}
