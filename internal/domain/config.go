package domain

import "time"

const MaxRevision int64 = 9_007_199_254_740_991
const MaxConfigBytes = 4 << 20

type DraftRevision int64
type StateRevision int64
type VersionID int64
type Protocol string
type Adapter string
type RoutingStrategy string
type AttemptMode string
type BillingType string

const (
	Chat           Protocol        = "openai_chat"
	Responses      Protocol        = "openai_responses"
	Messages       Protocol        = "anthropic_messages"
	Gemini         Protocol        = "gemini"
	NewAPI         Adapter         = "newapi"
	Sub2API        Adapter         = "sub2api"
	Compatible     Adapter         = "openai_compatible"
	RoundRobin     RoutingStrategy = "round_robin"
	Weighted       RoutingStrategy = "weighted"
	Priority       RoutingStrategy = "priority"
	Limited        AttemptMode     = "limited"
	All            AttemptMode     = "all"
	TokenBilling   BillingType     = "token"
	RequestBilling BillingType     = "request"
)

type BusinessConfig struct {
	SchemaVersion int         `json:"schema_version"`
	Channels      []Channel   `json:"channels"`
	Keys          []KeyConfig `json:"keys"`
	Models        []Model     `json:"models"`
	Prices        []Price     `json:"prices"`
	Settings      Settings    `json:"settings"`
}
type Channel struct {
	QualitySource      *QualitySource    `json:"quality_source,omitempty"`
	QuotaMode          string            `json:"quota_mode,omitempty"`
	PricingSource      *PricingSource    `json:"pricing_source,omitempty"`
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Adapter            Adapter           `json:"adapter"`
	BaseURL            string            `json:"base_url"`
	Enabled            bool              `json:"enabled"`
	Protocols          []Protocol        `json:"protocols"`
	HeaderSet          map[string]string `json:"header_set"`
	HeaderRemove       []string          `json:"header_remove"`
	IPRewrite          IPRewrite         `json:"ip_rewrite"`
	AttemptPolicy      *AttemptPolicy    `json:"attempt_policy,omitempty"`
	Timeouts           TimeoutOverrides  `json:"timeouts"`
	ErrorRules         []ErrorRule       `json:"error_rules"`
	QuotaRules         []QuotaRule       `json:"quota_rules"`
	QuotaErrorResponse *QuotaResponse    `json:"quota_error_response,omitempty"`
	RouteIdentityID    string            `json:"route_identity_id,omitempty"`
}
type IPRewrite struct {
	Enabled   bool              `json:"enabled"`
	Headers   []string          `json:"headers"`
	Addresses []string          `json:"addresses"`
	Bindings  map[string]string `json:"bindings"`
}
type KeyConfig struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	Name      string `json:"name"`
	Note      string `json:"note"`
	SecretRef string `json:"secret_ref"`
}
type TargetRoute struct {
	ID             string `json:"target_route_id"`
	DownstreamName string `json:"downstream_name"`
	Enabled        bool   `json:"enabled"`
	Weight         int    `json:"weight"`
}
type Model struct {
	// Derived read-only identity for the immutable legacy single-channel shape.
	LegacyAssociationID string `json:"legacy_association_id,omitempty"`
	// Transaction-local acknowledgment; never accepted from JSON or persisted.
	PricingReviewedMapping    string            `json:"-"`
	PricingMappingFingerprint string            `json:"pricing_mapping_fingerprint,omitempty"`
	RepricingRequired         bool              `json:"repricing_required,omitempty"`
	ReferencePricing          *ReferencePricing `json:"reference_pricing,omitempty"`
	// Server-owned marker permits temporarily incomplete routing after channel deletion.
	RoutingIncomplete bool            `json:"routing_incomplete,omitempty"`
	DisplayName       string          `json:"display_name,omitempty"`
	RoutingPolicy     *RoutingPolicy  `json:"routing_policy"`
	ID                string          `json:"id"`
	PublicName        string          `json:"public_name"`
	ChannelBindings   []ModelChannel  `json:"channel_bindings,omitempty"`
	ChannelStrategy   RoutingStrategy `json:"channel_strategy,omitempty"`
	ChannelID         string          `json:"channel_id"`
	Protocols         []Protocol      `json:"protocols"`
	RoutingStrategy   RoutingStrategy `json:"routing_strategy,omitempty"`
	Routes            []TargetRoute   `json:"routes"`
}
type Price struct {
	Tiered            *TieredQuote       `json:"tiered,omitempty"`
	ReferenceEvidence *ReferenceEvidence `json:"reference_evidence,omitempty"`
	Currency          string             `json:"currency,omitempty"`
	ModelID           string             `json:"model_id"`
	BillingType       BillingType        `json:"billing_type"`
	Input             *Money             `json:"input_usd_per_million"`
	Output            *Money             `json:"output_usd_per_million"`
	CacheRead         *Money             `json:"cache_read_usd_per_million"`
	CacheWrite        *Money             `json:"cache_write_usd_per_million"`
	CacheWrite1h      *Money             `json:"cache_write_1h_usd_per_million,omitempty"`
	CacheWrite12h     *Money             `json:"cache_write_12h_usd_per_million,omitempty"`
	CacheWriteMode    string             `json:"cache_write_mode,omitempty"`
	AudioInput        *Money             `json:"audio_input_usd_per_million,omitempty"`
	AudioOutput       *Money             `json:"audio_output_usd_per_million,omitempty"`
	PerRequest        *Money             `json:"usd_per_request"`
	FreeConfirmed     bool               `json:"free_confirmed"`
}
type AttemptPolicy struct {
	Mode        AttemptMode `json:"mode"`
	MaxAttempts int         `json:"max_attempts,omitempty"`
}
type Timeouts struct {
	Connect int `json:"connect_seconds"`
	First   int `json:"first_response_seconds"`
	Idle    int `json:"stream_idle_seconds"`
	Total   int `json:"total_seconds"`
}
type TimeoutOverrides struct {
	Connect *int `json:"connect_seconds,omitempty"`
	First   *int `json:"first_response_seconds,omitempty"`
	Idle    *int `json:"stream_idle_seconds,omitempty"`
	Total   *int `json:"total_seconds,omitempty"`
}
type Settings struct {
	RequestLogRetentionDays    *int                    `json:"request_log_retention_days,omitempty"`
	GlobalQuotaRules           map[Adapter][]QuotaRule `json:"global_quota_rules,omitempty"`
	PricingExport              *PricingExport          `json:"pricing_export,omitempty"`
	ModelDiscoveryCacheMinutes *int                    `json:"model_discovery_cache_minutes,omitempty"`
	AttemptPolicy              AttemptPolicy           `json:"attempt_policy"`
	Timeouts                   Timeouts                `json:"timeouts"`
	ErrorRules                 []ErrorRule             `json:"error_rules"`
}

const DefaultRequestLogRetentionDays = 7
const MaxRequestLogRetentionDays = 365

func (s Settings) LogRetentionDays() int {
	if s.RequestLogRetentionDays == nil {
		return DefaultRequestLogRetentionDays
	}
	return *s.RequestLogRetentionDays
}

type ErrorRule struct {
	LegacyExtraSlot bool         `json:"legacy_extra_slot,omitempty"`
	LegacyID        string       `json:"legacy_id,omitempty"`
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Enabled         bool         `json:"enabled"`
	Builtin         string       `json:"builtin,omitempty"`
	Source          string       `json:"source"`
	Match           ErrorMatch   `json:"match"`
	Response        RuleResponse `json:"response"`
}
type ErrorMatch struct {
	Category     string   `json:"category,omitempty"`
	Statuses     []int    `json:"statuses,omitempty"`
	Codes        []string `json:"codes,omitempty"`
	Contains     []string `json:"contains,omitempty"`
	LocalReasons []string `json:"local_reasons,omitempty"`
}
type RuleResponse struct {
	Message string `json:"message"`
}
type QuotaResponse struct {
	Enabled bool   `json:"enabled"`
	Message string `json:"message,omitempty"`
}

func EmptyConfig() BusinessConfig {
	return BusinessConfig{SchemaVersion: 4, Channels: []Channel{}, Keys: []KeyConfig{}, Models: []Model{}, Prices: []Price{}, Settings: Settings{AttemptPolicy: AttemptPolicy{Limited, 3}, Timeouts: Timeouts{5, 180, 120, 900}, ErrorRules: DefaultErrorRules()}}
}

type Draft struct {
	Revision      DraftRevision  `json:"revision"`
	BaseVersionID VersionID      `json:"base_version_id"`
	Config        BusinessConfig `json:"config"`
}
type Release struct {
	ID        VersionID `json:"id"`
	CreatedAt string    `json:"created_at"`
	Note      string    `json:"note"`
}
type ReleasePage struct {
	Items      []Release `json:"items"`
	NextCursor *string   `json:"next_cursor"`
}

type AuditAction string

const (
	AuditAdminLogin    AuditAction = "admin.login"
	AuditMaintenance   AuditAction = "cluster.maintenance"
	AuditRotate        AuditAction = "cluster.rotate"
	AuditCollect       AuditAction = "resources.collect"
	AuditDiscard       AuditAction = "config.discard"
	AuditPublish       AuditAction = "config.publish"
	AuditEnable        AuditAction = "key.enable"
	AuditDisable       AuditAction = "key.disable"
	AuditKeyProtection AuditAction = "key.protection"
	AuditImport        AuditAction = "key.import"
	AuditRebind        AuditAction = "ip.rebind"
	AuditChannelCreate AuditAction = "channel.create"
	AuditChannelUpdate AuditAction = "channel.update"
	AuditChannelDelete AuditAction = "channel.delete"
	AuditKeyRetire     AuditAction = "key.retire"
	AuditKeyUpdate     AuditAction = "key.update"
	AuditSettings      AuditAction = "settings.update"
	AuditModel         AuditAction = "model.update"
	AuditPrice         AuditAction = "price.update"
	AuditRollback      AuditAction = "config.rollback"
)

// Audits only accept this small, typed metadata set; no arbitrary JSON or secrets.
type AuditDetails struct {
	BeforeProtection *bool     `json:"before_protection,omitempty"`
	AfterProtection  *bool     `json:"after_protection,omitempty"`
	ClientIP         string    `json:"client_ip,omitempty"`
	IPsReleased      int       `json:"ips_released,omitempty"`
	SecretsReleased  int       `json:"secrets_released,omitempty"`
	VersionsDeleted  int       `json:"versions_deleted,omitempty"`
	AuthEpoch        int64     `json:"auth_epoch,omitempty"`
	Maintenance      *bool     `json:"maintenance,omitempty"`
	PreviousVersion  VersionID `json:"previous_version,omitempty"`
	SourceVersion    VersionID `json:"source_version,omitempty"`
	Retired          int       `json:"retired,omitempty"`
	BeforeEnabled    *bool     `json:"before_enabled,omitempty"`
	AfterEnabled     *bool     `json:"after_enabled,omitempty"`
	BeforeIP         string    `json:"before_ip,omitempty"`
	AfterIP          string    `json:"after_ip,omitempty"`
	Created          int       `json:"created,omitempty"`
	Duplicate        int       `json:"duplicate,omitempty"`
	Invalid          int       `json:"invalid,omitempty"`
}
type AuditEvent struct {
	EntityName    string        `json:"entity_name,omitempty"`
	Action        AuditAction   `json:"action"`
	EntityID      string        `json:"entity_id"`
	DraftRevision DraftRevision `json:"draft_revision,omitempty"`
	StateRevision StateRevision `json:"state_revision,omitempty"`
	VersionID     VersionID     `json:"version_id,omitempty"`
	Details       AuditDetails  `json:"details"`
}
type AuditRecord struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	AuditEvent
}
type AuditPage struct {
	Items      []AuditRecord `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}
type PageQuery struct {
	Action AuditAction
	Before int64
	Limit  int
	Since  time.Time
	Until  time.Time
}

type SettingsPatch struct {
	DraftRevision DraftRevision `json:"draft_revision"`
	Settings      Settings      `json:"settings"`
}
type FieldError struct {
	Field string `json:"field"`
	Code  string `json:"code"`
}
type ValidationError struct {
	Fields []FieldError `json:"fields"`
}

func (e *ValidationError) Error() string { return "configuration validation failed" }

// A missing value-map entry leaves a price unchanged; null clears it and "0"
// explicitly sets zero. This preserves presence without binary floating point.
type PriceChange struct {
	DraftRevision DraftRevision     `json:"draft_revision"`
	ModelID       string            `json:"model_id"`
	Values        map[string]*Money `json:"values"`
}
