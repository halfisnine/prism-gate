package store

import (
	"context"
	"database/sql"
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
func (s *SQLite) WriteChannel(ctx context.Context, id string, req domain.ChannelWrite, maxSeconds int) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *sql.Tx) ([]domain.AuditEvent, error) {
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
			if m.ChannelID == id {
				for _, p := range m.Protocols {
					found := false
					for _, cp := range channel.Protocols {
						if cp == p {
							found = true
						}
					}
					if !found {
						return nil, domain.Invalid("protocols", "referenced_by_model")
					}
				}
			}
		}
		events, err := s.configureNetwork(ctx, tx, c, index, req.ChannelInput)
		if err != nil {
			return nil, err
		}
		return append(events, domain.AuditEvent{Action: action, EntityID: id, Details: domain.AuditDetails{BeforeEnabled: before, AfterEnabled: &channel.Enabled}}), nil
	})
}
func (s *SQLite) DeleteChannel(ctx context.Context, id string, rev domain.DraftRevision) (domain.Draft, error) {
	return s.MutateDraft(ctx, rev, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		index := findChannel(c, id)
		if index < 0 {
			return nil, domain.ErrNotFound
		}
		for _, m := range c.Models {
			if m.ChannelID == id {
				return nil, domain.Invalid("channel", "referenced_by_model")
			}
		}
		for _, k := range c.Keys {
			if k.ChannelID == id {
				return nil, domain.Invalid("channel", "referenced_by_key")
			}
		}
		c.Channels = append(c.Channels[:index], c.Channels[index+1:]...)
		return []domain.AuditEvent{{Action: domain.AuditChannelDelete, EntityID: id}}, nil
	})
}
