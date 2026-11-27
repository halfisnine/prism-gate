package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
)

type statusSpy struct {
	store.Repository
	probes, disks, beats, cleanups atomic.Int64
}

func (s *statusSpy) ClusterStatus(ctx context.Context) (store.ClusterStatus, error) {
	s.probes.Add(1)
	return s.Repository.ClusterStatus(ctx)
}
func (s *statusSpy) RuntimeVersion(ctx context.Context) (int64, error) {
	s.probes.Add(1)
	return s.Repository.RuntimeVersion(ctx)
}
func (s *statusSpy) StorageBytes(ctx context.Context) (int64, error) {
	s.disks.Add(1)
	return 0, errors.New("injected busy disk sample")
}
func (s *statusSpy) Heartbeat(ctx context.Context, n domain.NodeStatus) ([]domain.NodeStatus, error) {
	s.beats.Add(1)
	return nil, errors.New("must not heartbeat standalone")
}
func (s *statusSpy) CleanupAudits(ctx context.Context, now time.Time) (int64, error) {
	s.cleanups.Add(1)
	return s.Repository.CleanupAudits(ctx, now)
}

func TestRuntimeRefreshIsCacheOnlyAndStaleIsUnknown(t *testing.T) {
	s, _ := fixture(t)
	defer s.Close()
	spy := &statusSpy{Repository: s.repo}
	s.repo = spy
	for range 100 {
		w := httptest.NewRecorder()
		s.runtimeStatus(w, httptest.NewRequest("GET", "/api/admin/runtime", nil))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	if spy.probes.Load() != 0 || spy.disks.Load() != 0 || spy.beats.Load() != 0 {
		t.Fatal("manual refresh performed database work")
	}
	prior := *s.sample.Load()
	prior.Operations.DiskSampledAt = time.Now().Add(-61 * time.Second).Format(time.RFC3339Nano)
	s.sample.Store(&prior)
	s.sampleResources(context.Background())
	s.sampleResources(context.Background())
	if spy.probes.Load() != 4 || spy.disks.Load() != 2 || spy.beats.Load() != 0 {
		t.Fatal("sampling or standalone heartbeat", spy.probes.Load(), spy.disks.Load(), spy.beats.Load())
	}
	v := *s.sample.Load()
	v.sampled = time.Now().Add(-66 * time.Second)
	v.Operations.DiskSampledAt = time.Now().Add(-126 * time.Second).Format(time.RFC3339Nano)
	v.Operations.DiskKnown = true
	v.Operations.NodesKnown = true
	s.sample.Store(&v)
	w := httptest.NewRecorder()
	s.runtimeStatus(w, httptest.NewRequest("GET", "/api/admin/runtime", nil))
	var body struct {
		Data struct {
			Ready      bool                    `json:"inference_ready"`
			Operations domain.OperationsStatus `json:"operations"`
		}
	}
	if e := json.Unmarshal(w.Body.Bytes(), &body); e != nil {
		t.Fatal(e)
	}
	o := body.Data.Operations
	if !o.SampleStale || o.DiskKnown || o.NodesKnown || o.RSSBytes != nil || o.CPUPercent != nil || body.Data.Ready {
		t.Fatal("stale resource treated as known", o)
	}
}
func TestOnlyOneSamplerRunsAndCloseCancels(t *testing.T) {
	s, _ := fixture(t)
	spy := &statusSpy{Repository: s.repo}
	s.repo = spy
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); s.RunSampler(ctx) }()
	}
	deadline := time.Now().Add(time.Second)
	for spy.cleanups.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("sampler shutdown blocked")
	}
	wg.Wait()
	if spy.cleanups.Load() != 1 {
		t.Fatal("duplicate maintenance tasks", spy.cleanups.Load())
	}
}
