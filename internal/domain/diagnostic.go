package domain

// Diagnostic contains observed facts, never an inferred reason for a remote caller's cancellation.
type DiagnosticEvent struct {
	Name      string `json:"name"`
	At        string `json:"at"`
	ElapsedUS int64  `json:"elapsed_us"`
	Detail    string `json:"detail,omitempty"`
}
type DiagnosticBody struct {
	Complete        bool   `json:"complete"`
	State           string `json:"state"`
	OriginalBytes   int    `json:"original_bytes"`
	CompressedBytes int    `json:"compressed_bytes"`
	SHA256          string `json:"sha256,omitempty"`
	Encoding        string `json:"encoding,omitempty"`
	Data            []byte `json:"-"`
}
type DiagnosticSample struct {
	At            string `json:"at"`
	OriginalBytes int    `json:"original_bytes"`
	CapturedBytes int    `json:"captured_bytes"`
	Base64        string `json:"base64"`
}
type DiagnosticPreview struct {
	SHA256     string `json:"sha256,omitempty"`
	State      string `json:"state"`
	TotalBytes int64  `json:"total_bytes"`
	HeadBytes  int    `json:"head_bytes"`
	TailBytes  int    `json:"tail_bytes"`
	Data       []byte `json:"-"`
}
type DiagnosticSegment struct {
	Offset int64  `json:"offset"`
	Data   string `json:"base64"`
}
type DiagnosticPreviewResult struct {
	TotalBytes   int64               `json:"total_bytes"`
	OmittedBytes int64               `json:"omitted_bytes"`
	Segments     []DiagnosticSegment `json:"segments"`
}
type Diagnostic struct {
	Method               string `json:"method,omitempty"`
	Path                 string `json:"path,omitempty"`
	UserAgent            string `json:"user_agent,omitempty"`
	HTTPProtocol         string `json:"http_protocol,omitempty"`
	DeclaredRequestBytes int64  `json:"declared_request_bytes"`

	LastReadAt  string             `json:"last_read_at,omitempty"`
	LastWriteAt string             `json:"last_write_at,omitempty"`
	Samples     []DiagnosticSample `json:"samples,omitempty"`

	RequestID            string             `json:"request_id"`
	TraceID              string             `json:"trace_id,omitempty"`
	CallerRequestID      string             `json:"caller_request_id,omitempty"`
	ProviderRequestID    string             `json:"provider_request_id,omitempty"`
	Attempt              int                `json:"attempt"`
	Layer                string             `json:"layer"`
	StartedAt            string             `json:"started_at"`
	EndReason            string             `json:"end_reason"`
	Events               []DiagnosticEvent  `json:"events"`
	DroppedEvents        int                `json:"dropped_events"`
	Parameters           map[string]any     `json:"parameters,omitempty"`
	Timeouts             map[string]int     `json:"timeouts_seconds,omitempty"`
	ReceivedEvents       int64              `json:"received_events"`
	Heartbeats           int64              `json:"heartbeats"`
	EffectiveEvents      int64              `json:"effective_events"`
	ReceivedBytes        int64              `json:"received_bytes"`
	WrittenBytes         int64              `json:"written_bytes"`
	WriteError           string             `json:"write_error,omitempty"`
	ContentInspected     bool               `json:"content_inspected"`
	TerminalSeen         bool               `json:"terminal_seen"`
	UsageSeen            bool               `json:"usage_seen"`
	Inbound              DiagnosticBody     `json:"inbound"`
	Outbound             DiagnosticBody     `json:"outbound"`
	Response             *DiagnosticBody    `json:"response,omitempty"`
	ResponsePreview      *DiagnosticPreview `json:"response_preview,omitempty"`
	ResponseAttempt      int                `json:"response_attempt,omitempty"`
	ResponseReadComplete bool               `json:"response_read_complete"`
}
