package snapshot

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
)

// BeginEdit orders immediate saves with legacy publication. Preparation reserves
// memory before the database commit; the gate prevents stale local acquisitions.
func (m *Manager) BeginEdit(ctx context.Context) (func(domain.BusinessConfig) (func(domain.VersionID), error), func(), error) {
	select {
	case m.writer <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	release := func() { <-m.writer }
	prepare := func(c domain.BusinessConfig) (func(domain.VersionID), error) {
		raw, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		s, err := m.prepare(string(raw))
		if err != nil {
			return nil, err
		}
		if err = m.lockGate(ctx, true); err != nil {
			m.mu.Lock()
			m.used -= s.size
			m.mu.Unlock()
			return nil, err
		}
		var once sync.Once
		return func(v domain.VersionID) {
			once.Do(func() {
				m.mu.Lock()
				m.dropActiveLocked() // Includes unknown commit outcomes: reload authority.
				if v == 0 {
					m.used -= s.size
				} else {
					s.version = v
					if e := m.entries[v]; e != nil {
						e.refs++
						m.used -= s.size
					} else {
						m.entries[v] = &entry{snapshot: s, refs: 1}
					}
					m.active = v
				}
				m.mu.Unlock()
				m.gate.Unlock()
			})
		}, nil
	}
	return prepare, release, nil
}

// AcquireCandidate accounts for an unsaved form snapshot without caching it as a version.
func (m *Manager) AcquireCandidate(c domain.BusinessConfig) (*Handle, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	s, err := m.prepare(string(raw))
	if err != nil {
		return nil, err
	}
	return &Handle{Snapshot: s, release: func() { m.mu.Lock(); m.used -= s.size; m.mu.Unlock() }}, nil
}
