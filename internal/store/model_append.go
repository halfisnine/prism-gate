package store

import "github.com/halfisnine/prism-gate/internal/domain"

// Called only inside the same CAS transaction as model creation. First settings
// and all existing identities survive; only new channel/target identities arise.
func appendModelChannels(c *domain.BusinessConfig, index int, input domain.ModelInput) ([]domain.AuditEvent, error) {
	m := c.Models[index]
	incoming := input.ChannelBindings
	if len(incoming) == 0 {
		incoming = []domain.ModelChannel{{ChannelID: input.ChannelID, Routes: input.Routes}}
	} else if input.ChannelID != "" || len(input.Routes) != 0 {
		return nil, domain.Invalid("channel_bindings", "ambiguous_legacy_fields")
	}
	if len(incoming) == 0 || len(incoming) > domain.MaxChannels {
		return nil, domain.Invalid("channel_bindings", "invalid_count")
	}
	bindings := make([]domain.ModelChannel, 0, len(m.Bindings())+len(incoming))
	for _, b := range m.Bindings() {
		bindings = append(bindings, b.Clone())
	}
	seenChannels := map[string]bool{}
	changed := false
	for _, add := range incoming {
		if add.ID != "" || seenChannels[add.ChannelID] || len(add.Routes) == 0 || len(add.Routes) > domain.MaxModelRoutes {
			return nil, domain.Invalid("channel_bindings", "invalid_append")
		}
		seenChannels[add.ChannelID] = true
		bi := -1
		for i := range bindings {
			if bindings[i].ChannelID == add.ChannelID {
				bi = i
				break
			}
		}
		if bi < 0 {
			bi = len(bindings)
			bindings = append(bindings, domain.ModelChannel{ID: newID("assoc_"), ChannelID: add.ChannelID, Enabled: true, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{}})
		}
		b := &bindings[bi]
		names := map[string]bool{}
		for _, target := range b.Routes {
			names[target.DownstreamName] = true
		}
		for _, target := range add.Routes {
			if target.ID != "" || !domain.ValidName(target.DownstreamName, 256) {
				return nil, domain.Invalid("routes", "invalid_append_target")
			}
			if names[target.DownstreamName] {
				continue // Do not re-enable or reweight a duplicate, including disabled targets.
			}
			names[target.DownstreamName] = true
			target.ID, target.Weight = newID("target_"), 1
			b.Routes = append(b.Routes, target)
			changed = true
		}
	}
	if !changed {
		return nil, domain.ErrNoChange
	}
	m.ChannelBindings = bindings
	m.ChannelID, m.RoutingStrategy, m.Routes = "", "", []domain.TargetRoute{}
	if m.ChannelStrategy == "" {
		m.ChannelStrategy = domain.RoundRobin
	}
	if m.RoutingPolicy == nil {
		m.RoutingPolicy = domain.LegacyRoutingPolicy()
	}
	if err := m.Input().ValidateChannels(c.Channels); err != nil {
		return nil, err
	}
	m.RoutingIncomplete = !m.RoutingComplete(c.Channels)
	c.Models[index], c.SchemaVersion = m, 7
	return []domain.AuditEvent{{Action: domain.AuditModel, EntityID: m.ID}}, nil
}
