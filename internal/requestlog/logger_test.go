package requestlog

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
	"testing"
	"time"
)

func TestDiagnosticResponseQueueBudgetKeepsMetadata(t *testing.T) {
	l := &Logger{stop: make(chan struct{}), diagnosticBytes: 16 << 20}
	l.SubmitDiagnostic(domain.Diagnostic{RequestID: "queue-test", Response: &domain.DiagnosticBody{State: "pending", Data: []byte("full")}, ResponsePreview: &domain.DiagnosticPreview{State: "pending", Data: []byte("preview")}})
	if len(l.diagnostics) != 1 || l.diagnostics[0].Response.State != "queue_budget" || l.diagnostics[0].ResponsePreview.State != "queue_budget" || l.health.DroppedDiagnostics != 0 {
		t.Fatal(l.diagnostics, l.health)
	}
}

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

// Diagnostic storage failures must not roll back the independently persisted request summaries.
type diagnosticFailStorage struct{ fakeStorage }

func (s *diagnosticFailStorage) StartDiagnostics(context.Context, int64, int64) error { return nil }
func (s *diagnosticFailStorage) WriteDiagnostics(context.Context, []domain.Diagnostic) error {
	return errors.New("diagnostic disk full")
}
func TestDiagnosticFailureKeepsOrdinaryRequestLog(t *testing.T) {
	s := &diagnosticFailStorage{}
	l := New(s, 1<<20)
	l.SubmitDiagnostic(domain.Diagnostic{RequestID: "request", Layer: "prism_gate"})
	l.Submit(domain.LogEvent{Request: &domain.LogRequest{ID: "request", Result: "canceled"}}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	l.Close(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, b := range s.batches {
		for _, e := range b.Events {
			if e.Request != nil && e.Request.ID == "request" {
				found = true
			}
		}
	}
	if !found || l.Health().DiagnosticFailures != 1 || l.Health().DroppedDiagnostics != 1 {
		t.Fatal("request log lost or diagnostic loss hidden", found, l.Health())
	}
}

type diagnosticCleanupStorage struct {
	fakeStorage
	calls int
}

func (s *diagnosticCleanupStorage) CleanupLogs(context.Context, time.Time) (int, error) {
	return 0, nil
}
func (s *diagnosticCleanupStorage) CleanupDiagnostics(context.Context, time.Time) (int, error) {
	s.calls++
	return 200, nil
}
func TestDiagnosticBacklogRequestsBoundedCatchup(t *testing.T) {
	s := &diagnosticCleanupStorage{}
	l := &Logger{storage: s}
	if !l.maintain(context.Background()) || s.calls != 4 {
		t.Fatal("diagnostic backlog did not schedule catchup", s.calls)
	}
}
