package domain

// Log DTOs keep summary queries independent of raw snapshot payloads.
type LogUsage struct {
	Input      *int64 `json:"input"`
	Output     *int64 `json:"output"`
	CacheRead  *int64 `json:"cache_read"`
	CacheWrite *int64 `json:"cache_write"`
}
type LogFinal struct {
	Source         string `json:"source"`
	Category       string `json:"category"`
	Attempt        int    `json:"attempt"`
	Status         int    `json:"status"`
	Code           string `json:"code"`
	LocalReason    string `json:"local_reason"`
	RuleID         string `json:"rule_id"`
	RuleName       string `json:"rule_name"`
	RuleOrigin     string `json:"rule_origin"`
	ResponseStatus int    `json:"response_status"`
	MatchTruncated bool   `json:"match_truncated"`
	WriteError     string `json:"write_error"`
}
type LogRequest struct {
	ChannelName       string         `json:"channel_name,omitempty"`
	KeyName           string         `json:"key_name,omitempty"`
	TestConfigSource  string         `json:"test_config_source,omitempty"`
	TestBaseVersion   *VersionID     `json:"test_base_version,omitempty"`
	Source            string         `json:"source,omitempty"`
	DraftRevision     *DraftRevision `json:"draft_revision,omitempty"`
	RoutingPolicy     *RoutingPolicy `json:"routing_policy,omitempty"`
	ChannelsTried     *int           `json:"channels_tried,omitempty"`
	StopReason        string         `json:"stop_reason,omitempty"`
	LastAttempt       *int           `json:"last_attempt,omitempty"`
	AssociationID     string         `json:"association_id,omitempty"`
	InstanceID        string         `json:"instance_id,omitempty"`
	Stream            bool           `json:"stream"`
	ResponseCommitted bool           `json:"response_committed"`
	BusinessStarted   *bool          `json:"business_started,omitempty"`
	ID                string         `json:"id"`
	StartedAt         string         `json:"started_at"`
	UpstreamSlot      string         `json:"upstream_slot"`
	Protocol          Protocol       `json:"protocol"`
	Model             string         `json:"model"`
	ChannelID         string         `json:"channel_id"`
	TargetID          string         `json:"target_id"`
	TargetName        string         `json:"target_name"`
	KeyID             string         `json:"key_id"`
	Version           *VersionID     `json:"config_version"`
	Result            string         `json:"result"`
	Status            int            `json:"status"`
	Reason            string         `json:"reason"`
	DurationMS        int64          `json:"duration_ms"`
	FirstResponseMS   *int64         `json:"first_response_ms"`
	Attempts          int            `json:"attempts"`
	Accepted          bool           `json:"accepted"`
	Usage             LogUsage       `json:"usage"`
	Final             *LogFinal      `json:"final"`
	SnapshotID        string         `json:"snapshot_id"`
	CaptureState      string         `json:"capture_state"`
}
type LogAttempt struct {
	QuotaProtection        *bool             `json:"quota_protection,omitempty"`
	QuotaAction            string            `json:"quota_action,omitempty"`
	ChannelName            string            `json:"channel_name,omitempty"`
	KeyName                string            `json:"key_name,omitempty"`
	TestConfigSource       string            `json:"test_config_source,omitempty"`
	TestBaseVersion        *VersionID        `json:"test_base_version,omitempty"`
	DraftRevision          *DraftRevision    `json:"draft_revision,omitempty"`
	Source                 string            `json:"source,omitempty"`
	ClassificationEvidence map[string]string `json:"classification_evidence,omitempty"`
	RoutingAction          string            `json:"routing_action,omitempty"`
	RoutingReason          string            `json:"routing_reason,omitempty"`
	AssociationID          string            `json:"association_id,omitempty"`
	InstanceID             string            `json:"instance_id,omitempty"`
	Stream                 bool              `json:"stream"`
	ResponseCommitted      bool              `json:"response_committed"`
	BusinessStarted        *bool             `json:"business_started,omitempty"`
	RequestID              string            `json:"request_id"`
	Sequence               int               `json:"sequence"`
	StartedAt              string            `json:"started_at"`
	ChannelID              string            `json:"channel_id"`
	TargetID               string            `json:"target_id"`
	TargetName             string            `json:"target_name"`
	KeyID                  string            `json:"key_id"`
	Version                VersionID         `json:"config_version,omitempty"`
	StateRevision          StateRevision     `json:"state_revision"`
	Status                 int               `json:"status"`
	Category               string            `json:"category"`
	ErrorCode              string            `json:"error_code"`
	ClassificationRule     string            `json:"classification_rule"`
	Reason                 string            `json:"reason"`
	DurationMS             int64             `json:"duration_ms"`
	FirstResponseMS        *int64            `json:"first_response_ms"`
	Usage                  LogUsage          `json:"usage"`
	SnapshotID             string            `json:"snapshot_id"`
	CaptureState           string            `json:"capture_state"`
}

// Base64 preserves binary or invalid UTF-8 input; JSON/text flags describe only the retained fragment.
type LogFragment struct {
	Base64        string `json:"base64"`
	OriginalBytes int64  `json:"original_bytes"`
	CapturedBytes int    `json:"captured_bytes"`
	Truncated     bool   `json:"truncated"`
	Missing       bool   `json:"missing"`
	UTF8          bool   `json:"utf8"`
	JSON          bool   `json:"json"`
}
type FailureSnapshot struct {
	ID           string                 `json:"id"`
	RequestID    string                 `json:"request_id"`
	Attempt      int                    `json:"attempt"`
	Kind         string                 `json:"kind"`
	Fields       map[string]LogFragment `json:"fields"`
	PayloadBytes int                    `json:"payload_bytes"`
}
type LogEvent struct {
	Request *LogRequest `json:"request,omitempty"`
	Attempt *LogAttempt `json:"attempt,omitempty"`
}
type LogHealth struct {
	DiagnosticFailures      uint64 `json:"diagnostic_failures"`
	DroppedDiagnosticBodies uint64 `json:"dropped_diagnostic_bodies"`
	DroppedDiagnostics      uint64 `json:"dropped_diagnostics"`
	LastCleanupAt           string `json:"last_cleanup_at"`
	CleanupFailures         uint64 `json:"cleanup_failures"`
	MetadataQueued          int    `json:"metadata_queued"`
	SnapshotsQueued         int    `json:"snapshots_queued"`
	DroppedMetadata         uint64 `json:"dropped_metadata"`
	DroppedSnapshots        uint64 `json:"dropped_snapshots"`
	StorageFailures         uint64 `json:"storage_failures"`
	UncleanShutdown         bool   `json:"unclean_shutdown"`
	LastErrorAt             string `json:"last_error_at"`
}
type LogBatch struct {
	Events    []LogEvent
	Snapshots []FailureSnapshot
	Health    LogHealth
}
type LogQuery struct {
	Before                                                          int64
	Limit                                                           int
	Model, Protocol, ChannelID, KeyID, Result, From, To, ID, Source string
	ModelMatch                                                      string
	CallerRequestID                                                 string
}
type LogPage struct {
	RetentionDays int          `json:"retention_days,omitempty"`
	Items         []LogRequest `json:"items"`
	NextCursor    *string      `json:"next_cursor"`
	Health        LogHealth    `json:"health"`
}
type LogDetail struct {
	Request     LogRequest   `json:"request"`
	Attempts    []LogAttempt `json:"attempts"`
	NextAttempt *string      `json:"next_attempt"`
}
type MinuteStat struct {
	ChannelID       string  `json:"channel_id"`
	FirstResponseMS int64   `json:"first_response_ms"`
	KnownFirst      int64   `json:"known_first"`
	Minute          string  `json:"minute"`
	Requests        int64   `json:"requests"`
	Success         int64   `json:"success"`
	Failed          int64   `json:"failed"`
	Rejected        int64   `json:"rejected"`
	Canceled        int64   `json:"canceled"`
	TimedOut        int64   `json:"timed_out"`
	Switched        int64   `json:"switched"`
	Attempts        int64   `json:"attempts"`
	AttemptFailed   int64   `json:"attempt_failed"`
	DurationMS      int64   `json:"duration_ms"`
	InputTokens     int64   `json:"input_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	KnownUsage      int64   `json:"known_usage"`
	KnownInput      int64   `json:"known_input"`
	KnownOutput     int64   `json:"known_output"`
	Buckets         []int64 `json:"buckets"`
}
type LogOverview struct {
	WindowSeconds        int          `json:"window_seconds"`
	KeyPoolKnown         bool         `json:"key_pool_known"`
	Channels             []LogChannel `json:"channels"`
	From                 string       `json:"from"`
	To                   string       `json:"to"`
	Totals               MinuteStat   `json:"totals"`
	Minutes              []MinuteStat `json:"minutes"`
	Health               LogHealth    `json:"health"`
	LatencyUpperBoundsMS []int64      `json:"latency_upper_bounds_ms"`
}
type LogChannel struct {
	Attempts        int64  `json:"attempts"`
	AttemptFailed   int64  `json:"attempt_failed"`
	ID              string `json:"id"`
	Name            string `json:"name"`
	Enabled         bool   `json:"enabled"`
	Keys            int    `json:"keys"`
	Available       int    `json:"available"`
	Unknown         int    `json:"unknown"`
	Requests        int64  `json:"requests"`
	Success         int64  `json:"success"`
	FirstResponseMS int64  `json:"first_response_ms"`
	KnownFirst      int64  `json:"known_first"`
}
