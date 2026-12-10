package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func findChannel(c *domain.BusinessConfig, id string) int {
	for i, v := range c.Channels {
		if v.ID == id {
			return i
		}
	}
	return -1
}
func findKey(c *domain.BusinessConfig, id string) int {
	for i, v := range c.Keys {
		if v.ID == id {
			return i
		}
	}
	return -1
}
func (s *SQLStore) WriteChannel(ctx context.Context, id string, req domain.ChannelWrite, maxSeconds int) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		if len(req.InitialKeys) > domain.MaxImportItems || (id != "" && len(req.InitialKeys) != 0) {
			return nil, domain.Invalid("initial_keys", "create_only_or_too_many")
		}
		for _, key := range req.InitialKeys {
			if !domain.ValidCredential(key.Credential) || !validKeyLabels(key.Name, key.Note) {
				return nil, domain.Invalid("initial_keys", "invalid_credential_or_labels")
			}
		}
		if err := req.ChannelInput.Validate(c.Settings, maxSeconds); err != nil {
			return nil, err
		}
		index := findChannel(c, id)
		action := domain.AuditChannelUpdate
		var before *bool
		if id == "" {
			if len(c.Channels) >= domain.MaxChannels {
				return nil, domain.Invalid("channels", "too_many")
			}
			id = newID("ch_")
			index = len(c.Channels)
			action = domain.AuditChannelCreate
			c.Channels = append(c.Channels, domain.Channel{ID: id, HeaderSet: map[string]string{}, HeaderRemove: []string{}, IPRewrite: domain.IPRewrite{Headers: []string{}, Addresses: []string{}, Bindings: map[string]string{}}})
		} else if index < 0 {
			return nil, domain.ErrNotFound
		} else {
			v := c.Channels[index].Enabled
			before = &v
		}
		channel := &c.Channels[index]
		if channel.RouteIdentityID == "" || channel.BaseURL != req.BaseURL || channel.Adapter != req.Adapter {
			channel.RouteIdentityID = newID("route_")
		}
		req.ChannelInput.Apply(channel)
		// Changing channel capabilities must not leave an existing model's protocol dangling.
		for _, m := range c.Models {
			if m.UsesChannel(id) {
				if err := m.Input().ValidateChannels(c.Channels); err != nil {
					return nil, domain.Invalid("protocols", "referenced_by_model")
				}
			}
		}
		events, err := s.configureNetwork(ctx, tx, c, index, req.ChannelInput)
		if err != nil {
			return nil, err
		}
		for _, input := range req.InitialKeys {
			key, created, err := s.insertKey(ctx, tx, c, id, input.Credential, input.Name, input.Note)
			if err != nil {
				return nil, err
			}
			if created {
				events = append(events, domain.AuditEvent{Action: domain.AuditImport, EntityID: key.ID, Details: domain.AuditDetails{Created: 1}})
			}
		}
		if len(req.InitialKeys) != 0 {
			more, err := allocateIPs(ctx, tx, c, index, nil)
			if err != nil {
				return nil, err
			}
			events = append(events, more...)
		}
		return append(events, domain.AuditEvent{Action: action, EntityID: id, Details: domain.AuditDetails{BeforeEnabled: before, AfterEnabled: &channel.Enabled}}), nil
	})
}
func (s *SQLStore) DeleteChannel(ctx context.Context, id string, rev domain.DraftRevision) (domain.Draft, error) {
	return s.MutateDraft(ctx, rev, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		index := findChannel(c, id)
		if index < 0 {
			return nil, domain.ErrNotFound
		}
		events := []domain.AuditEvent{}
		for i, m := range c.Models {
			if m.UsesChannel(id) {
				bindings := []domain.ModelChannel{}
				for _, binding := range m.Bindings() {
					if binding.ChannelID != id {
						bindings = append(bindings, binding.Clone())
					}
				}
				m.ChannelBindings = bindings
				m.ChannelID, m.RoutingStrategy, m.Routes = "", "", []domain.TargetRoute{}
				m.RoutingIncomplete = !m.RoutingComplete(c.Channels)
				if err := m.Input().ValidateChannels(c.Channels); err != nil {
					return nil, err
				}
				domain.PruneReferenceTargets(&m)
				c.Models[i] = m
				events = append(events, domain.AuditEvent{Action: domain.AuditModel, EntityID: m.ID})
			}
		}
		keys := []domain.KeyConfig{}
		retired := 0
		for _, k := range c.Keys {
			if k.ChannelID == id {
				retired++
			} else {
				keys = append(keys, k)
			}
		}
		c.Keys = keys
		c.Channels = append(c.Channels[:index], c.Channels[index+1:]...)
		return append(events, domain.AuditEvent{Action: domain.AuditChannelDelete, EntityID: id, Details: domain.AuditDetails{Retired: retired}}), nil
	})
}
