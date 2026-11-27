package gateway

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.routes) == 0 {
		return domain.TargetRoute{}, false
	}
	if !s.weighted {
		r := s.routes[s.cursor%uint64(len(s.routes))]
		s.cursor++
		return r, true
	}
	chosen := 0
	var total int64
	for i, r := range s.routes {
		w := int64(r.Weight)
		total += w
		s.current[i] += w
		if s.current[i] > s.current[chosen] {
			chosen = i
		}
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
	k := r.keys[m.ChannelID]
	if k == nil {
		k = &keyCursor{}
		if version >= r.version {
			r.keys[m.ChannelID] = k
		}
	}
	return e.selector, k
}
