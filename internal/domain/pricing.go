package domain

import (
	"fmt"
	"math/big"
	"strings"
)

const MaxModels = 2000
const MaxModelRoutes = 128

var TokenPriceFields = []string{"input_usd_per_million", "output_usd_per_million", "cache_read_usd_per_million", "cache_write_usd_per_million", "audio_input_usd_per_million", "audio_output_usd_per_million", "cache_write_1h_usd_per_million", "cache_write_12h_usd_per_million"}

const RequestPriceField = "usd_per_request"

type ModelInput struct {
	allowIncomplete bool
	DisplayName     *string         `json:"display_name,omitempty"`
	RoutingPolicy   *RoutingPolicy  `json:"routing_policy,omitempty"`
	PublicName      string          `json:"public_name"`
	ChannelBindings []ModelChannel  `json:"channel_bindings,omitempty"`
	ChannelStrategy RoutingStrategy `json:"channel_strategy,omitempty"`
	ChannelID       string          `json:"channel_id"`
	Protocols       []Protocol      `json:"protocols"`
	RoutingStrategy RoutingStrategy `json:"routing_strategy,omitempty"`
	Routes          []TargetRoute   `json:"routes"`
}
type PriceInput struct {
	Tiered         *TieredQuote `json:"tiered,omitempty"`
	Currency       string       `json:"currency,omitempty"`
	BillingType    BillingType  `json:"billing_type"`
	Input          *Money       `json:"input_usd_per_million"`
	Output         *Money       `json:"output_usd_per_million"`
	CacheRead      *Money       `json:"cache_read_usd_per_million"`
	CacheWrite     *Money       `json:"cache_write_usd_per_million"`
	CacheWrite1h   *Money       `json:"cache_write_1h_usd_per_million,omitempty"`
	CacheWrite12h  *Money       `json:"cache_write_12h_usd_per_million,omitempty"`
	CacheWriteMode string       `json:"cache_write_mode,omitempty"`
	AudioInput     *Money       `json:"audio_input_usd_per_million,omitempty"`
	AudioOutput    *Money       `json:"audio_output_usd_per_million,omitempty"`
	PerRequest     *Money       `json:"usd_per_request"`
	FreeConfirmed  bool         `json:"free_confirmed"`
}
type ModelWrite struct {
	MappingOnly   bool          `json:"mapping_only,omitempty"`
	DraftRevision DraftRevision `json:"draft_revision"`
	ModelInput
	// Channel attachment creates a model or appends to an exact public-name match.
	AppendOnly bool `json:"append_only,omitempty"`
	// Omitted preserves an existing price; false explicitly removes it.
	PricingEnabled *bool       `json:"pricing_enabled,omitempty"`
	Price          *PriceInput `json:"price,omitempty"`
}
type PricePatch struct {
	CacheWriteMode string            `json:"cache_write_mode,omitempty"`
	ModelID        string            `json:"model_id"`
	BillingType    *BillingType      `json:"billing_type,omitempty"`
	Values         map[string]*Money `json:"values"`
	FreeConfirmed  *bool             `json:"free_confirmed,omitempty"`
}
type PricesWrite struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Items         []PricePatch  `json:"items"`
}
type BatchPriceRequest struct {
	CacheWriteMode string        `json:"cache_write_mode,omitempty"`
	DraftRevision  DraftRevision `json:"draft_revision"`
	ModelIDs       []string      `json:"model_ids"`
	Fields         []string      `json:"fields"`
	Operation      string        `json:"operation"`
	Value          *Money        `json:"value"`
	ConfirmFree    bool          `json:"confirm_free"`
}
type PriceFieldChange struct {
	Field      string `json:"field"`
	Before     *Money `json:"before"`
	After      *Money `json:"after"`
	Difference string `json:"difference"`
	Skipped    string `json:"skipped,omitempty"`
}
type BatchPriceItem struct {
	FreeBefore bool               `json:"free_confirmed_before"`
	FreeAfter  bool               `json:"free_confirmed_after"`
	ModelID    string             `json:"model_id"`
	PublicName string             `json:"public_name"`
	Changes    []PriceFieldChange `json:"changes"`
	Skipped    string             `json:"skipped,omitempty"`
}
type BatchPriceResult struct {
	DraftRevision DraftRevision    `json:"draft_revision"`
	Items         []BatchPriceItem `json:"items"`
	ChangedModels int              `json:"changed_models"`
	ChangedFields int              `json:"changed_fields"`
	NoChanges     bool             `json:"no_changes"`
}
type ModelRow struct {
	Model
	PricingEnabled bool         `json:"pricing_enabled"`
	Price          Price        `json:"price"`
	Published      bool         `json:"published"`
	PublishErrors  []FieldError `json:"publish_errors"`
}
type ModelPage struct {
	Items         []ModelRow    `json:"items"`
	DraftRevision DraftRevision `json:"draft_revision"`
	ActiveVersion VersionID     `json:"active_version"`
	Total         int           `json:"total"`
	NextCursor    *string       `json:"next_cursor"`
}

func PriceFromInput(id string, p PriceInput) Price {
	return Price{Tiered: p.Tiered, Currency: p.Currency, ModelID: id, BillingType: p.BillingType, Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite: p.CacheWrite, CacheWrite1h: p.CacheWrite1h, CacheWrite12h: p.CacheWrite12h, CacheWriteMode: p.CacheWriteMode, AudioInput: p.AudioInput, AudioOutput: p.AudioOutput, PerRequest: p.PerRequest, FreeConfirmed: p.FreeConfirmed}
}
func (p *Price) Field(name string) **Money {
	switch name {
	case TokenPriceFields[0]:
		return &p.Input
	case TokenPriceFields[1]:
		return &p.Output
	case TokenPriceFields[2]:
		return &p.CacheRead
	case TokenPriceFields[3]:
		return &p.CacheWrite
	case TokenPriceFields[4]:
		return &p.AudioInput
	case TokenPriceFields[5]:
		return &p.AudioOutput
	case TokenPriceFields[6]:
		return &p.CacheWrite1h
	case TokenPriceFields[7]:
		return &p.CacheWrite12h
	case RequestPriceField:
		return &p.PerRequest
	}
	return nil
}
func (p Price) ApplicableFields() []string {
	if p.BillingType == RequestBilling {
		return []string{RequestPriceField}
	}
	// A nil cache price disables that optional quote; input and output remain required.
	fields := []string{TokenPriceFields[0], TokenPriceFields[1]}
	if p.CacheRead != nil {
		fields = append(fields, TokenPriceFields[2])
	}
	if p.CacheWrite != nil {
		fields = append(fields, TokenPriceFields[3])
	}
	if p.AudioInput != nil {
		fields = append(fields, TokenPriceFields[4])
	}
	if p.AudioOutput != nil {
		fields = append(fields, TokenPriceFields[5])
	}
	if p.CacheWrite1h != nil {
		fields = append(fields, TokenPriceFields[6])
	}
	if p.CacheWrite12h != nil {
		fields = append(fields, TokenPriceFields[7])
	}
	return fields
}
func (p Price) ValidateDraft() error {
	if p.CacheWriteMode != "" && p.CacheWriteMode != "duration" {
		return Invalid("cache_write_mode", "invalid")
	}
	if p.Currency != "" && p.Currency != "USD" && p.Currency != "CNY" {
		return Invalid("currency", "invalid")
	}
	if p.BillingType != TokenBilling && p.BillingType != RequestBilling {
		return Invalid("billing_type", "invalid")
	}
	if p.Tiered != nil {
		if p.BillingType != TokenBilling || !p.Amounts().Empty() {
			return Invalid("tiered", "mixed_fixed_or_request_price")
		}
		return p.Tiered.Validate(false)
	}
	for _, v := range []*Money{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.CacheWrite1h, p.CacheWrite12h, p.AudioInput, p.AudioOutput, p.PerRequest} {
		if v != nil && *v < 0 {
			return Invalid("price", "negative")
		}
	}
	return nil
}
func (p Price) ValidatePublish() error {
	if err := p.ValidateDraft(); err != nil {
		return err
	}
	if p.Tiered != nil {
		return p.Tiered.Validate(true)
	}
	allZero := true
	for _, f := range p.ApplicableFields() {
		v := *p.Field(f)
		if v == nil {
			return Invalid(f, "missing_price")
		}
		if *v != 0 {
			allZero = false
		}
	}
	if allZero && !p.FreeConfirmed {
		return Invalid("free_confirmed", "confirmation_required")
	}
	return nil
}

// PriceRatio returns an exact rational; the protocol exporter decides its JSON representation.
func PriceRatio(numerator, denominator Money) (*big.Rat, error) {
	if numerator < 0 || denominator <= 0 {
		return nil, ErrMoney
	}
	return new(big.Rat).SetFrac(big.NewInt(int64(numerator)), big.NewInt(int64(denominator))), nil
}
func AdjustPrice(old Money, operation string, value Money) (Money, error) {
	if old < 0 || value < 0 {
		return 0, ErrMoney
	}
	switch operation {
	case "set":
		return value, nil
	case "add":
		return old.Add(value)
	case "multiply":
		return old.Multiply(value)
	case "up", "down":
		base := big.NewInt(100 * MoneyScale)
		factor := new(big.Int).Set(base)
		if operation == "up" {
			factor.Add(factor, big.NewInt(int64(value)))
		} else {
			factor.Sub(factor, big.NewInt(int64(value)))
			if factor.Sign() < 0 {
				return 0, ErrMoney
			}
		}
		product := new(big.Int).Mul(big.NewInt(int64(old)), factor)
		q, r := new(big.Int), new(big.Int)
		q.QuoRem(product, base, r)
		if new(big.Int).Lsh(r, 1).Cmp(base) >= 0 {
			q.Add(q, big.NewInt(1))
		}
		if !q.IsInt64() {
			return 0, ErrMoney
		}
		return Money(q.Int64()), nil
	}
	return 0, Invalid("operation", "invalid")
}
func MoneyDifference(before, after *Money) string {
	if before == nil || after == nil {
		return "未配置"
	}
	d := int64(*after) - int64(*before)
	if d < 0 {
		return "-" + Money(-d).String()
	}
	if d > 0 {
		return "+" + Money(d).String()
	}
	return "0"
}
func (m ModelInput) validatePublicMetadata() error {
	if m.DisplayName != nil && *m.DisplayName != "" && (!ValidName(*m.DisplayName, 80) || strings.TrimSpace(*m.DisplayName) != *m.DisplayName) {
		return Invalid("display_name", "invalid")
	}
	if !ValidName(m.PublicName, 256) || strings.TrimSpace(m.PublicName) != m.PublicName {
		return Invalid("public_name", "invalid")
	}
	if len(m.Protocols) == 0 || len(m.Protocols) > 4 {
		return Invalid("protocols", "invalid")
	}
	seen := map[Protocol]bool{}
	for _, protocol := range m.Protocols {
		if seen[protocol] {
			return Invalid("protocols", "channel_mismatch")
		}
		switch protocol {
		case Chat, Responses, Messages, Gemini:
		default:
			return Invalid("protocols", "channel_mismatch")
		}
		seen[protocol] = true
	}
	return nil
}
func (m ModelInput) Validate(channel Channel) error {
	if err := m.validatePublicMetadata(); err != nil {
		return err
	}
	if m.RoutingStrategy != RoundRobin && m.RoutingStrategy != Weighted && m.RoutingStrategy != Priority {
		return Invalid("routing_strategy", "invalid")
	}
	if len(m.Protocols) == 0 || len(m.Protocols) > 4 {
		return Invalid("protocols", "invalid")
	}
	seen := map[Protocol]bool{}
	for _, p := range m.Protocols {
		allowed := false
		for _, v := range channel.Protocols {
			if p == v {
				allowed = true
			}
		}
		if !allowed || seen[p] {
			return Invalid("protocols", "channel_mismatch")
		}
		seen[p] = true
	}
	if len(m.Routes) < 1 || len(m.Routes) > MaxModelRoutes {
		return Invalid("routes", "invalid_count")
	}
	names, ids := map[string]bool{}, map[string]bool{}
	enabled := false
	for i, r := range m.Routes {
		field := fmt.Sprintf("routes.%d", i)
		if !ValidName(r.DownstreamName, 256) || strings.TrimSpace(r.DownstreamName) != r.DownstreamName || names[r.DownstreamName] {
			return Invalid(field, "duplicate_or_invalid_target")
		}
		names[r.DownstreamName] = true
		if r.ID != "" {
			if !ValidID(r.ID) || ids[r.ID] {
				return Invalid(field, "duplicate_or_invalid_id")
			}
			ids[r.ID] = true
		}
		if r.Weight < 1 || r.Weight > 1000000 {
			return Invalid(field, "invalid_weight")
		}
		enabled = enabled || r.Enabled
	}
	if !enabled {
		return Invalid("routes", "no_enabled_target")
	}
	return nil
}
