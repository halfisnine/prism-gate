package domain

import (
	"encoding/json"
	"errors"
)

// FailoverSupported is enabled only when the dispatcher can execute schema 5 policies.
const FailoverSupported = false

var ErrFailoverUnsupported = errors.New("failover_not_supported")

type RoutingLimit struct {
	Mode AttemptMode `json:"mode"`
	Max  int         `json:"max,omitempty"`
}
type RoutingTriggers struct {
	Quota                bool `json:"quota"`
	RateLimit            bool `json:"rate_limit"`
	TemporaryUnavailable bool `json:"temporary_unavailable"`
	ModelUnavailable     bool `json:"model_unavailable"`
	ConnectBeforeSend    bool `json:"connect_before_send"`
	AmbiguousTransport   bool `json:"ambiguous_transport"`
}
type RoutingPolicy struct {
	Mode              string           `json:"mode"`
	MaxChannels       *RoutingLimit    `json:"max_channels,omitempty"`
	MaxKeysPerChannel *RoutingLimit    `json:"max_keys_per_channel,omitempty"`
	MaxCalls          *RoutingLimit    `json:"max_calls,omitempty"`
	TotalSeconds      int              `json:"total_seconds,omitempty"`
	Triggers          *RoutingTriggers `json:"triggers,omitempty"`
}

func LegacyRoutingPolicy() *RoutingPolicy { return &RoutingPolicy{Mode: "legacy"} }
func DefaultRoutingPolicy() *RoutingPolicy {
	return &RoutingPolicy{Mode: "failover", MaxChannels: &RoutingLimit{Limited, 3}, MaxKeysPerChannel: &RoutingLimit{Limited, 2}, MaxCalls: &RoutingLimit{Limited, 6}, TotalSeconds: 900, Triggers: &RoutingTriggers{Quota: true, RateLimit: true, TemporaryUnavailable: true, ModelUnavailable: true, ConnectBeforeSend: true}}
}
func (p *RoutingPolicy) Clone() *RoutingPolicy {
	if p == nil {
		return nil
	}
	v := *p
	copyLimit := func(x *RoutingLimit) *RoutingLimit {
		if x == nil {
			return nil
		}
		c := *x
		return &c
	}
	v.MaxChannels, v.MaxKeysPerChannel, v.MaxCalls = copyLimit(p.MaxChannels), copyLimit(p.MaxKeysPerChannel), copyLimit(p.MaxCalls)
	if p.Triggers != nil {
		c := *p.Triggers
		v.Triggers = &c
	}
	return &v
}
func (p *RoutingPolicy) Validate(maxSeconds int) error {
	if p == nil {
		return Invalid("routing_policy", "required")
	}
	if p.Mode == "legacy" {
		if p.MaxChannels != nil || p.MaxKeysPerChannel != nil || p.MaxCalls != nil || p.TotalSeconds != 0 || p.Triggers != nil {
			return Invalid("routing_policy", "legacy_fields_forbidden")
		}
		return nil
	}
	if p.Mode != "failover" || p.Triggers == nil || p.TotalSeconds < 1 || maxSeconds > 0 && p.TotalSeconds > maxSeconds {
		return Invalid("routing_policy", "invalid")
	}
	for _, x := range []struct {
		name    string
		limit   *RoutingLimit
		maximum int
	}{{"max_channels", p.MaxChannels, 200}, {"max_keys_per_channel", p.MaxKeysPerChannel, 100000}, {"max_calls", p.MaxCalls, 100000}} {
		if x.limit == nil || x.limit.Mode != Limited && x.limit.Mode != All || x.limit.Mode == Limited && (x.limit.Max < 1 || x.limit.Max > x.maximum) || x.limit.Mode == All && x.limit.Max != 0 {
			return Invalid("routing_policy."+x.name, "invalid")
		}
	}
	return nil
}
func (p *RoutingPolicy) UnmarshalJSON(raw []byte) error {
	type plain RoutingPolicy
	var next plain
	if err := DecodeStrict(raw, &next); err != nil {
		return Invalid("routing_policy", "invalid")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if next.Mode == "legacy" && len(fields) != 1 {
		return Invalid("routing_policy", "legacy_fields_forbidden")
	}
	if next.Mode == "failover" && len(fields) != 6 {
		return Invalid("routing_policy", "incomplete")
	}
	*p = RoutingPolicy(next)
	return p.Validate(0)
}
func (l *RoutingLimit) UnmarshalJSON(raw []byte) error {
	type plain RoutingLimit
	var next plain
	if err := DecodeStrict(raw, &next); err != nil {
		return Invalid("routing_policy", "invalid")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if next.Mode == All && len(fields) != 1 || next.Mode == Limited && (len(fields) != 2 || string(fields["max"]) == "null") {
		return Invalid("routing_policy", "invalid_limit")
	}
	*l = RoutingLimit(next)
	return nil
}
func (t *RoutingTriggers) UnmarshalJSON(raw []byte) error {
	type plain RoutingTriggers
	var next plain
	if err := DecodeStrict(raw, &next); err != nil {
		return Invalid("routing_policy", "invalid")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if len(fields) != 6 {
		return Invalid("routing_policy.triggers", "incomplete")
	}
	for _, value := range fields {
		if string(value) == "null" {
			return Invalid("routing_policy.triggers", "invalid")
		}
	}
	*t = RoutingTriggers(next)
	return nil
}
func (c BusinessConfig) HasFailover() bool {
	for _, m := range c.Models {
		if m.RoutingPolicy != nil && m.RoutingPolicy.Mode == "failover" {
			return true
		}
	}
	return false
}

// Distinguish an omitted policy (preserve/default) from explicit null (invalid).
func (m *ModelWrite) UnmarshalJSON(raw []byte) error {
	type plain ModelWrite
	var next plain
	if err := DecodeStrict(raw, &next); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if v, ok := fields["routing_policy"]; ok && string(v) == "null" {
		return Invalid("routing_policy", "null_forbidden")
	}
	*m = ModelWrite(next)
	return nil
}
