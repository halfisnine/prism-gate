package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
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
	if dec.Decode(dst) != nil {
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
	e := &ValidationError{}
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
	if err := ValidateErrorRules(s.ErrorRules); err != nil {
		add("error_rules")
	}
	if len(e.Fields) > 0 {
		return e
	}
	return nil
}
func ValidateErrorRules(rules []ErrorRule) error {
	if len(rules) > 64 {
		return &ValidationError{[]FieldError{{"error_rules", "too_many"}}}
	}
	ids := map[string]bool{}
	for _, r := range rules {
		bad := !ValidID(r.ID) || ids[r.ID] || utf8.RuneCountInString(r.Name) > 80 || r.Name == "" || r.Response.Message == "" || len(r.Response.Message) > 1024 || !utf8.ValidString(r.Response.Message)
		ids[r.ID] = true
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
			if !oneOf(v, "total_timeout", "no_available_key", "connect_failed", "internal_error") {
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
func (a AuditEvent) Validate() error {
	if !ValidID(a.EntityID) || !oneOf(string(a.Action), string(AuditDiscard), string(AuditPublish), string(AuditEnable), string(AuditDisable), string(AuditImport), string(AuditRebind), string(AuditChannelCreate), string(AuditChannelUpdate), string(AuditChannelDelete), string(AuditKeyRetire), string(AuditKeyUpdate), string(AuditSettings), string(AuditModel), string(AuditPrice), string(AuditRollback)) {
		return errors.New("invalid audit event")
	}
	if a.DraftRevision < 0 || int64(a.DraftRevision) > MaxRevision || a.StateRevision < 0 || int64(a.StateRevision) > MaxRevision || a.VersionID < 0 || int64(a.VersionID) > MaxRevision || a.Details.PreviousVersion < 0 || int64(a.Details.PreviousVersion) > MaxRevision || a.Details.SourceVersion < 0 || int64(a.Details.SourceVersion) > MaxRevision || a.Details.Created < 0 || a.Details.Duplicate < 0 || a.Details.Invalid < 0 || a.Details.Retired < 0 {
		return errors.New("invalid audit metadata")
	}
	for _, ip := range []string{a.Details.BeforeIP, a.Details.AfterIP} {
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
	if err := DecodeStrict(raw, &c); err != nil {
		return c, err
	}
	if c.SchemaVersion != 1 && c.SchemaVersion != 2 {
		return c, errors.New("unsupported config schema")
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
	if c.Settings.ErrorRules == nil {
		c.Settings.ErrorRules = []ErrorRule{}
	}
	return c, nil
}
func ValidName(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && len(value) <= max && !strings.ContainsAny(value, "\r\n\x00")
}
