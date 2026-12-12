package domain

import (
	"crypto/sha256"
	"fmt"
)

// ModelChannel owns target selection independently from model-level channel selection.
type ModelChannel struct {
	ID                     string          `json:"association_id"`
	ChannelID              string          `json:"channel_id"`
	Enabled                bool            `json:"enabled"`
	Weight                 int             `json:"weight"`
	RoutingStrategy        RoutingStrategy `json:"routing_strategy"`
	Routes                 []TargetRoute   `json:"routes"`
	TargetFailoverStatuses *[]int          `json:"target_failover_statuses,omitempty"`
	RemoveOutputTokenLimit bool            `json:"remove_output_token_limit,omitempty"`
}

func LegacyAssociationID(model, channel string) string {
	h := sha256.Sum256([]byte(model + "\x00" + channel))
	return fmt.Sprintf("assoc_%x", h[:16])
}

func (m *Model) refreshLegacyAssociationID() {
	m.LegacyAssociationID = ""
	if len(m.ChannelBindings) == 0 && m.ChannelID != "" {
		m.LegacyAssociationID = LegacyAssociationID(m.ID, m.ChannelID)
	}
}

// Bindings is also the read-time migration for immutable pre-N:M releases.
func (m Model) Bindings() []ModelChannel {
	if len(m.ChannelBindings) > 0 {
		return m.ChannelBindings
	}
	if m.ChannelID == "" {
		return nil
	}
	return []ModelChannel{{ID: LegacyAssociationID(m.ID, m.ChannelID), ChannelID: m.ChannelID, Enabled: true, Weight: 1, RoutingStrategy: m.RoutingStrategy, Routes: m.Routes}}
}
func (m Model) UsesChannel(id string) bool {
	for _, b := range m.Bindings() {
		if b.ChannelID == id {
			return true
		}
	}
	return false
}
func (m Model) Input() ModelInput {
	return ModelInput{allowIncomplete: m.RoutingIncomplete, DisplayName: &m.DisplayName, RoutingPolicy: m.RoutingPolicy.Clone(), PublicName: m.PublicName, ChannelID: m.ChannelID, Protocols: m.Protocols, RoutingStrategy: m.RoutingStrategy, Routes: m.Routes, ChannelBindings: m.ChannelBindings, ChannelStrategy: m.ChannelStrategy}
}

// Only the store, using the existing model's marker, may preserve an incomplete
// model on edit. This permission is not accepted from management JSON.
func (m ModelInput) WithIncompleteRouting(allow bool) ModelInput {
	m.allowIncomplete = allow
	return m
}
func (m Model) RoutingComplete(channels []Channel) bool {
	return m.Input().WithIncompleteRouting(false).ValidateChannels(channels) == nil
}
func (m ModelInput) ValidateChannels(channels []Channel) error {
	if m.allowIncomplete {
		if err := m.validatePublicMetadata(); err != nil {
			return err
		}
		if len(m.ChannelBindings) == 0 && m.ChannelID == "" && len(m.Routes) == 0 && m.RoutingStrategy == "" {
			if m.ChannelStrategy != "" && m.ChannelStrategy != RoundRobin && m.ChannelStrategy != Weighted {
				return Invalid("channel_strategy", "invalid")
			}
			return nil
		}
	}
	byID := map[string]Channel{}
	for _, ch := range channels {
		byID[ch.ID] = ch
	}
	if len(m.ChannelBindings) == 0 {
		if m.RoutingStrategy == Priority {
			return Invalid("routing_strategy", "priority_requires_channel_binding")
		}
		ch, ok := byID[m.ChannelID]
		if !ok {
			return Invalid("channel_id", "not_found")
		}
		if m.ChannelStrategy != "" && m.ChannelStrategy != RoundRobin {
			return Invalid("channel_strategy", "requires_channel_bindings")
		}
		return m.Validate(ch)
	}
	if m.ChannelID != "" || len(m.Routes) > 0 || m.RoutingStrategy != "" {
		return Invalid("channel_bindings", "ambiguous_legacy_fields")
	}
	if len(m.ChannelBindings) > MaxChannels {
		return Invalid("channel_bindings", "too_many")
	}
	if m.ChannelStrategy != "" && m.ChannelStrategy != RoundRobin && m.ChannelStrategy != Weighted {
		return Invalid("channel_strategy", "invalid")
	}
	if len(m.Protocols) < 1 || len(m.Protocols) > 4 {
		return Invalid("protocols", "invalid")
	}
	coverage := map[Protocol]bool{}
	seen, ids := map[string]bool{}, map[string]bool{}
	enabled, targets := false, 0
	for _, b := range m.ChannelBindings {
		if b.RoutingStrategy == Priority && m.RoutingPolicy != nil && m.RoutingPolicy.Mode != "failover" {
			return Invalid("routing_strategy", "priority_requires_failover")
		}
		if b.TargetFailoverStatuses != nil {
			if len(*b.TargetFailoverStatuses) > 200 {
				return Invalid("target_failover_statuses", "too_many")
			}
			for _, status := range *b.TargetFailoverStatuses {
				if status < 400 || status > 599 {
					return Invalid("target_failover_statuses", "invalid_status")
				}
			}
		}
		ch, ok := byID[b.ChannelID]
		if !ok || seen[b.ChannelID] {
			return Invalid("channel_bindings", "unknown_or_duplicate_channel")
		}
		seen[b.ChannelID] = true
		if b.ID != "" {
			if !ValidID(b.ID) || ids[b.ID] {
				return Invalid("association_id", "duplicate_or_invalid_id")
			}
			ids[b.ID] = true
		}
		if b.Weight < 1 || b.Weight > 1000000 {
			return Invalid("channel_bindings", "invalid_weight")
		}
		intersection := []Protocol{}
		for _, p := range m.Protocols {
			for _, cp := range ch.Protocols {
				if cp == p {
					intersection = append(intersection, p)
					if b.Enabled {
						coverage[p] = true
					}
					break
				}
			}
		}
		if len(intersection) == 0 {
			return Invalid("protocols", "channel_mismatch")
		}
		in := ModelInput{DisplayName: m.DisplayName, PublicName: m.PublicName, Protocols: intersection, RoutingStrategy: b.RoutingStrategy, Routes: b.Routes}
		if err := in.Validate(ch); err != nil {
			return err
		}
		targets += len(b.Routes)
		enabled = enabled || b.Enabled
	}
	// Bound the per-model routing snapshot just as the previous target list was bounded.
	if targets > 1024 {
		return Invalid("routes", "too_many_total_targets")
	}
	if !enabled && !m.allowIncomplete {
		return Invalid("channel_bindings", "no_enabled_channel")
	}
	unique := map[Protocol]bool{}
	for _, p := range m.Protocols {
		if (!coverage[p] && !m.allowIncomplete) || unique[p] {
			return Invalid("protocols", "channel_mismatch")
		}
		unique[p] = true
	}
	return nil
}

// A nil list uses defaults; an explicitly empty list disables status switching.
func (b ModelChannel) SwitchTargetOn(status int) bool {
	statuses := []int{429, 500, 502, 503, 504}
	if b.TargetFailoverStatuses != nil {
		statuses = *b.TargetFailoverStatuses
	}
	for _, n := range statuses {
		if n == status {
			return true
		}
	}
	return false
}
func (b ModelChannel) Clone() ModelChannel {
	b.Routes = append([]TargetRoute{}, b.Routes...)
	if b.TargetFailoverStatuses != nil {
		v := append([]int{}, (*b.TargetFailoverStatuses)...)
		b.TargetFailoverStatuses = &v
	}
	return b
}
func (b *ModelChannel) NormalizeTargetStatuses() {
	if b.TargetFailoverStatuses == nil {
		return
	}
	out := []int{}
	seen := map[int]bool{}
	for _, n := range *b.TargetFailoverStatuses {
		if !seen[n] {
			out = append(out, n)
			seen[n] = true
		}
	}
	b.TargetFailoverStatuses = &out
}
