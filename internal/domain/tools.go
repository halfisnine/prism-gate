package domain

type DiscoveryRequest struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Protocol      Protocol      `json:"protocol"`
	KeyID         string        `json:"key_id"`
}
type DiscoveredModel struct {
	Name                 string     `json:"name"`
	Protocols            []Protocol `json:"protocols"`
	ReportedCapabilities bool       `json:"reported_capabilities"`
}
type DiscoveryResult struct {
	DraftRevision DraftRevision     `json:"draft_revision"`
	Items         []DiscoveredModel `json:"items"`
	Truncated     bool              `json:"truncated"`
	DurationMS    int64             `json:"duration_ms"`
}
type ProbeRequest struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Protocol      Protocol      `json:"protocol"`
	Model         string        `json:"model"`
}
type ProbeResult struct {
	Success    bool   `json:"success"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Category   string `json:"category"`
	ErrorBody  string `json:"error_body"`
	Truncated  bool   `json:"truncated"`
}
