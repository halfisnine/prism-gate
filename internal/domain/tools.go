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
	Candidate       *ChannelWrite `json:"candidate,omitempty"`
	Prompt          string        `json:"prompt,omitempty"`
	MaxOutputTokens int           `json:"max_output_tokens,omitempty"`
	DraftRevision   DraftRevision `json:"draft_revision"`
	Protocol        Protocol      `json:"protocol"`
	Model           string        `json:"model"`
}
type ModelProbeConfig struct {
	ConfigSource   string         `json:"config_source"`
	DraftRevision  *DraftRevision `json:"draft_revision,omitempty"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	ModelID        string         `json:"model_id"`
	PublicName     string         `json:"public_name"`
	Protocols      []Protocol     `json:"protocols"`
	Version        VersionID      `json:"config_version,omitempty"`
}
type ModelProbeRequest struct {
	Candidate             *ModelWrite   `json:"candidate,omitempty"`
	ConfigSource          string        `json:"config_source,omitempty"`
	ExpectedDraftRevision DraftRevision `json:"expected_draft_revision,omitempty"`
	Protocol              Protocol      `json:"protocol"`
	ExpectedActiveVersion VersionID     `json:"expected_active_version,omitempty"`
	Prompt                string        `json:"prompt"`
	MaxOutputTokens       int           `json:"max_output_tokens"`
}
type ProbeResult struct {
	TestConfigSource string         `json:"test_config_source,omitempty"`
	TestBaseVersion  *VersionID     `json:"test_base_version,omitempty"`
	RequestID        string         `json:"request_id"`
	Source           string         `json:"source"`
	ResponseBody     string         `json:"response_body"`
	Text             string         `json:"text"`
	Warning          string         `json:"warning"`
	ResponseValid    bool           `json:"response_valid"`
	Usage            LogUsage       `json:"usage"`
	ChannelID        string         `json:"channel_id"`
	TargetName       string         `json:"target_name"`
	KeyID            string         `json:"key_id"`
	Version          *VersionID     `json:"config_version"`
	DraftRevision    *DraftRevision `json:"draft_revision"`
	Attempts         int            `json:"attempts"`
	Success          bool           `json:"success"`
	Status           int            `json:"status"`
	DurationMS       int64          `json:"duration_ms"`
	Category         string         `json:"category"`
	ErrorBody        string         `json:"error_body"`
	Truncated        bool           `json:"truncated"`
}
