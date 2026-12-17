package domain

import "strings"

const MaxMappingBatch = 200

// Batch identities remain channel/name pairs until resolved inside the transaction.
type BatchReferenceTarget struct {
	Adjustment     *QuoteAdjustment `json:"adjustment,omitempty"`
	Multiplier     *Money           `json:"multiplier,omitempty"`
	AssociationID  string           `json:"association_id,omitempty"`
	TargetID       string           `json:"target_id,omitempty"`
	Candidate      bool             `json:"candidate"`
	ChannelID      string           `json:"channel_id"`
	DownstreamName string           `json:"downstream_name"`
	Enabled        bool             `json:"enabled"`
	Weight         Money            `json:"weight"`
}
type BatchQuoteBasis struct {
	Adjustment        *QuoteAdjustment       `json:"adjustment,omitempty"`
	ModelID           string                 `json:"model_id,omitempty"`
	CandidateRevision DraftRevision          `json:"candidate_revision,omitempty"`
	BillingType       BillingType            `json:"billing_type"`
	Multiplier        Money                  `json:"multiplier"`
	Targets           []BatchReferenceTarget `json:"targets"`
	Snapshots         map[string]string      `json:"snapshots"`
}
type MappingGroup struct {
	Adjustment       *QuoteAdjustment      `json:"adjustment,omitempty"`
	ReferenceTargets []ReferenceTargetEdit `json:"reference_targets,omitempty"`
	PublicName       string                `json:"public_name"`
	BillingType      *BillingType          `json:"billing_type,omitempty"`
	Multiplier       *Money                `json:"multiplier,omitempty"`
	Price            *FormalQuote          `json:"price,omitempty"`
	QuoteBasis       *BatchQuoteBasis      `json:"quote_basis,omitempty"`
}

// ReferenceTargetEdit identifies a target within this revision's full model.
// It only changes price participation, never mapping or routing identity.
type ReferenceTargetEdit struct {
	Adjustment     *QuoteAdjustment `json:"adjustment,omitempty"`
	Multiplier     *Money           `json:"multiplier,omitempty"`
	ChannelID      string           `json:"channel_id"`
	DownstreamName string           `json:"downstream_name"`
	Enabled        bool             `json:"enabled"`
	Weight         Money            `json:"weight"`
}
type MappingGroupResult struct {
	Warning     string           `json:"warning,omitempty"`
	PublicName  string           `json:"public_name"`
	ModelID     string           `json:"model_id,omitempty"`
	TargetCount int              `json:"target_count"`
	BillingType BillingType      `json:"billing_type"`
	Multiplier  Money            `json:"multiplier"`
	Items       []ReferenceItem  `json:"items"`
	Reference   *FormalQuote     `json:"reference,omitempty"`
	Suggested   *FormalQuote     `json:"suggested,omitempty"`
	Basis       *BatchQuoteBasis `json:"basis,omitempty"`
	Status      string           `json:"status"`
	Error       string           `json:"error,omitempty"`
}
type MappingRow struct {
	ReferenceEnabled *bool        `json:"reference_enabled,omitempty"`
	ReferenceWeight  *Money       `json:"reference_weight,omitempty"`
	DownstreamName   string       `json:"downstream_name"`
	PublicName       *string      `json:"public_name,omitempty"`
	Action           string       `json:"action"`
	Protocols        []Protocol   `json:"protocols"`
	AddReference     bool         `json:"add_reference"`
	Price            *FormalQuote `json:"price,omitempty"`
}
type MappingBatchRequest struct {
	Adjustment    *QuoteAdjustment  `json:"adjustment,omitempty"`
	Groups        []MappingGroup    `json:"groups,omitempty"`
	DraftRevision DraftRevision     `json:"draft_revision"`
	ChannelID     string            `json:"channel_id"`
	FindText      string            `json:"find_text"`
	ReplaceText   string            `json:"replace_text"`
	BillingType   BillingType       `json:"billing_type"`
	Multiplier    Money             `json:"multiplier"`
	Rows          []MappingRow      `json:"rows"`
	Snapshots     map[string]string `json:"snapshots,omitempty"`
	PreviewToken  string            `json:"preview_token,omitempty"`
}
type MappingBatchItem struct {
	DownstreamName  string       `json:"downstream_name"`
	PublicName      string       `json:"public_name"`
	ModelID         string       `json:"model_id,omitempty"`
	Action          string       `json:"action"`
	Replacements    int          `json:"replacements"`
	Existing        bool         `json:"existing"`
	CurrentPrice    *Price       `json:"current_price,omitempty"`
	Reference       *FormalQuote `json:"reference,omitempty"`
	Suggested       *FormalQuote `json:"suggested,omitempty"`
	ReferenceStatus string       `json:"reference_status"`
	Error           string       `json:"error,omitempty"`
}
type MappingBatchResult struct {
	Groups        []MappingGroupResult `json:"groups"`
	DraftRevision DraftRevision        `json:"draft_revision"`
	Items         []MappingBatchItem   `json:"items"`
	CanApply      bool                 `json:"can_apply"`
	Snapshots     map[string]string    `json:"snapshots"`
	PreviewToken  string               `json:"preview_token"`
}

func ReplaceModelText(name, find, replacement string) (string, int, error) {
	if len(find) > 256 || len(replacement) > 256 {
		return "", 0, Invalid("find_text", "required_or_too_long")
	}
	if find == "" {
		return name, 0, nil
	}
	return strings.ReplaceAll(name, find, replacement), strings.Count(name, find), nil
}

type FormalBatchRow struct {
	Adjustment       *QuoteAdjustment      `json:"adjustment,omitempty"`
	ReferenceTargets []ReferenceTargetEdit `json:"reference_targets,omitempty"`
	BillingType      *BillingType          `json:"billing_type,omitempty"`
	Multiplier       *Money                `json:"multiplier,omitempty"`
	QuoteBasis       *BatchQuoteBasis      `json:"quote_basis,omitempty"`
	Selected         *bool                 `json:"selected,omitempty"`
	ModelID          string                `json:"model_id"`
	Price            *FormalQuote          `json:"price,omitempty"`
}
type FormalBatchRequest struct {
	DraftRevision DraftRevision     `json:"draft_revision"`
	Rows          []FormalBatchRow  `json:"rows"`
	Snapshots     map[string]string `json:"snapshots,omitempty"`
	PreviewToken  string            `json:"preview_token,omitempty"`
}

func (r MappingBatchRequest) ValidateBatchSize() error {
	if len(r.Rows) == 0 || len(r.Rows) > 10000 {
		return Invalid("rows", "invalid_count")
	}
	active := 0
	for _, row := range r.Rows {
		if row.Action != "skip" {
			active++
		}
	}
	if active > MaxMappingBatch {
		return Invalid("rows", "too_many_selected")
	}
	return nil
}
func (r FormalBatchRequest) ValidateBatchSize() error {
	if len(r.Rows) == 0 || len(r.Rows) > 10000 {
		return Invalid("rows", "invalid_count")
	}
	active := 0
	for _, row := range r.Rows {
		if row.Selected == nil || *row.Selected {
			active++
		}
	}
	if active > MaxMappingBatch {
		return Invalid("rows", "too_many_selected")
	}
	return nil
}
