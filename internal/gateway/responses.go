package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"github.com/halfisnine/prism-gate/internal/store"
)

type affinityRepository interface {
	ResponseAffinity(context.Context, domain.Protocol, string, string, time.Time) (domain.ResponseAffinity, error)
	SaveResponseAffinity(context.Context, domain.ResponseAffinity, int) error
}
type affinityError struct {
	code   string
	status int
}

func (e *affinityError) Error() string               { return e.code }
func associationError(code string, status int) error { return &affinityError{code, status} }

// All occurrences are visited so escaped or duplicate keys cannot select an
// account different from the one that was validated locally.
func responseString(raw []byte, name string) (string, error) {
	var value string
	count := 0
	invalid := false
	eachField(raw, name, func(v []byte) bool {
		count++
		if bytes.Equal(v, []byte("null")) {
			return false
		}
		if len(v) > 6146 || json.Unmarshal(v, &value) != nil || len(value) > 1024 || strings.ContainsAny(value, "\r\n\x00") {
			invalid = true
		}
		return false
	})
	if count > 1 || invalid {
		return "", associationError("invalid_response_reference", 400)
	}
	return value, nil
}
func (e *Engine) previousResponse(ctx context.Context, s *snapshot.Snapshot, slot, model string, raw []byte) (*domain.ResponseAffinity, error) {
	id, err := responseString(raw, "previous_response_id")
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	repo, ok := e.repo.(affinityRepository)
	if !ok {
		return nil, associationError("conversation_store_unavailable", 409)
	}
	a, err := repo.ResponseAffinity(ctx, domain.Responses, slot, domain.ResponseHash(id), time.Now())
	if errors.Is(err, domain.ErrNotFound) {
		return nil, associationError("conversation_not_found", 404)
	}
	if errors.Is(err, store.ErrAffinityExpired) {
		return nil, associationError("conversation_expired", 409)
	}
	if err != nil {
		return nil, associationError("conversation_store_unavailable", 409)
	}
	m, ok := s.Model(model)
	if !ok || a.PublicModel != model || !hasProtocol(m.Protocols, domain.Responses) {
		return nil, associationError("conversation_route_changed", 409)
	}
	ch, ok := s.ForwardChannel(a.ChannelID)
	if !ok || !ch.Enabled || !hasProtocol(ch.Protocols, domain.Responses) || ch.RouteIdentityID != a.RouteIdentityID {
		return nil, associationError("conversation_route_changed", 409)
	}
	found := false
	for _, b := range m.Bindings() {
		if !b.Enabled || b.ChannelID != a.ChannelID || (a.AssociationID != "" && a.AssociationID != b.ID) {
			continue
		}
		for _, target := range b.Routes {
			if target.ID == a.TargetID && target.Enabled && target.DownstreamName == a.DownstreamModel {
				found = true
			}
		}
	}
	if !found {
		return nil, associationError("conversation_route_changed", 409)
	}
	// Retirement removes active membership, but never deletes retained secrets/state.
	if !s.HasKey(a.KeyID) {
		return nil, associationError("conversation_key_retired", 409)
	}
	state, err := e.states.Read(ctx, a.KeyID)
	if err != nil {
		return nil, associationError("conversation_key_unavailable", 409)
	}
	if !state.Enabled {
		return nil, associationError("conversation_key_disabled", 409)
	}
	return &a, nil
}
func (e *Engine) saveResponseIDs(ctx context.Context, raw []byte, stream bool, a domain.ResponseAffinity, lastSaved ...*string) error {
	if !json.Valid(raw) {
		return associationError("conversation_invalid_response", 409)
	}
	nodes := [][]byte{raw}
	if stream {
		nodes = nil
	}
	count := 0
	eachField(raw, "response", func(v []byte) bool {
		count++
		if count == 1 {
			nodes = append(nodes, v)
		}
		return false
	})
	if count > 1 {
		return associationError("conversation_invalid_response", 409)
	}
	ids := []string{}
	for _, node := range nodes {
		id, err := responseString(node, "id")
		if err != nil {
			return associationError("conversation_invalid_response", 409)
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	if stream {
		id, err := responseString(raw, "response_id")
		if err != nil {
			return associationError("conversation_invalid_response", 409)
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		hash := domain.ResponseHash(id)
		if len(lastSaved) > 0 && *lastSaved[0] == hash {
			continue
		}
		repo, ok := e.repo.(affinityRepository)
		if !ok {
			return associationError("conversation_store_unavailable", 409)
		}
		a.ResponseHash = hash
		a.CreatedAt = time.Now().UTC()
		a.ExpiresAt = a.CreatedAt.Add(e.config.Responses.Retention)
		err := repo.SaveResponseAffinity(ctx, a, e.config.Responses.Capacity)
		if errors.Is(err, store.ErrAffinityCapacity) {
			return associationError("conversation_capacity_exhausted", 409)
		}
		if errors.Is(err, store.ErrAffinityCollision) {
			return associationError("conversation_id_conflict", 409)
		}
		if err != nil {
			return associationError("conversation_store_unavailable", 409)
		}
		if len(lastSaved) > 0 {
			*lastSaved[0] = hash
		}
	}
	return nil
}
func responseAssociation(m Metadata, ch domain.Channel) domain.ResponseAffinity {
	return domain.ResponseAffinity{AssociationID: m.AssociationID, Protocol: domain.Responses, UpstreamSlot: m.UpstreamSlot, PublicModel: m.Model, DownstreamModel: m.TargetName, TargetID: m.TargetID, ChannelID: ch.ID, RouteIdentityID: ch.RouteIdentityID, KeyID: m.KeyID}
}
func affinityFailure(err error) (*affinityError, bool) {
	var a *affinityError
	ok := errors.As(err, &a)
	return a, ok
}

func responseTerminal(name string) bool {
	return name == "response.completed" || name == "response.incomplete"
}
