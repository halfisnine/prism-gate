// Package keystate serializes local updates and tracks authority uncertainty.
package keystate

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"hash/fnv"
	"sync"
)

type Repository interface {
	ReadState(context.Context, string) (domain.KeyState, error)
	ChangeState(context.Context, string, domain.StateRevision, bool, string, bool) (domain.KeyState, error)
	SetKeyProtection(context.Context, string, domain.StateRevision, bool) (domain.KeyState, error)
}
type Service struct {
	repo      Repository
	locks     [128]chan struct{}
	mu        sync.RWMutex
	states    map[string]domain.KeyState
	pending   map[string]bool
	uncertain map[string]bool
}

func New(repo Repository) *Service {
	s := &Service{repo: repo, states: map[string]domain.KeyState{}, pending: map[string]bool{}, uncertain: map[string]bool{}}
	for i := range s.locks {
		s.locks[i] = make(chan struct{}, 1)
	}
	return s
}
func (s *Service) lock(ctx context.Context, id string) (func(), error) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	ch := s.locks[h.Sum32()%uint32(len(s.locks))]
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (s *Service) apply(state domain.KeyState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.states[state.KeyID]; !ok || state.Revision >= old.Revision {
		s.states[state.KeyID] = state
	}
}
func (s *Service) Healthy() bool { s.mu.RLock(); defer s.mu.RUnlock(); return len(s.uncertain) == 0 }
func (s *Service) Cached(id string) (domain.KeyState, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.states[id]
	return v, ok && len(s.uncertain) == 0 && !s.pending[id]
}
func (s *Service) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.states, id)
	delete(s.pending, id)
	delete(s.uncertain, id)
}
func (s *Service) uncertainKey(id string) { s.mu.Lock(); s.uncertain[id] = true; s.mu.Unlock() }

// syncLocked only accepts an authority read at least as new as locally known state.
func (s *Service) syncLocked(ctx context.Context, id string) (domain.KeyState, error) {
	state, err := s.repo.ReadState(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		s.forget(id)
		return domain.KeyState{}, err
	}
	if err != nil {
		s.uncertainKey(id)
		return state, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	known, ok := s.states[id]
	if ok && state.Revision < known.Revision {
		s.uncertain[id] = true
		return known, domain.ErrStateUncertain
	}
	s.states[id] = state
	delete(s.pending, id)
	delete(s.uncertain, id)
	return state, nil
}
func (s *Service) Read(ctx context.Context, id string) (domain.KeyState, error) {
	unlock, err := s.lock(ctx, id)
	if err != nil {
		return domain.KeyState{}, err
	}
	defer unlock()
	return s.syncLocked(ctx, id)
}
func (s *Service) Change(ctx context.Context, id string, expected domain.StateRevision, enabled bool, reason string, quota bool) (domain.KeyState, error) {
	return s.mutate(ctx, id, expected, func() (domain.KeyState, error) { return s.repo.ChangeState(ctx, id, expected, enabled, reason, quota) })
}
func (s *Service) SetProtection(ctx context.Context, id string, expected domain.StateRevision, protect bool) (domain.KeyState, error) {
	return s.mutate(ctx, id, expected, func() (domain.KeyState, error) { return s.repo.SetKeyProtection(ctx, id, expected, protect) })
}
func (s *Service) mutate(ctx context.Context, id string, expected domain.StateRevision, write func() (domain.KeyState, error)) (domain.KeyState, error) {
	unlock, err := s.lock(ctx, id)
	if err != nil {
		return domain.KeyState{}, err
	}
	defer unlock()
	s.mu.Lock()
	known, ok := s.states[id]
	if ok && known.Revision > expected {
		s.mu.Unlock()
		return known, domain.ErrConflict
	}
	s.pending[id] = true
	s.mu.Unlock()
	state, err := write()
	if err == nil {
		s.apply(state)
		s.mu.Lock()
		delete(s.pending, id)
		delete(s.uncertain, id)
		s.mu.Unlock()
		return state, nil
	}
	if errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrNotFound) {
		if errors.Is(err, domain.ErrNotFound) {
			s.forget(id)
			return domain.KeyState{}, err
		}
		latest, e := s.syncLocked(ctx, id)
		if e != nil {
			return latest, e
		}
		return latest, domain.ErrConflict
	}
	// A commit timeout does not prove rollback. Block all new attempts until reconciled.
	s.uncertainKey(id)
	return domain.KeyState{}, domain.ErrStateUncertain
}
func (s *Service) Reconcile(ctx context.Context) error {
	s.mu.RLock()
	ids := make([]string, 0, len(s.uncertain))
	for id := range s.uncertain {
		ids = append(ids, id)
	}
	s.mu.RUnlock()
	for _, id := range ids {
		if _, err := s.Read(ctx, id); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (s *Service) Shared() bool {
	v, ok := s.repo.(interface{ Shared() bool })
	return ok && v.Shared()
}

// Selection never treats local enabled/disabled data as cluster authority.
func (s *Service) Selection(ctx context.Context, id string) (domain.KeyState, bool) {
	if s.Shared() {
		v, err := s.Read(ctx, id)
		return v, err == nil
	}
	return s.Cached(id)
}
