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
		if channel.Adapter != "" && channel.Adapter != req.Adapter {
			// This cache is replaceable; historical pricing evidence remains in
			// model versions. Removing it also prevents revival after A -> B -> A.
			if _, err := tx.ExecContext(ctx, `DELETE FROM pricing_snapshots WHERE channel_id=?`, id); err != nil {
				return nil, err
			}
		}
		if channel.Adapter != req.Adapter && channel.PricingSource != nil {
			// A parser change must invalidate the previous price snapshot/evidence.
			source := *channel.PricingSource
			source.Format = ""
			if req.Adapter == domain.Sub2API {
				source.Format = "sub2api"
			}
			channel.PricingSource = &source
		}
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
	return s.DeleteEntities(ctx, "channel", domain.BatchDeleteRequest{DraftRevision: rev, IDs: []string{id}})
}
