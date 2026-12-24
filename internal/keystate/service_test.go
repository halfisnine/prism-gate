package keystate

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
	"testing"
	"time"
)

type authority struct {
	missing          bool
	changeError      error
	mu               sync.Mutex
	state            domain.KeyState
	commitUnknown    bool
	readError        bool
	stale            *domain.KeyState
	entered, release chan struct{}
}

func (a *authority) ReadState(ctx context.Context, id string) (domain.KeyState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.missing {
		return domain.KeyState{}, domain.ErrNotFound
	}
	if a.readError {
		return domain.KeyState{}, errors.New("database down")
	}
	if a.stale != nil {
		return *a.stale, nil
	}
	return a.state, nil
}
func (a *authority) ChangeState(ctx context.Context, id string, rev domain.StateRevision, enabled bool, reason string, quota bool) (domain.KeyState, error) {
	if a.entered != nil {
		close(a.entered)
		select {
		case <-a.release:
		case <-ctx.Done():
			return domain.KeyState{}, ctx.Err()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.changeError != nil {
		return domain.KeyState{}, a.changeError
	}
	if a.missing {
		return domain.KeyState{}, domain.ErrNotFound
	}
	if a.state.Revision != rev || quota && !a.state.Enabled {
		return domain.KeyState{}, domain.ErrConflict
	}
	a.state.Revision++
	a.state.Enabled = enabled
	a.state.Reason = reason
	if a.commitUnknown {
		return domain.KeyState{}, context.DeadlineExceeded
	}
	return a.state, nil
}
func TestLateQuotaBarrierKeepsRecoveredRevision(t *testing.T) {
	ctx := context.Background()
	repo := &authority{state: domain.KeyState{KeyID: "key_a", Enabled: true, Revision: 1}}
	s := New(repo)
	first, _ := s.Read(ctx, "key_a")
	readDone := make(chan struct{})
	deliver := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(readDone)
		<-deliver
		_, err := s.Change(ctx, "key_a", first.Revision, false, "late quota", true)
		done <- err
	}()
	<-readDone
	if _, err := s.Change(ctx, "key_a", 1, false, "quota", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, "key_a", 2, true, "", false); err != nil {
		t.Fatal(err)
	}
	close(deliver)
	if err := <-done; !errors.Is(err, domain.ErrConflict) {
		t.Fatal(err)
	}
	cached, allowed := s.Cached("key_a")
	stored, _ := repo.ReadState(ctx, "key_a")
	if !allowed || !cached.Enabled || cached.Revision != 3 || stored != cached || !s.Healthy() {
		t.Fatal("late event overrode recovery", cached, stored)
	}
}
func TestConflictSyncMonotonicAndUnknownCommitRecovery(t *testing.T) {
	ctx := context.Background()
	repo := &authority{state: domain.KeyState{KeyID: "key_a", Enabled: true, Revision: 1}}
	s := New(repo)
	s.Read(ctx, "key_a")
	repo.state.Revision = 3
	repo.state.Enabled = true
	v, err := s.Change(ctx, "key_a", 1, false, "quota", true)
	if !errors.Is(err, domain.ErrConflict) || v.Revision != 3 || !v.Enabled {
		t.Fatal(v, err)
	}
	old := domain.KeyState{KeyID: "key_a", Revision: 2}
	repo.stale = &old
	if _, err = s.Read(ctx, "key_a"); !errors.Is(err, domain.ErrStateUncertain) || s.Healthy() {
		t.Fatal("stale authority read authorized")
	}
	cached, ok := s.Cached("key_a")
	if ok || cached.Revision != 3 {
		t.Fatal(cached, ok)
	}
	repo.stale = nil
	if err = s.Reconcile(ctx); err != nil || !s.Healthy() {
		t.Fatal(err)
	}
	repo.commitUnknown = true
	if _, err = s.Change(ctx, "key_a", 3, false, "quota", true); !errors.Is(err, domain.ErrStateUncertain) || s.Healthy() {
		t.Fatal("unknown commit not gated", err)
	}
	if _, ok = s.Cached("key_a"); ok {
		t.Fatal("uncertain cache allowed")
	}
	repo.readError = true
	if err = s.Reconcile(ctx); err == nil || s.Healthy() {
		t.Fatal("unavailable reconciliation cleared gate")
	}
	repo.readError = false
	repo.commitUnknown = false
	if err = s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	v, ok = s.Cached("key_a")
	if !ok || v.Enabled || v.Revision != 4 || !s.Healthy() {
		t.Fatal(v, ok)
	}
}
func TestLocalUpdateLockHonorsDeadline(t *testing.T) {
	repo := &authority{state: domain.KeyState{KeyID: "key_a", Enabled: true, Revision: 1}, entered: make(chan struct{}), release: make(chan struct{})}
	s := New(repo)
	done := make(chan struct{})
	go func() { s.Change(context.Background(), "key_a", 1, false, "manual", false); close(done) }()
	<-repo.entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := s.Read(ctx, "key_a")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	close(repo.release)
	<-done
}

func TestMissingAuthorityClearsUncertaintyAndRevokesCache(t *testing.T) {
	ctx := context.Background()
	repo := &authority{state: domain.KeyState{KeyID: "key_missing", Enabled: true, Revision: 1}}
	s := New(repo)
	s.Read(ctx, "key_missing")
	repo.changeError = context.DeadlineExceeded
	if _, err := s.Change(ctx, "key_missing", 1, false, "manual", false); !errors.Is(err, domain.ErrStateUncertain) || s.Healthy() {
		t.Fatal("timeout not gated", err)
	}
	repo.changeError = nil
	repo.missing = true
	if err := s.Reconcile(ctx); err != nil || !s.Healthy() {
		t.Fatal("confirmed missing key remained blocked", err)
	}
	if _, ok := s.Cached("key_missing"); ok {
		t.Fatal("missing key still authorized")
	}
	// A direct not-found mutation also removes an earlier uncertain entry.
	s.uncertainKey("key_unknown")
	if _, err := s.Change(ctx, "key_unknown", 1, true, "", false); !errors.Is(err, domain.ErrNotFound) || !s.Healthy() {
		t.Fatal("direct missing did not resolve", err)
	}
}

func (a *authority) SetKeyProtection(ctx context.Context, id string, rev domain.StateRevision, protect bool) (domain.KeyState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.changeError != nil {
		return domain.KeyState{}, a.changeError
	}
	if a.state.Revision != rev {
		return a.state, domain.ErrConflict
	}
	a.state.PreventAutoDisable = protect
	a.state.Revision++
	if a.commitUnknown {
		return domain.KeyState{}, context.DeadlineExceeded
	}
	return a.state, nil
}

func TestProtectionUncertainCommitRequiresReconciliation(t *testing.T) {
	r := &authority{state: domain.KeyState{KeyID: "key_a", Revision: 1, Enabled: true}, commitUnknown: true}
	s := New(r)
	s.Read(context.Background(), "key_a")
	if _, e := s.SetProtection(context.Background(), "key_a", 1, true); !errors.Is(e, domain.ErrStateUncertain) || s.Healthy() {
		t.Fatal(e)
	}
	if _, ok := s.Cached("key_a"); ok {
		t.Fatal("uncertain state selectable")
	}
	if e := s.Reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	state, ok := s.Cached("key_a")
	if !ok || !state.PreventAutoDisable {
		t.Fatal(state, ok)
	}
}
