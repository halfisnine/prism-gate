package snapshot

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
	"testing"
	"time"
)

type memoryRepo struct {
	mu                             sync.Mutex
	active                         int64
	versions                       map[domain.VersionID]string
	draft                          domain.Draft
	loads                          int
	entered, release               chan struct{}
	unknown                        bool
	publishEntered, publishRelease chan struct{}
}

func memorySetup() *memoryRepo {
	c := domain.EmptyConfig()
	raw, _ := json.Marshal(c)
	return &memoryRepo{active: 1, versions: map[domain.VersionID]string{1: string(raw)}, draft: domain.Draft{Revision: 1, BaseVersionID: 1, Config: c}}
}

func TestDraftSnapshotBudgetAndImmutability(t *testing.T) {
	r := memorySetup()
	size := Estimate(r.versions[1])
	m := New(r, size, 3600)
	h, err := m.AcquireDraft(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if h.Snapshot.Version() != 0 {
		t.Fatal("draft pretends to be published")
	}
	if _, err = m.AcquireDraft(context.Background(), 1); !errors.Is(err, ErrBudget) {
		t.Fatal("draft bypasses budget", err)
	}
	if _, err = m.AcquireDraft(context.Background(), 2); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	h.Release()
	h.Release()
	if used, entries := m.Stats(); used != 0 || entries != 0 {
		t.Fatal("draft snapshot leak", used, entries)
	}
	active, err := m.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer active.Release()
	if active.Snapshot.Version() != 1 {
		t.Fatal("draft changed active snapshot")
	}
}
func (r *memoryRepo) ActiveVersion(ctx context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active, nil
}
func (r *memoryRepo) VersionConfig(ctx context.Context, id domain.VersionID) (string, error) {
	r.mu.Lock()
	r.loads++
	raw, ok := r.versions[id]
	entered, release := r.entered, r.release
	r.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if !ok {
		return "", domain.ErrNotFound
	}
	return raw, nil
}
func (r *memoryRepo) Draft(ctx context.Context) (domain.Draft, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.draft, nil
}
func (r *memoryRepo) PublishConfig(ctx context.Context, req domain.PublishRequest, c domain.BusinessConfig, max int) (domain.PublicationResult, error) {
	r.mu.Lock()
	if r.draft.Revision != req.ExpectedDraftRevision || domain.VersionID(r.active) != req.ExpectedActiveVersion {
		r.mu.Unlock()
		return domain.PublicationResult{}, domain.ErrConflict
	}
	r.active++
	raw, _ := json.Marshal(c)
	r.versions[domain.VersionID(r.active)] = string(raw)
	r.draft = domain.Draft{Revision: r.draft.Revision + 1, BaseVersionID: domain.VersionID(r.active), Config: c}
	result := domain.PublicationResult{VersionID: domain.VersionID(r.active), Draft: r.draft}
	entered, release, unknown := r.publishEntered, r.publishRelease, r.unknown
	r.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return domain.PublicationResult{}, ctx.Err()
		}
	}
	if unknown {
		return domain.PublicationResult{}, context.DeadlineExceeded
	}
	return result, nil
}
func TestSnapshotBudgetPinsAndImmutablePublication(t *testing.T) {
	ctx := context.Background()
	repo := memorySetup()
	size := Estimate(repo.versions[1])
	m := New(repo, size*2, 3600)
	old, err := m.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	repo.draft.Config.Settings.Timeouts.Total = 901
	result, err := m.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1})
	if err != nil || result.VersionID != 2 {
		t.Fatal(result, err)
	}
	copy, _ := old.Snapshot.ConfigCopy()
	if copy.Settings.Timeouts.Total != 900 {
		t.Fatal("old snapshot changed")
	}
	copy.Settings.Timeouts.Total = 42
	again, _ := old.Snapshot.ConfigCopy()
	if again.Settings.Timeouts.Total != 900 {
		t.Fatal("public copy mutated snapshot")
	}
	next, err := m.AcquireActive(ctx)
	if err != nil || next.Snapshot.Version() != 2 {
		t.Fatal(err)
	}
	current, _ := next.Snapshot.ConfigCopy()
	if current.Settings.Timeouts.Total != 901 {
		t.Fatal(current)
	}
	repo.draft.Config.Settings.Timeouts.Total = 902
	if _, err = m.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: 2, ExpectedActiveVersion: 2}); !errors.Is(err, ErrBudget) {
		t.Fatal("budget allowed third pinned snapshot", err)
	}
	if repo.active != 2 {
		t.Fatal("budget failure published")
	}
	old.Release()
	old.Release()
	result, err = m.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: 2, ExpectedActiveVersion: 2})
	if err != nil || result.VersionID != 3 {
		t.Fatal(result, err)
	}
	next.Release()
	used, count := m.Stats()
	if count != 1 || used > size*2 {
		t.Fatal(used, count)
	}
}
func TestConcurrentVersionLoadSingleFlightAndCancellation(t *testing.T) {
	repo := memorySetup()
	repo.entered = make(chan struct{}, 1)
	repo.release = make(chan struct{})
	m := New(repo, 16<<20, 3600)
	const n = 24
	results := make(chan *Handle, n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() { h, err := m.AcquireVersion(context.Background(), 1); results <- h; errs <- err }()
	}
	<-repo.entered
	deadline := time.Now().Add(time.Second)
	for {
		m.mu.Lock()
		waiting := m.flights[1].waiters
		m.mu.Unlock()
		if waiting == n {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("concurrent readers did not join")
		}
		time.Sleep(time.Millisecond)
	}
	close(repo.release)
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		h := <-results
		if h == nil {
			t.Fatal("nil handle")
		}
		h.Release()
	}
	if repo.loads != 1 {
		t.Fatal("duplicate concurrent version load", repo.loads)
	}
	used, count := m.Stats()
	if used != 0 || count != 0 {
		t.Fatal("released snapshot retained", used, count)
	}
	repo.entered = make(chan struct{}, 1)
	repo.release = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := m.AcquireVersion(ctx, 1); done <- err }()
	<-repo.entered
	m.mu.Lock()
	canceledFlight := m.flights[1]
	m.mu.Unlock()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// Synchronize with loader cleanup instead of assuming canceled IO has finished.
	<-canceledFlight.done
	used, count = m.Stats()
	if used != 0 || count != 0 {
		t.Fatal("cancel leaked reservation", used, count)
	}
}
func TestUnknownPublishCommitReloadsAuthority(t *testing.T) {
	ctx := context.Background()
	repo := memorySetup()
	m := New(repo, 16<<20, 3600)
	old, err := m.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Release()
	repo.draft.Config.Settings.Timeouts.Total = 901
	repo.unknown = true
	if _, err = m.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1}); err == nil {
		t.Fatal("unknown commit reported success")
	}
	next, err := m.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Release()
	if next.Snapshot.Version() != 2 {
		t.Fatal("used old active pointer after unknown commit")
	}
	c, _ := next.Snapshot.ConfigCopy()
	if c.Settings.Timeouts.Total != 901 {
		t.Fatal(c)
	}
}

func TestPublishOverlappingVersionLoadKeepsSingleEntry(t *testing.T) {
	ctx := context.Background()
	repo := memorySetup()
	// Model a committed version visible to a loader before Publish installs its cache.
	repo.versions[2] = repo.versions[1]
	repo.entered = make(chan struct{}, 1)
	repo.release = make(chan struct{})
	m := New(repo, Estimate(repo.versions[1]), 3600)
	result := make(chan *Handle, 1)
	errs := make(chan error, 1)
	go func() { h, err := m.AcquireVersion(ctx, 2); result <- h; errs <- err }()
	<-repo.entered
	if _, err := m.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1}); err != nil {
		t.Fatal(err)
	}
	active, err := m.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	close(repo.release)
	h := <-result
	if err = <-errs; err != nil {
		t.Fatal(err)
	}
	if h.Snapshot != active.Snapshot {
		t.Fatal("loader replaced published entry")
	}
	h.Release()
	active.Release()
	used, count := m.Stats()
	if used != Estimate(repo.versions[2]) || count != 1 {
		t.Fatal("duplicate reservation", used, count)
	}
}

func TestOverlappingUnknownCommitCannotInstallStaleActive(t *testing.T) {
	ctx := context.Background()
	repo := memorySetup()
	repo.entered = make(chan struct{}, 1)
	repo.release = make(chan struct{})
	repo.unknown = true
	m := New(repo, 16<<20, 3600)
	result := make(chan *Handle, 1)
	errs := make(chan error, 1)
	go func() { h, err := m.AcquireActive(ctx); result <- h; errs <- err }()
	<-repo.entered
	if _, err := m.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1}); err == nil {
		t.Fatal("unknown commit returned success")
	}
	close(repo.release)
	h := <-result
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	if h.Snapshot.Version() != 2 {
		t.Fatal("stale loader restored pre-commit active pointer")
	}
	used, count := m.Stats()
	if used != Estimate(repo.versions[2]) || count != 1 {
		t.Fatal("stale snapshot leaked", used, count)
	}
}

func TestSharedLoadSurvivesFirstWaiterCancellation(t *testing.T) {
	repo := memorySetup()
	repo.entered = make(chan struct{}, 1)
	repo.release = make(chan struct{})
	m := New(repo, 16<<20, 3600)
	first, cancel := context.WithCancel(context.Background())
	firstErr := make(chan error, 1)
	go func() {
		h, err := m.AcquireVersion(first, 1)
		if h != nil {
			h.Release()
		}
		firstErr <- err
	}()
	<-repo.entered
	second := make(chan *Handle, 1)
	secondErr := make(chan error, 1)
	go func() { h, err := m.AcquireVersion(context.Background(), 1); second <- h; secondErr <- err }()
	deadline := time.Now().Add(time.Second)
	for {
		m.mu.Lock()
		n := m.flights[1].waiters
		m.mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second waiter not joined")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-firstErr; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(repo.release)
	h := <-second
	if err := <-secondErr; err != nil || h == nil {
		t.Fatal("valid waiter canceled", err)
	}
	h.Release()
	used, count := m.Stats()
	if used != 0 || count != 0 {
		t.Fatal("shared load leaked", used, count)
	}
	if repo.loads != 1 {
		t.Fatal("shared load duplicated", repo.loads)
	}
}
func TestActiveConflictPrecedesInvalidCandidateAndBudget(t *testing.T) {
	repo := memorySetup()
	repo.draft.Config.Settings.Timeouts.Total = 0
	for _, budget := range []int64{0, 16 << 20} {
		m := New(repo, budget, 3600)
		_, err := m.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 2})
		if !errors.Is(err, domain.ErrConflict) {
			t.Fatal("active conflict masked", budget, err)
		}
		if repo.active != 1 {
			t.Fatal("conflict published")
		}
	}
}

func TestCommittedPublicationReservationSharedBeforeInstallation(t *testing.T) {
	repo := memorySetup()
	repo.publishEntered = make(chan struct{}, 1)
	repo.publishRelease = make(chan struct{})
	repo.entered = make(chan struct{}, 1)
	m := New(repo, Estimate(repo.versions[1]), 3600)
	published := make(chan error, 1)
	go func() {
		_, err := m.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1})
		published <- err
	}()
	<-repo.publishEntered // Authority has committed v2; Publish still owns its reservation.
	loaded := make(chan *Handle, 1)
	loadErr := make(chan error, 1)
	go func() { h, err := m.AcquireVersion(context.Background(), 2); loaded <- h; loadErr <- err }()
	<-repo.entered // The loader read committed v2 while no cache entry exists.
	// It must cross the publication barrier, never attempt a second reservation.
	select {
	case err := <-loadErr:
		t.Fatalf("loader escaped committed publication barrier: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(repo.publishRelease)
	if err := <-published; err != nil {
		t.Fatal(err)
	}
	h := <-loaded
	if err := <-loadErr; err != nil || h == nil {
		t.Fatal("same-version reservation was not shared", err)
	}
	active, err := m.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.Snapshot != active.Snapshot {
		t.Fatal("duplicate compiled snapshot")
	}
	h.Release()
	active.Release()
	used, count := m.Stats()
	if used != Estimate(repo.versions[1]) || count != 1 {
		t.Fatal("reservation leak", used, count)
	}
}

func TestActiveAcquireDeadlineDuringCommittedPublication(t *testing.T) {
	repo := memorySetup()
	repo.publishEntered = make(chan struct{}, 1)
	repo.publishRelease = make(chan struct{})
	m := New(repo, 16<<20, 3600)
	published := make(chan error, 1)
	go func() {
		_, err := m.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1})
		published <- err
	}()
	<-repo.publishEntered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	h, err := m.AcquireActive(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || h != nil || time.Since(started) > time.Second {
		t.Fatal("snapshot gate ignored inference deadline", h, err)
	}
	close(repo.publishRelease)
	if err = <-published; err != nil {
		t.Fatal(err)
	}
	current, err := m.AcquireActive(context.Background())
	if err != nil || current.Snapshot.Version() != 2 {
		t.Fatal(err)
	}
	current.Release()
}
