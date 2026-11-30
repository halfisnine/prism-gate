package domain

// Pure preview input; no channel identity, Key credential or state revision.
type QuotaDefaultsRequest struct {
	Adapter Adapter `json:"adapter"`
}
type QuotaPreviewRequest struct {
	Adapter    Adapter     `json:"adapter"`
	Status     int         `json:"status"`
	Body       string      `json:"body"`
	Incomplete bool        `json:"incomplete"`
	Rules      []QuotaRule `json:"rules"`
}
type QuotaPreviewResult struct {
	Matched     bool              `json:"matched"`
	RuleID      string            `json:"rule_id"`
	RuleName    string            `json:"rule_name"`
	Reason      string            `json:"reason"`
	Evidence    map[string]string `json:"evidence"`
	Explanation string            `json:"explanation"`
}

func ValidAdapter(a Adapter) bool { return a == NewAPI || a == Sub2API || a == Compatible }
