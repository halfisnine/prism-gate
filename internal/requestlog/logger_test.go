package requestlog

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
	"testing"
	"time"
)

type fakeStorage struct {
	mu       sync.Mutex
	batches  []domain.LogBatch
	entered  chan struct{}
	release  chan struct{}
	fail     bool
	finished bool
}

func (s *fakeStorage) StartLogs(context.Context, int64) (domain.LogHealth, error) {
	return domain.LogHealth{}, nil
}
func (s *fakeStorage) FinishLogs(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finished = true
	return nil
}
func (s *fakeStorage) WriteLogBatch(ctx context.Context, b domain.LogBatch) error {
	if s.entered != nil {
		select {
		case s.entered <- struct{}{}:
		default:
		}
	}
	if s.release != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("database or disk is full")
	}
	s.batches = append(s.batches, b)
	return nil
}
func TestQueueSaturationIsNonblockingAndPrefersFailureMetadata(t *testing.T) {
	s := &fakeStorage{entered: make(chan struct{}, 1), release: make(chan struct{})}
	l := New(s, 1<<20)
	for i := 0; i < 64; i++ {
		l.Submit(domain.LogEvent{Request: &domain.LogRequest{Result: "success"}}, nil)
	}
	select {
	case <-s.entered:
	case <-time.After(time.Second):
		t.Fatal("64 did not wake writer")
	}
	started := time.Now()
	for i := 0; i < 256; i++ {
		l.Submit(domain.LogEvent{Request: &domain.LogRequest{Result: "success"}}, nil)
	}
	for i := 0; i < 17; i++ {
		snap := NewBuilder("x", "req", 1, "attempt").Finish()
		l.Submit(domain.LogEvent{Attempt: &domain.LogAttempt{Category: "quota_insufficient"}}, &snap)
	}
	if time.Since(started) > time.Second {
		t.Fatal("submission blocked on storage")
	}
	h := l.Health()
	if h.MetadataQueued != 256 || h.SnapshotsQueued != 16 || h.DroppedMetadata != 17 || h.DroppedSnapshots != 1 {
		t.Fatal(h)
	}
	l.mu.Lock()
	failures := 0
	for _, e := range l.events {
		if failed(e) {
			failures++
		}
	}
	l.mu.Unlock()
	if failures != 17 {
		t.Fatal(failures)
	}
	close(s.release)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	l.Close(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.batches {
		if len(b.Events) > 64 {
			t.Fatal("unbounded batch")
		}
	}
	if !s.finished {
		t.Fatal("did not finish")
	}
}
func TestTimerFlushAndStorageFailureGap(t *testing.T) {
	s := &fakeStorage{entered: make(chan struct{}, 2), fail: true}
	l := New(s, 1<<20)
	l.Submit(domain.LogEvent{Request: &domain.LogRequest{Result: "error"}}, nil)
	select {
	case <-s.entered:
	case <-time.After(time.Second):
		t.Fatal("250ms timer did not flush")
	}
	deadline := time.Now().Add(time.Second)
	for l.Health().StorageFailures == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	h := l.Health()
	if h.StorageFailures != 1 || h.DroppedMetadata != 1 || h.LastErrorAt == "" {
		t.Fatal(h)
	}
	s.mu.Lock()
	s.fail = false
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	l.Close(ctx)
}

type cleanupStorage struct {
	fakeStorage
	calls       int
	remaining   int
	failCleanup bool
}

func (s *cleanupStorage) CleanupLogs(ctx context.Context, _ time.Time) (int, error) {
	s.calls++
	if _, ok := ctx.Deadline(); !ok {
		panic("cleanup deadline missing")
	}
	if s.failCleanup {
		return 0, errors.New("busy")
	}
	n := s.remaining
	if n > 200 {
		n = 200
	}
	s.remaining -= n
	return n, nil
}
func TestCleanupBoundedAndRequestsContinuation(t *testing.T) {
	s := &cleanupStorage{remaining: 1001}
	l := &Logger{storage: s}
	if !l.maintain(context.Background()) || s.calls != 4 || s.remaining != 201 {
		t.Fatal("unbounded or lost backlog", s.calls, s.remaining)
	}
	if l.maintain(context.Background()) || s.calls != 6 || s.remaining != 0 {
		t.Fatal("backlog not drained", s.calls, s.remaining)
	}
	s.failCleanup = true
	if !l.maintain(context.Background()) || l.Health().CleanupFailures != 1 {
		t.Fatal("cleanup failure not visible or retry lost")
	}
}
