// Package snapshot holds only the active configuration and explicitly retained versions.
package snapshot

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/catalog"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"maps"
	"strings"
	"sync"
	"time"
)

var ErrBudget = errors.New("configuration snapshot budget exhausted")

type Repository interface {
	ActiveVersion(context.Context) (int64, error)
	VersionConfig(context.Context, domain.VersionID) (string, error)
	Draft(context.Context) (domain.Draft, error)
	PublishConfig(context.Context, domain.PublishRequest, domain.BusinessConfig, int) (domain.PublicationResult, error)
}
type Snapshot struct {
	catalog       *catalog.Catalog
	globalErrors  finalerror.CompiledRules
	channelErrors map[string]finalerror.CompiledRules
	quotaRules    map[string][]domain.CompiledQuotaRule
	version       domain.VersionID
	config        domain.BusinessConfig
	raw           string
	size          int64
	keys          map[string]bool
	models        map[string]int
	channels      map[string]int
	channelKeys   map[string][]domain.KeyConfig
}

func (s *Snapshot) Catalog() *catalog.Catalog { return s.catalog }
func (s *Snapshot) Version() domain.VersionID { return s.version }
func (s *Snapshot) HasKey(id string) bool     { return s.keys[id] }
func (s *Snapshot) ConfigCopy() (domain.BusinessConfig, error) {
	return domain.DecodeConfig([]byte(s.raw))
}
func (s *Snapshot) Model(name string) (domain.Model, bool) {
	index, ok := s.models[name]
	if !ok {
		return domain.Model{}, false
	}
	m := s.config.Models[index]
	m.RoutingPolicy = m.RoutingPolicy.Clone()
	m.Routes = append([]domain.TargetRoute{}, m.Routes...)
	m.ChannelBindings = append([]domain.ModelChannel{}, m.ChannelBindings...)
	for i := range m.ChannelBindings {
		m.ChannelBindings[i] = m.ChannelBindings[i].Clone()
	}
	m.Protocols = append([]domain.Protocol{}, m.Protocols...)
	return m, true
}

// ForwardChannel returns only bounded per-request metadata; large address pools and
// all-key bindings remain shared privately inside the immutable snapshot.
func (s *Snapshot) ForwardChannel(id string) (domain.Channel, bool) {
	i, ok := s.channels[id]
	if !ok {
		return domain.Channel{}, false
	}
	ch := s.config.Channels[i]
	ch.RouteIdentityID = domain.EffectiveRouteIdentity(ch, s.version)
	ch.Protocols = append([]domain.Protocol{}, ch.Protocols...)
	ch.HeaderSet = maps.Clone(ch.HeaderSet)
	ch.HeaderRemove = append([]string{}, ch.HeaderRemove...)
	ch.IPRewrite = domain.IPRewrite{Enabled: ch.IPRewrite.Enabled, Headers: append([]string{}, ch.IPRewrite.Headers...)}
	ch.ErrorRules = nil
	ch.QuotaRules = nil
	ch.QuotaErrorResponse = nil
	copyInt := func(p *int) *int {
		if p == nil {
			return nil
		}
		v := *p
		return &v
	}
	ch.Timeouts = domain.TimeoutOverrides{Connect: copyInt(ch.Timeouts.Connect), First: copyInt(ch.Timeouts.First), Idle: copyInt(ch.Timeouts.Idle), Total: copyInt(ch.Timeouts.Total)}
	if ch.AttemptPolicy != nil {
		v := *ch.AttemptPolicy
		ch.AttemptPolicy = &v
	}
	return ch, true
}
func (s *Snapshot) ResolveFinal(channel string, p domain.Protocol, err finalerror.Error) finalerror.Result {
	var quota *domain.QuotaResponse
	if i, ok := s.channels[channel]; ok {
		quota = s.config.Channels[i].QuotaErrorResponse
	}
	return finalerror.ResolveCompiled(p, err, s.globalErrors, s.channelErrors[channel], quota)
}
func (s *Snapshot) Classify(channel string, status int, raw []byte) adapter.Classification {
	i, ok := s.channels[channel]
	if !ok {
		return adapter.Classification{Category: "provider_error"}
	}
	return adapter.Classify(s.config.Channels[i].Adapter, status, raw, s.quotaRules[channel])
}
func (s *Snapshot) Binding(channel, key string) string {
	if i, ok := s.channels[channel]; ok {
		return s.config.Channels[i].IPRewrite.Bindings[key]
	}
	return ""
}
func (s *Snapshot) ChannelKeyCount(channel string) int { return len(s.channelKeys[channel]) }
func (s *Snapshot) ChannelKeys(channel string) []domain.KeyConfig {
	return append([]domain.KeyConfig{}, s.channelKeys[channel]...)
}
func (s *Snapshot) Settings() domain.Settings {
	v := s.config.Settings
	v.ErrorRules = nil
	v.GlobalQuotaRules = nil
	return v
}
func (s *Snapshot) EntityIDs() ([]string, []string) {
	models := make([]string, 0, len(s.models))
	channels := make([]string, 0, len(s.channels))
	for _, m := range s.config.Models {
		models = append(models, m.ID)
		for _, b := range m.Bindings() {
			models = append(models, b.ID)
		}
		for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
			models = append(models, m.ID+"/channels/"+string(p))
		}
	}
	for _, c := range s.config.Channels {
		channels = append(channels, c.ID)
	}
	return models, channels
}

type entry struct {
	snapshot *Snapshot
	refs     int
}
type flight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	ready   bool
	entry   *entry
	err     error
}
type Handle struct {
	Snapshot *Snapshot
	release  func()
	once     sync.Once
}

func (h *Handle) Release() {
	if h != nil {
		h.once.Do(h.release)
	}
}

type Manager struct {
	repo       Repository
	maxSeconds int
	budget     int64
	gate       sync.RWMutex
	mu         sync.Mutex
	used       int64
	active     domain.VersionID
	epoch      uint64
	entries    map[domain.VersionID]*entry
	flights    map[domain.VersionID]*flight
	writer     chan struct{}
}

func New(repo Repository, budget int64, maxSeconds int) *Manager {
	return &Manager{repo: repo, budget: budget, maxSeconds: maxSeconds, entries: map[domain.VersionID]*entry{}, flights: map[domain.VersionID]*flight{}, writer: make(chan struct{}, 1)}
}
func (m *Manager) Stats() (int64, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used, len(m.entries)
}

// AcquireDraft compiles a bounded, request-owned snapshot without publishing or
// entering the version cache. Authorization rechecks its revision before IO.
func (m *Manager) AcquireDraft(ctx context.Context, revision domain.DraftRevision) (*Handle, error) {
	d, err := m.repo.Draft(ctx)
	if err != nil {
		return nil, err
	}
	if d.Revision != revision {
		return nil, domain.ErrConflict
	}
	raw, err := json.Marshal(d.Config)
	if err != nil {
		return nil, err
	}
	s, err := m.prepare(string(raw))
	if err != nil {
		return nil, err
	}
	return &Handle{Snapshot: s, release: func() { m.mu.Lock(); m.used -= s.size; m.mu.Unlock() }}, nil
}
func (m *Manager) releaseLocked(e *entry) {
	e.refs--
	if e.refs == 0 {
		if m.entries[e.snapshot.version] == e {
			delete(m.entries, e.snapshot.version)
		}
		m.used -= e.snapshot.size
	}
}
func (m *Manager) handleLocked(e *entry) *Handle {
	e.refs++
	return &Handle{Snapshot: e.snapshot, release: func() { m.mu.Lock(); defer m.mu.Unlock(); m.releaseLocked(e) }}
}

// Estimate reserves raw bytes, decoded objects, public catalog, indexes, and conservative allocation overhead.
func Estimate(raw string) int64 {
	return int64(len(raw))*6 + 8192 + int64(strings.Count(raw, `"regex"`))*32768 + int64(strings.Count(raw, `"quota_mode"`))*32*256
}
func (m *Manager) prepare(raw string) (*Snapshot, error) {
	size := Estimate(raw)
	m.mu.Lock()
	if size > m.budget-m.used {
		m.mu.Unlock()
		return nil, ErrBudget
	}
	m.used += size
	m.mu.Unlock()
	failed := true
	defer func() {
		if failed {
			m.mu.Lock()
			m.used -= size
			m.mu.Unlock()
		}
	}()
	c, err := domain.DecodeConfig([]byte(raw))
	if err != nil {
		return nil, err
	}
	globalQuota, err := domain.ValidateConfigWithQuota(c, m.maxSeconds)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{config: c, raw: raw, size: size, keys: map[string]bool{}, models: map[string]int{}, channels: map[string]int{}, channelKeys: map[string][]domain.KeyConfig{}}
	s.catalog, err = catalog.Build(c)
	if err != nil {
		return nil, err
	}
	s.globalErrors = finalerror.Compile(c.Settings.ErrorRules)
	s.channelErrors = map[string]finalerror.CompiledRules{}
	for _, k := range c.Keys {
		s.keys[k.ID] = true
		s.channelKeys[k.ChannelID] = append(s.channelKeys[k.ChannelID], k)
	}
	for i, ch := range c.Channels {
		s.channels[ch.ID] = i
		s.channelErrors[ch.ID] = finalerror.Compile(ch.ErrorRules)
		if s.quotaRules == nil {
			s.quotaRules = map[string][]domain.CompiledQuotaRule{}
		}
		s.quotaRules[ch.ID], err = domain.MergeQuotaRules(ch, globalQuota[ch.Adapter])
		if err != nil {
			return nil, err
		}
	}
	for i, model := range c.Models {
		s.models[model.PublicName] = i
	}
	failed = false
	return s, nil
}
func (m *Manager) load(ctx context.Context, id domain.VersionID, f *flight) {
	defer f.cancel()
	raw, err := m.repo.VersionConfig(ctx, id)
	// Cross the publication barrier before reserving/compiling: a committed version
	// may still be represented by Publish's candidate reservation, not an entry.
	if err == nil {
		err = m.lockGate(ctx, false)
		if err == nil {
			defer m.gate.RUnlock()
		}
	}
	var s *Snapshot
	// Publication may have installed the same immutable version while IO was pending.
	// Reuse it before reserving budget or compiling a duplicate object.
	m.mu.Lock()
	existing := m.entries[id]
	if existing != nil && err == nil {
		existing.refs++
		f.entry = existing
	}
	m.mu.Unlock()
	if f.entry == nil && err == nil {
		if err = ctx.Err(); err == nil {
			s, err = m.prepare(raw)
		}
	}
	if s != nil && !domain.FailoverSupported && s.config.HasFailover() {
		m.mu.Lock()
		m.used -= s.size
		m.mu.Unlock()
		s = nil
		err = domain.ErrFailoverUnsupported
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if f.entry == nil {
		// A publication may also have won the race during preparation.
		if e := m.entries[id]; e != nil && (err == nil || errors.Is(err, ErrBudget)) {
			if s != nil {
				m.used -= s.size
			}
			e.refs++
			f.entry = e
			err = nil
		} else if err == nil {
			s.version = id
			e := &entry{snapshot: s, refs: 1}
			m.entries[id] = e
			f.entry = e
		}
	}
	f.err = err
	f.ready = true
	if f.waiters == 0 && f.entry != nil {
		m.releaseLocked(f.entry)
	}
	if m.flights[id] == f {
		delete(m.flights, id)
	}
	close(f.done)
}
func (m *Manager) AcquireVersion(ctx context.Context, id domain.VersionID) (*Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if e := m.entries[id]; e != nil {
		h := m.handleLocked(e)
		m.mu.Unlock()
		return h, nil
	}
	f := m.flights[id]
	if f == nil {
		loadctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &flight{done: make(chan struct{}), cancel: cancel}
		m.flights[id] = f
		f.waiters++
		go m.load(loadctx, id, f)
	} else {
		f.waiters++
	}
	m.mu.Unlock()
	select {
	case <-f.done:
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f.waiters--
	var h *Handle
	err := ctx.Err()
	if err == nil && f.ready {
		err = f.err
		if err == nil {
			h = m.handleLocked(f.entry)
		}
	}
	if f.waiters == 0 {
		if f.ready {
			if f.entry != nil {
				m.releaseLocked(f.entry)
			}
		} else {
			f.cancel()
			if m.flights[id] == f {
				delete(m.flights, id)
			}
		}
	}
	return h, err
}

// Contention is rare (publication only); a bounded timer avoids waiter goroutines
// and lets inference release admission immediately when its deadline expires.
func (m *Manager) lockGate(ctx context.Context, write bool) error {
	try := m.gate.TryRLock
	if write {
		try = m.gate.TryLock
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if try() {
		return nil
	}
	timer := time.NewTicker(5 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			if try() {
				return nil
			}
		}
	}
}
func (m *Manager) AcquireActive(ctx context.Context) (*Handle, error) {
	if shared, ok := m.repo.(interface{ Shared() bool }); ok && shared.Shared() {
		id, err := m.repo.ActiveVersion(ctx)
		if err != nil {
			return nil, err
		}
		h, err := m.AcquireVersion(ctx, domain.VersionID(id))
		if err != nil {
			return nil, err
		}
		if err = m.lockGate(ctx, true); err != nil {
			h.Release()
			return nil, err
		}
		m.mu.Lock()
		if domain.VersionID(id) > m.active {
			old := m.entries[m.active]
			m.active = domain.VersionID(id)
			m.entries[m.active].refs++
			if old != nil {
				m.releaseLocked(old)
			}
		}
		m.mu.Unlock()
		m.gate.Unlock()
		return h, nil
	}

	for {
		if err := m.lockGate(ctx, false); err != nil {
			return nil, err
		}
		m.mu.Lock()
		if e := m.entries[m.active]; m.active != 0 && e != nil {
			h := m.handleLocked(e)
			m.mu.Unlock()
			m.gate.RUnlock()
			return h, nil
		}
		epoch := m.epoch
		m.mu.Unlock()
		m.gate.RUnlock()
		id, err := m.repo.ActiveVersion(ctx)
		if err != nil {
			return nil, err
		}
		h, err := m.AcquireVersion(ctx, domain.VersionID(id))
		if err != nil {
			return nil, err
		}
		if err := m.lockGate(ctx, true); err != nil {
			h.Release()
			return nil, err
		}
		m.mu.Lock()
		if m.epoch != epoch {
			m.mu.Unlock()
			m.gate.Unlock()
			h.Release()
			continue
		}
		if m.active == 0 {
			m.active = domain.VersionID(id)
			m.entries[m.active].refs++
		}
		current := m.active
		m.mu.Unlock()
		m.gate.Unlock()
		if current == domain.VersionID(id) {
			return h, nil
		}
		h.Release()
	}
}
func (m *Manager) dropActiveLocked() {
	m.epoch++
	if e := m.entries[m.active]; e != nil {
		m.releaseLocked(e)
	}
	m.active = 0
}
func (m *Manager) Publish(ctx context.Context, req domain.PublishRequest) (domain.PublicationResult, error) {
	var result domain.PublicationResult
	select {
	case m.writer <- struct{}{}:
		defer func() { <-m.writer }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	d, err := m.repo.Draft(ctx)
	if err != nil {
		return result, err
	}
	if d.Revision != req.ExpectedDraftRevision {
		return result, domain.ErrConflict
	}
	active, err := m.repo.ActiveVersion(ctx)
	if err != nil {
		return result, err
	}
	if domain.VersionID(active) != req.ExpectedActiveVersion {
		return result, domain.ErrConflict
	}
	candidate := d.Config
	if req.SourceVersion != 0 {
		raw, e := m.repo.VersionConfig(ctx, req.SourceVersion)
		if e != nil {
			return result, e
		}
		candidate, e = domain.DecodeConfig([]byte(raw))
		if e != nil {
			return result, e
		}
	}
	if !domain.FailoverSupported && candidate.HasFailover() {
		return result, domain.ErrFailoverUnsupported
	}
	if len(candidate.Channels) > 0 {
		activeRaw, err := m.repo.VersionConfig(ctx, domain.VersionID(active))
		if err != nil {
			return result, err
		}
		activeConfig, err := domain.DecodeConfig([]byte(activeRaw))
		if err != nil {
			return result, err
		}
		domain.AssignRouteIdentities(&candidate, activeConfig, domain.VersionID(active))
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return result, err
	}
	s, err := m.prepare(string(raw))
	if err != nil {
		return result, err
	}
	m.gate.Lock()
	defer m.gate.Unlock()
	result, err = m.repo.PublishConfig(ctx, req, s.config, m.maxSeconds)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.used -= s.size
		// A failed commit can have an unknown outcome. Reload the authoritative pointer.
		m.dropActiveLocked()
		return result, err
	}
	m.dropActiveLocked()
	s.version = result.VersionID
	if e := m.entries[s.version]; e != nil {
		e.refs++
		m.used -= s.size
	} else {
		m.entries[s.version] = &entry{snapshot: s, refs: 1}
	}
	m.active = s.version
	return result, nil
}

// InUseVersions excludes the manager's own active-cache pin.
func (m *Manager) InUseVersions() []domain.VersionID {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := []domain.VersionID{}
	for id, e := range m.entries {
		baseline := 0
		if id == m.active {
			baseline = 1
		}
		if e.refs > baseline {
			ids = append(ids, id)
		}
	}
	return ids
}

// CachedVersion is a display-only local pointer; it never authorizes traffic.
func (m *Manager) CachedVersion() domain.VersionID { m.mu.Lock(); defer m.mu.Unlock(); return m.active }
