package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrInvalidJSON = errors.New("invalid JSON, unknown field or trailing data")
var ErrNoChange = errors.New("no configuration changes")
var ErrConflict = errors.New("revision conflict")
var ErrNotFound = errors.New("entity not found")

func DecodeStrict(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var validation *ValidationError
		if errors.As(err, &validation) {
			return err
		}
		return ErrInvalidJSON
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return ErrInvalidJSON
	}
	return nil
}

// Decode a present policy from zero rather than merging omitted fields with defaults.
// In particular, {"mode":"all"} must not inherit max_attempts=3 from EmptyConfig.
func (p *AttemptPolicy) UnmarshalJSON(raw []byte) error {
	type plain AttemptPolicy
	var next plain
	if err := DecodeStrict(raw, &next); err != nil {
		return err
	}
	*p = AttemptPolicy(next)
	return nil
}

func ValidID(value string) bool {
	if len(value) < 1 || len(value) > 80 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func (s Settings) Validate(maxSeconds int) error {
	if _, err := CompileGlobalQuotaRules(s.GlobalQuotaRules); err != nil {
		return err
	}
	return s.validateWithoutGlobalQuota(maxSeconds)
}

// Global quota compilation is owned by the enclosing config validation. Channel
// policy/timeout overrides do not change those rules and must not recompile them.
func (s Settings) validateWithoutGlobalQuota(maxSeconds int) error {
	if e := s.PricingExport.Validate(); e != nil {
		return e
	}
	e := &ValidationError{}
	if days := s.LogRetentionDays(); days < 1 || days > MaxRequestLogRetentionDays {
		e.Fields = append(e.Fields, FieldError{"request_log_retention_days", "invalid"})
	}
	if s.ModelDiscoveryCacheMinutes != nil && (*s.ModelDiscoveryCacheMinutes < 1 || *s.ModelDiscoveryCacheMinutes > 1440) {
		e.Fields = append(e.Fields, FieldError{"model_discovery_cache_minutes", "invalid"})
	}
	add := func(f string) { e.Fields = append(e.Fields, FieldError{f, "invalid"}) }
	if s.AttemptPolicy.Mode != Limited && s.AttemptPolicy.Mode != All || s.AttemptPolicy.Mode == Limited && s.AttemptPolicy.MaxAttempts < 1 || s.AttemptPolicy.Mode == All && s.AttemptPolicy.MaxAttempts != 0 {
		add("attempt_policy")
	}
	for _, v := range []struct {
		name  string
		value int
	}{{"connect_seconds", s.Timeouts.Connect}, {"first_response_seconds", s.Timeouts.First}, {"stream_idle_seconds", s.Timeouts.Idle}, {"total_seconds", s.Timeouts.Total}} {
		if v.value < 1 || v.value > maxSeconds {
			add("timeouts." + v.name)
		}
	}
	if err := ValidateGlobalErrorRules(s.ErrorRules); err != nil {
		add("error_rules")
	}
	if len(e.Fields) > 0 {
		return e
	}
	return nil
}
func ValidateErrorRules(rules []ErrorRule) error {
	limit := 64
	routingExtra, quotaExtra := false, false
	for _, r := range rules {
		if r.LegacyExtraSlot && r.ID == "builtin_quota" && r.Builtin == "quota" {
			quotaExtra = true // Bounded, lossless migration of a previously full global list.
		}
	}
	for _, r := range rules {
		if r.LegacyExtraSlot && IsRoutingCompatibilityRule(r) {
			routingExtra = true
		}
	}
	if quotaExtra {
		limit++
	}
	if routingExtra {
		limit++
	}
	if len(rules) > limit {
		return &ValidationError{[]FieldError{{"error_rules", "too_many"}}}
	}
	ids := map[string]bool{}
	for _, r := range rules {
		bad := !ValidID(r.ID) || ids[r.ID] || utf8.RuneCountInString(r.Name) > 80 || !utf8.ValidString(r.Name) || strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Response.Message) == "" || len(r.Response.Message) > 1024 || !utf8.ValidString(r.Response.Message)
		ids[r.ID] = true
		if r.LegacyExtraSlot && (r.Builtin != "quota" || r.ID != "builtin_quota") && !IsRoutingCompatibilityRule(r) || r.LegacyID != "" && (r.LegacyID != "builtin_quota" || r.ID == "builtin_quota" || r.Builtin != "") {
			bad = true
		}
		if r.Source != "downstream" && r.Source != "local" {
			bad = true
		}
		m := r.Match
		if r.Source == "local" {
			if len(m.LocalReasons) == 0 || m.Category != "" || len(m.Statuses) > 0 || len(m.Codes) > 0 || len(m.Contains) > 0 {
				bad = true
			}
		} else if len(m.LocalReasons) > 0 || m.Category == "" && len(m.Statuses) == 0 && len(m.Codes) == 0 && len(m.Contains) == 0 {
			bad = true
		}
		if m.Category != "" && !oneOf(m.Category, "quota", "auth", "model", "rate_limit", "other") {
			bad = true
		}
		if len(m.Statuses) > 16 {
			bad = true
		}
		for _, v := range m.Statuses {
			if v < 100 || v > 599 {
				bad = true
			}
		}
		for _, vs := range [][]string{m.Codes, m.Contains, m.LocalReasons} {
			if len(vs) > 16 {
				bad = true
			}
			for _, v := range vs {
				if v == "" || len(v) > 256 || !utf8.ValidString(v) {
					bad = true
				}
			}
		}
		for _, v := range m.LocalReasons {
			if !oneOf(v, "total_timeout", "no_available_key", "connect_failed", "internal_error", "routing_exhausted") {
				bad = true
			}
		}
		if r.Builtin != "" && (r.Builtin != "quota" || r.ID != "builtin_quota" || r.Source != "downstream" || m.Category != "quota" || len(m.Statuses)+len(m.Codes)+len(m.Contains)+len(m.LocalReasons) > 0) {
			bad = true
		}
		if bad {
			return &ValidationError{[]FieldError{{"error_rules", "invalid"}}}
		}
	}
	return nil
}
func oneOf(value string, values ...string) bool {
	for _, v := range values {
		if value == v {
			return true
		}
	}
	return false
}
func ValidAuditAction(action AuditAction) bool {
	return oneOf(string(action), string(AuditAdminLogin), string(AuditDiscard), string(AuditPublish), string(AuditEnable), string(AuditDisable), string(AuditKeyProtection), string(AuditImport), string(AuditRebind), string(AuditChannelCreate), string(AuditChannelUpdate), string(AuditChannelDelete), string(AuditKeyRetire), string(AuditKeyUpdate), string(AuditSettings), string(AuditModel), string(AuditPrice), string(AuditRollback), string(AuditMaintenance), string(AuditRotate), string(AuditCollect))
}

func (a AuditEvent) Validate() error {
	if a.EntityName != "" && !ValidName(a.EntityName, 512) {
		return errors.New("invalid audit entity name")
	}
	if !ValidID(a.EntityID) || !ValidAuditAction(a.Action) {
		return errors.New("invalid audit event")
	}
	if a.Details.IPsReleased < 0 || a.Details.SecretsReleased < 0 || a.Details.VersionsDeleted < 0 {
		return errors.New("invalid collection metadata")
	}
	if a.Details.AuthEpoch < 0 || a.Details.AuthEpoch > MaxRevision {
		return errors.New("invalid auth epoch")
	}
	if a.DraftRevision < 0 || int64(a.DraftRevision) > MaxRevision || a.StateRevision < 0 || int64(a.StateRevision) > MaxRevision || a.VersionID < 0 || int64(a.VersionID) > MaxRevision || a.Details.PreviousVersion < 0 || int64(a.Details.PreviousVersion) > MaxRevision || a.Details.SourceVersion < 0 || int64(a.Details.SourceVersion) > MaxRevision || a.Details.Created < 0 || a.Details.Duplicate < 0 || a.Details.Invalid < 0 || a.Details.Retired < 0 {
		return errors.New("invalid audit metadata")
	}
	for _, ip := range []string{a.Details.BeforeIP, a.Details.AfterIP, a.Details.ClientIP} {
		if ip != "" {
			if _, err := netip.ParseAddr(ip); err != nil {
				return errors.New("invalid audit IP")
			}
		}
	}
	return nil
}
func DecodeConfig(raw []byte) (BusinessConfig, error) {
	c := EmptyConfig()
	var doc struct {
		SchemaVersion int             `json:"schema_version"`
		Channels      []Channel       `json:"channels"`
		Keys          []KeyConfig     `json:"keys"`
		Models        []Model         `json:"models"`
		Prices        []Price         `json:"prices"`
		Settings      json.RawMessage `json:"settings"`
	}
	if err := DecodeStrict(raw, &doc); err != nil {
		return c, err
	}
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = 1
	}
	if doc.SchemaVersion < 1 || doc.SchemaVersion > 7 {
		return c, errors.New("unsupported config schema")
	}
	if doc.SchemaVersion < 3 {
		// Read-time migration leaves immutable historical bytes and audit untouched.
		var old struct {
			AttemptPolicy      *AttemptPolicy `json:"attempt_policy"`
			Timeouts           *Timeouts      `json:"timeouts"`
			ErrorRules         []ErrorRule    `json:"error_rules"`
			QuotaErrorResponse *QuotaResponse `json:"quota_error_response"`
		}
		if len(doc.Settings) > 0 {
			if err := DecodeStrict(doc.Settings, &old); err != nil {
				return c, err
			}
		}
		if old.AttemptPolicy != nil {
			c.Settings.AttemptPolicy = *old.AttemptPolicy
		}
		if old.Timeouts != nil {
			c.Settings.Timeouts = *old.Timeouts
		}
		if len(old.ErrorRules) > 0 {
			c.Settings.ErrorRules = migrateReservedRuleIDs(old.ErrorRules)
			found := false
			for _, r := range old.ErrorRules {
				found = found || r.Builtin == "quota"
			}
			if !found {
				builtin := DefaultErrorRules()[0]
				builtin.LegacyExtraSlot = len(old.ErrorRules) == 64
				c.Settings.ErrorRules = append(c.Settings.ErrorRules, builtin)
			}
		}
		if old.QuotaErrorResponse != nil {
			for i, r := range c.Settings.ErrorRules {
				if r.Builtin == "quota" {
					c.Settings.ErrorRules[i].Enabled = old.QuotaErrorResponse.Enabled
					if old.QuotaErrorResponse.Message != "" {
						c.Settings.ErrorRules[i].Response.Message = old.QuotaErrorResponse.Message
					}
				}
			}
		}
	} else {
		c.Settings = Settings{} // Present arrays must not merge into default rule structs.
		if err := DecodeStrict(doc.Settings, &c.Settings); err != nil {
			return c, err
		}
	}
	c.Channels, c.Keys, c.Models, c.Prices = doc.Channels, doc.Keys, doc.Models, doc.Prices
	if doc.SchemaVersion < 3 {
		for i := range c.Channels {
			c.Channels[i].ErrorRules = migrateReservedRuleIDs(c.Channels[i].ErrorRules)
		}
	}
	if c.Channels == nil {
		c.Channels = []Channel{}
	}
	if c.Keys == nil {
		c.Keys = []KeyConfig{}
	}
	if c.Models == nil {
		c.Models = []Model{}
	}
	if c.Prices == nil {
		c.Prices = []Price{}
	}
	if doc.SchemaVersion < 6 {
		for i := range c.Channels {
			c.Channels[i].QuotaRules = MigrateQuotaRules(c.Channels[i].Adapter, c.Channels[i].QuotaRules)
		}
	}
	c.SchemaVersion = 7
	for i := range c.Models {
		c.Models[i].refreshLegacyAssociationID()
		c.Models[i].PricingMappingFingerprint = c.Models[i].ReferenceMappingFingerprint()
	}
	for i := range c.Models {
		if doc.SchemaVersion < 5 {
			if c.Models[i].RoutingPolicy != nil && c.Models[i].RoutingPolicy.Mode != "legacy" {
				return c, Invalid("routing_policy", "requires_schema_5")
			}
			c.Models[i].RoutingPolicy = LegacyRoutingPolicy()
		} else if err := c.Models[i].RoutingPolicy.Validate(0); err != nil {
			return c, err
		}
	}
	if doc.SchemaVersion < 5 {
		c.Settings.ErrorRules = MigrateRoutingErrorRule(c.Settings.ErrorRules)
	}
	return c, nil
}

func migrateReservedRuleIDs(rules []ErrorRule) []ErrorRule {
	used := map[string]bool{}
	for _, r := range rules {
		used[r.ID] = true
	}
	for i := range rules {
		if rules[i].ID != "builtin_quota" || rules[i].Builtin != "" {
			continue
		}
		id := "legacy_builtin_quota"
		for n := 2; used[id]; n++ {
			id = "legacy_builtin_quota_" + strconv.Itoa(n)
		}
		rules[i].ID, rules[i].LegacyID = id, "builtin_quota"
		used[id] = true
	}
	return rules
}
func ValidName(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && len(value) <= max && !strings.ContainsAny(value, "\r\n\x00")
}
