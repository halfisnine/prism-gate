package gateway

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"sync"
)

type selector struct {
	mu       sync.Mutex
	routes   []domain.TargetRoute
	weighted bool
	cursor   uint64
	current  []int64
}

func newSelector(m domain.Model) *selector {
	s := &selector{weighted: m.RoutingStrategy == domain.Weighted}
	for _, r := range m.Routes {
		if r.Enabled {
			s.routes = append(s.routes, r)
		}
	}
	s.current = make([]int64, len(s.routes))
	return s
}
func (s *selector) next() (domain.TargetRoute, bool) {
	return s.nextAllowed(nil)
}
func (s *selector) nextAllowed(allowed map[string]bool) (domain.TargetRoute, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.routes) == 0 {
		return domain.TargetRoute{}, false
	}
	if !s.weighted {
		for i := 0; i < len(s.routes); i++ {
			r := s.routes[s.cursor%uint64(len(s.routes))]
			s.cursor++
			if allowed == nil || allowed[r.ID] {
				return r, true
			}
		}
		return domain.TargetRoute{}, false
	}
	chosen := -1
	var total int64
	for i, r := range s.routes {
		if allowed != nil && !allowed[r.ID] {
			continue
		}
		w := int64(r.Weight)
		total += w
		s.current[i] += w
		if chosen < 0 || s.current[i] > s.current[chosen] {
			chosen = i
		}
	}
	if chosen < 0 {
		return domain.TargetRoute{}, false
	}
	s.current[chosen] -= total
	return s.routes[chosen], true
}

type selectorEntry struct {
	version   domain.VersionID
	signature string
	selector  *selector
}
type keyCursor struct {
	mu     sync.Mutex
	cursor uint64
}

func (k *keyCursor) order(keys []domain.KeyConfig) []domain.KeyConfig {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(keys) == 0 {
		return keys
	}
	start := k.cursor % uint64(len(keys))
	k.cursor++
	out := append([]domain.KeyConfig{}, keys[start:]...)
	return append(out, keys[:start]...)
}

type selectors struct {
	mu      sync.Mutex
	routes  map[string]selectorEntry
	keys    map[string]*keyCursor
	version domain.VersionID
}

func (r *selectors) get(version domain.VersionID, m domain.Model, ids func() ([]string, []string)) (*selector, *keyCursor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if version > r.version {
		modelIDs, channelIDs := ids()
		models := map[string]bool{}
		for _, id := range modelIDs {
			models[id] = true
		}
		for id := range r.routes {
			if !models[id] {
				delete(r.routes, id)
			}
		}
		channels := map[string]bool{}
		for _, id := range channelIDs {
			channels[id] = true
		}
		for id := range r.keys {
			if !channels[id] {
				delete(r.keys, id)
			}
		}
		r.version = version
	}
	// RR ignores weights, including for continuity across irrelevant weight edits.
	signatureModel := m
	signatureModel.RoutingPolicy = nil
	signatureModel.Protocols = nil
	signatureModel.PublicName = ""
	if m.RoutingStrategy == domain.RoundRobin {
		signatureModel.Routes = append([]domain.TargetRoute{}, m.Routes...)
		for i := range signatureModel.Routes {
			signatureModel.Routes[i].Weight = 1
		}
	}
	raw, _ := json.Marshal(signatureModel)
	signature := string(raw)
	e, ok := r.routes[m.ID]
	if !ok || e.signature != signature {
		next := selectorEntry{version: version, signature: signature, selector: newSelector(m)}
		if !ok || version >= e.version {
			r.routes[m.ID] = next
		}
		e = next
	} else if version > e.version {
		e.version = version
		r.routes[m.ID] = e
	}
	if m.ChannelID == "" {
		return e.selector, nil
	}
	k := r.keys[m.ChannelID]
	if k == nil {
		k = &keyCursor{}
		if version >= r.version {
			r.keys[m.ChannelID] = k
		}
	}
	return e.selector, k
}

// chooseChannel performs per-protocol RR/SWRR before any downstream attempt.
// Candidate health/Key availability is deliberately not a cross-channel replay policy.
func (e *Engine) chooseChannel(version domain.VersionID, m domain.Model, protocol domain.Protocol, affinity *domain.ResponseAffinity, s *snapshot.Snapshot) (domain.ModelChannel, bool) {
	return e.chooseChannelAllowed(version, m, protocol, affinity, s, nil)
}
func (e *Engine) chooseChannelAllowed(version domain.VersionID, m domain.Model, protocol domain.Protocol, affinity *domain.ResponseAffinity, s *snapshot.Snapshot, allowed map[string]bool) (domain.ModelChannel, bool) {
	return e.selectors.chooseChannelAllowed(version, m, protocol, affinity, s, allowed)
}
func (ss *selectors) chooseChannelAllowed(version domain.VersionID, m domain.Model, protocol domain.Protocol, affinity *domain.ResponseAffinity, s *snapshot.Snapshot, allowed map[string]bool) (domain.ModelChannel, bool) {
	bindings := m.Bindings()
	if affinity != nil {
		for _, b := range bindings {
			if b.ChannelID == affinity.ChannelID && b.Enabled && (affinity.AssociationID == "" || b.ID == affinity.AssociationID) {
				return b, true
			}
		}
		return domain.ModelChannel{}, false
	}
	choice := domain.Model{ID: m.ID + "/channels/" + string(protocol), RoutingStrategy: m.ChannelStrategy}
	if choice.RoutingStrategy == "" {
		choice.RoutingStrategy = domain.RoundRobin
	}
	for _, b := range bindings {
		ch, ok := s.ForwardChannel(b.ChannelID)
		if b.Enabled && hasEnabledTarget(b) && ok && ch.Enabled && hasProtocol(ch.Protocols, protocol) {
			choice.Routes = append(choice.Routes, domain.TargetRoute{ID: b.ID, DownstreamName: b.ChannelID, Enabled: true, Weight: b.Weight})
		}
	}
	selector, _ := ss.get(version, choice, s.EntityIDs)
	selected, ok := selector.nextAllowed(allowed)
	if !ok {
		return domain.ModelChannel{}, false
	}
	for _, b := range bindings {
		if b.ID == selected.ID {
			return b, true
		}
	}
	return domain.ModelChannel{}, false
}
