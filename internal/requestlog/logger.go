package requestlog

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
	"time"
)

const MetadataCapacity = 256
const SnapshotCapacity = 16
const BatchSize = 64
const FlushInterval = 250 * time.Millisecond

type Storage interface {
	StartLogs(context.Context, int64) (domain.LogHealth, error)
	WriteLogBatch(context.Context, domain.LogBatch) error
	FinishLogs(context.Context) error
}
type Logger struct {
	inflightSnapshots int
	diagnostics       []domain.Diagnostic
	diagnosticBytes   int
	mu                sync.Mutex
	events            []domain.LogEvent
	snapshots         []domain.FailureSnapshot
	health            domain.LogHealth
	storage           Storage
	wake, stop, done  chan struct{}
	once              sync.Once
	cancel            context.CancelFunc
}

func New(storage Storage, limit int64, diagnosticLimits ...int64) *Logger {
	l := &Logger{storage: storage, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), events: make([]domain.LogEvent, 0, MetadataCapacity), snapshots: make([]domain.FailureSnapshot, 0, SnapshotCapacity)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	h, err := storage.StartLogs(ctx, limit)
	cancel()
	l.health = h
	if err != nil {
		l.health.StorageFailures++
		l.health.LastErrorAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	worker, cancelWorker := context.WithCancel(context.Background())
	l.cancel = cancelWorker
	if ds, ok := storage.(interface {
		StartDiagnostics(context.Context, int64, int64) error
	}); ok {
		summary, body := int64(128<<20), int64(512<<20)
		if len(diagnosticLimits) == 2 {
			summary, body = diagnosticLimits[0], diagnosticLimits[1]
		}
		initCtx, finish := context.WithTimeout(context.Background(), 3*time.Second)
		if ds.StartDiagnostics(initCtx, summary, body) != nil {
			l.health.DiagnosticFailures++
		}
		finish()
	}
	go l.run(worker)
	return l
}
func failed(e domain.LogEvent) bool {
	if e.Request != nil {
		return e.Request.Result != "success"
	}
	return e.Attempt != nil && e.Attempt.Category != "success"
}
func (l *Logger) Submit(e domain.LogEvent, snapshot *domain.FailureSnapshot) {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.stop:
		l.health.DroppedMetadata++
		return
	default:
	}
	if len(l.events) == MetadataCapacity {
		replace := -1
		if failed(e) {
			for i, old := range l.events {
				if !failed(old) {
					replace = i
					break
				}
			}
		}
		l.health.DroppedMetadata++
		if replace < 0 {
			if snapshot != nil {
				l.health.DroppedSnapshots++
			}
			return
		}
		copy(l.events[replace:], l.events[replace+1:])
		l.events = l.events[:len(l.events)-1]
	}
	state := "none"
	if snapshot != nil {
		if len(l.snapshots)+l.inflightSnapshots < SnapshotCapacity {
			l.snapshots = append(l.snapshots, *snapshot)
			state = "pending"
		} else {
			state = "snapshot_queue_full"
			l.health.DroppedSnapshots++
		}
	}
	if e.Request != nil {
		e.Request.CaptureState = state
	}
	if e.Attempt != nil {
		e.Attempt.CaptureState = state
	}
	l.events = append(l.events, e)
	if len(l.events) >= BatchSize {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}
func (l *Logger) Health() domain.LogHealth {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.health
	h.MetadataQueued = len(l.events)
	h.SnapshotsQueued = len(l.snapshots) + l.inflightSnapshots
	return h
}
func (l *Logger) flush(ctx context.Context) bool {
	l.mu.Lock()
	n := len(l.events)
	if n > BatchSize {
		n = BatchSize
	}
	if n == 0 && len(l.snapshots) == 0 && len(l.diagnostics) == 0 {
		l.mu.Unlock()
		return false
	}
	batch := domain.LogBatch{Events: append([]domain.LogEvent(nil), l.events[:n]...), Snapshots: l.snapshots, Health: l.health}
	copy(l.events, l.events[n:])
	clear(l.events[len(l.events)-n:])
	l.events = l.events[:len(l.events)-n]
	diagnostics := l.diagnostics
	l.diagnostics = nil
	l.diagnosticBytes = 0
	l.inflightSnapshots = len(l.snapshots)
	l.snapshots = make([]domain.FailureSnapshot, 0, SnapshotCapacity)
	l.mu.Unlock()
	write, cancel := context.WithTimeout(ctx, 2*time.Second)
	err := l.storage.WriteLogBatch(write, batch)
	cancel()
	l.mu.Lock()
	l.inflightSnapshots = 0
	l.mu.Unlock()
	if err != nil {
		l.mu.Lock()
		l.health.StorageFailures++
		l.health.DroppedMetadata += uint64(len(batch.Events))
		l.health.DroppedSnapshots += uint64(len(batch.Snapshots))
		l.health.LastErrorAt = time.Now().UTC().Format(time.RFC3339Nano)
		l.mu.Unlock()
	}
	if len(diagnostics) > 0 {
		if ds, ok := l.storage.(interface {
			WriteDiagnostics(context.Context, []domain.Diagnostic) error
		}); ok {
			job, done := context.WithTimeout(ctx, 5*time.Second)
			err := ds.WriteDiagnostics(job, diagnostics)
			done()
			if err != nil {
				l.mu.Lock()
				l.health.DiagnosticFailures++
				l.health.DroppedDiagnostics += uint64(len(diagnostics))
				l.mu.Unlock()
			}
		}
	}
	return true
}
func (l *Logger) maintain(ctx context.Context) bool {
	storage, ok := l.storage.(interface {
		CleanupLogs(context.Context, time.Time) (int, error)
	})
	if !ok {
		return false
	}
	job, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	diagnosticMore := false
	if ds, ok := l.storage.(interface {
		CleanupDiagnostics(context.Context, time.Time) (int, error)
	}); ok {
		for range 4 {
			n, e := ds.CleanupDiagnostics(job, time.Now())
			diagnosticMore = n == 200
			if e != nil {
				l.mu.Lock()
				l.health.DiagnosticFailures++
				l.mu.Unlock()
				break
			}
			if !diagnosticMore {
				break
			}
		}
	}
	var err error
	var n int
	for i := 0; i < 4; i++ {
		n, err = storage.CleanupLogs(job, time.Now())
		if err != nil || n < 200 {
			break
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.health.LastCleanupAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err != nil {
		l.health.CleanupFailures++
	}
	return err != nil || n == 200 || diagnosticMore
}
func (l *Logger) run(ctx context.Context) {
	defer close(l.done)
	delay := time.Hour
	if l.maintain(ctx) {
		delay = time.Minute
	}
	maintenance := time.NewTimer(delay)
	defer maintenance.Stop()
	ticker := time.NewTicker(FlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.stop:
			for l.flush(ctx) {
				if ctx.Err() != nil {
					return
				}
			}
			end, cancel := context.WithTimeout(ctx, 2*time.Second)
			if err := l.storage.WriteLogBatch(end, domain.LogBatch{Health: l.Health()}); err == nil {
				_ = l.storage.FinishLogs(end)
			}
			cancel()
			return
		case <-maintenance.C:
			delay = time.Hour
			if l.maintain(ctx) {
				delay = time.Minute
			}
			maintenance.Reset(delay)
		case <-ticker.C:
			l.flush(ctx)
		case <-l.wake:
			l.flush(ctx)
		}
	}
}
func (l *Logger) Close(ctx context.Context) {
	l.once.Do(func() { close(l.stop) })
	select {
	case <-l.done:
	case <-ctx.Done():
		l.cancel()
		<-l.done
	}
}

// Bodies have an independent compressed queue budget; a large snapshot never evicts a summary event.
func (l *Logger) SubmitDiagnostic(d domain.Diagnostic) {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.stop:
		l.health.DroppedDiagnostics++
		return
	default:
	}
	if len(l.diagnostics) >= 256 {
		l.health.DroppedDiagnostics++
		return
	}
	for _, b := range []*domain.DiagnosticBody{&d.Inbound, &d.Outbound, d.Response} {
		if b == nil {
			continue
		}
		if len(b.Data)+l.diagnosticBytes > 16<<20 {
			if b.State == "pending" {
				b.State = "queue_budget"
				l.health.DroppedDiagnosticBodies++
			}
			b.Data = nil
		} else {
			l.diagnosticBytes += len(b.Data)
		}
	}
	if p := d.ResponsePreview; p != nil {
		if len(p.Data)+l.diagnosticBytes > 16<<20 {
			p.Data = nil
			p.State = "queue_budget"
		} else {
			l.diagnosticBytes += len(p.Data)
		}
	}
	l.diagnostics = append(l.diagnostics, d)
}
