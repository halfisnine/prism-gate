package store

import (
	"context"
	"encoding/json"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// Resolve only immutable historical versions. Current configuration must never
// supply names for a past request, including tests of unsaved/draft changes.
type logNames struct {
	Channels []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"channels"`
	Keys []struct {
		ID        string `json:"id"`
		ChannelID string `json:"channel_id"`
		Name      string `json:"name"`
	} `json:"keys"`
}

type logNameResolver struct {
	store   *SQLStore
	version domain.VersionID
	names   logNames
}

func (r *logNameResolver) fill(ctx context.Context, version domain.VersionID, draft *domain.DraftRevision, source, channel, key string, channelName, keyName *string) {
	if version < 1 || draft != nil || source == "editing" || *channelName != "" && *keyName != "" {
		return
	}
	if r.version != version {
		r.version, r.names = version, logNames{}
		raw, err := r.store.VersionConfig(ctx, version)
		if err != nil || json.Unmarshal([]byte(raw), &r.names) != nil {
			r.names = logNames{}
		}
	}
	if *channelName == "" {
		for _, ch := range r.names.Channels {
			if ch.ID == channel {
				*channelName = ch.Name
				break
			}
		}
	}
	if *keyName == "" {
		for _, k := range r.names.Keys {
			if k.ID == key && k.ChannelID == channel {
				*keyName = k.Name
				if *keyName == "" {
					*keyName = "未命名 Key"
				}
				break
			}
		}
	}
}

func (r *logNameResolver) request(ctx context.Context, item *domain.LogRequest) {
	if item.Version != nil {
		r.fill(ctx, *item.Version, item.DraftRevision, item.TestConfigSource, item.ChannelID, item.KeyID, &item.ChannelName, &item.KeyName)
	}
}

func (r *logNameResolver) attempt(ctx context.Context, item *domain.LogAttempt) {
	r.fill(ctx, item.Version, item.DraftRevision, item.TestConfigSource, item.ChannelID, item.KeyID, &item.ChannelName, &item.KeyName)
}

func (s *SQLStore) namedLogEvents(ctx context.Context, events []domain.LogEvent) []domain.LogEvent {
	resolver := logNameResolver{store: s}
	out := make([]domain.LogEvent, len(events))
	for i, event := range events {
		out[i] = event
		if event.Request != nil {
			copy := *event.Request
			resolver.request(ctx, &copy)
			out[i].Request = &copy
		}
		if event.Attempt != nil {
			copy := *event.Attempt
			resolver.attempt(ctx, &copy)
			out[i].Attempt = &copy
		}
	}
	return out
}
