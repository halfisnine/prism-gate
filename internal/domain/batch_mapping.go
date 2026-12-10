package domain

import "strings"

const MaxMappingBatch = 200

type MappingRow struct {
	DownstreamName string       `json:"downstream_name"`
	PublicName     *string      `json:"public_name,omitempty"`
	Action         string       `json:"action"`
	Protocols      []Protocol   `json:"protocols"`
	AddReference   bool         `json:"add_reference"`
	Price          *FormalQuote `json:"price,omitempty"`
}
type MappingBatchRequest struct {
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
	DraftRevision DraftRevision      `json:"draft_revision"`
	Items         []MappingBatchItem `json:"items"`
	CanApply      bool               `json:"can_apply"`
	Snapshots     map[string]string  `json:"snapshots"`
	PreviewToken  string             `json:"preview_token"`
}

func ReplaceModelText(name, find, replacement string) (string, int, error) {
	if find == "" || len(find) > 256 || len(replacement) > 256 {
		return "", 0, Invalid("find_text", "required_or_too_long")
	}
	return strings.ReplaceAll(name, find, replacement), strings.Count(name, find), nil
}

type FormalBatchRow struct {
	Selected *bool        `json:"selected,omitempty"`
	ModelID  string       `json:"model_id"`
	Price    *FormalQuote `json:"price,omitempty"`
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
