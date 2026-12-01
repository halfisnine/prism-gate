package httpapi

import (
	"context"
	"net/http"
	"runtime"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
)

type resourceSample struct {
	Heap       uint64
	Goroutines int
	At         string
	Status     store.ClusterStatus
	Version    int64
	Ready      bool
	Operations domain.OperationsStatus
	cpu        time.Duration
	sampled    time.Time
}

func (s *Server) sampleResources(parent context.Context) {
	now := time.Now()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	value := &resourceSample{Heap: mem.HeapAlloc, Goroutines: runtime.NumGoroutine(), At: now.UTC().Format(time.RFC3339Nano), sampled: now}
	value.Operations.RSSBytes, value.cpu = processUsage()
	old := s.sample.Load()
	if old != nil {
		if delta := value.cpu - old.cpu; delta >= 0 && now.After(old.sampled) {
			v := float64(delta) / float64(now.Sub(old.sampled)) * 100
			value.Operations.CPUPercent = &v
		}
		value.Operations.LogBytes = old.Operations.LogBytes
		value.Operations.DiskKnown = old.Operations.DiskKnown
		value.Operations.DiskSampledAt = old.Operations.DiskSampledAt
		value.Operations.LastMaintenanceAt = old.Operations.LastMaintenanceAt
		value.Operations.MaintenanceOK = old.Operations.MaintenanceOK
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var statusErr error
	value.Status, statusErr = s.repo.ClusterStatus(ctx)
	value.Operations.ClusterKnown = statusErr == nil
	value.Version, _ = s.repo.RuntimeVersion(ctx)
	value.Ready = !s.draining.Load() && s.engine.Ready(ctx)
	diskAt, _ := time.Parse(time.RFC3339Nano, value.Operations.DiskSampledAt)
	if old == nil || now.Sub(diskAt) >= 60*time.Second {
		value.Operations.DiskKnown = false
		if n, err := s.repo.StorageBytes(ctx); err == nil {
			value.Operations.LogBytes = &n
			value.Operations.DiskKnown = true
			value.Operations.DiskSampledAt = now.UTC().Format(time.RFC3339Nano)
		}
	}
	if s.config.Storage.Driver == "postgres" {
		active, queued, _, _ := s.engine.Usage()
		if nodes, err := s.repo.Heartbeat(ctx, domain.NodeStatus{HeapBytes: value.Heap, RSSBytes: value.Operations.RSSBytes, Active: active, Queued: queued}); err == nil {
			value.Operations.Nodes = nodes
			value.Operations.NodesKnown = true
			value.Operations.NodesSampledAt = now.UTC().Format(time.RFC3339Nano)
		}
	}
	s.sample.Store(value)
}
func (s *Server) maintainResources(ctx context.Context) {
	job, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, e1 := s.repo.CleanupAudits(job, time.Now())
	_, e2 := s.repo.CollectResources(store.WithImmediate(job, 0, nil), 0, s.snapshots.InUseVersions())
	if current := s.sample.Load(); current != nil {
		next := *current
		next.Operations.LastMaintenanceAt = time.Now().UTC().Format(time.RFC3339Nano)
		next.Operations.MaintenanceOK = e1 == nil && e2 == nil
		s.sample.Store(&next)
	}
}
func (s *Server) runtimeStatus(w http.ResponseWriter, r *http.Request) {
	cached := s.sample.Load()
	copySample := *cached
	metrics := &copySample
	metrics.Operations.SampleStale = time.Since(metrics.sampled) > 65*time.Second
	metrics.Operations.ConfigPool, metrics.Operations.LogPool = s.repo.PoolStats()
	metrics.Operations.Active, metrics.Operations.Queued, metrics.Operations.ParseBytes, metrics.Operations.TemporaryBytes = s.engine.Usage()
	metrics.Operations.SnapshotBytes, metrics.Operations.SnapshotVersions = s.snapshots.Stats()
	metrics.Operations.LogHealth = s.logs.Health()
	if metrics.Operations.SampleStale {
		metrics.Operations.CPUPercent = nil
		metrics.Operations.RSSBytes = nil
		metrics.Operations.NodesKnown = false
		metrics.Operations.ClusterKnown = false
	}
	if at, err := time.Parse(time.RFC3339Nano, metrics.Operations.DiskSampledAt); err != nil || time.Since(at) > 125*time.Second {
		metrics.Operations.DiskKnown = false
	}
	version := metrics.Version
	if local := int64(s.snapshots.CachedVersion()); local > version {
		version = local
	}
	data(w, map[string]any{"version": s.version, "go_version": runtime.Version(), "mode": map[bool]string{true: "cluster", false: "standalone"}[s.config.Storage.Driver == "postgres"], "database": s.config.Storage.Driver, "database_tls": s.repo.DatabaseTLS(), "cluster_status": metrics.Status, "uptime_seconds": int64(time.Since(s.started).Seconds()), "heap_alloc_bytes": metrics.Heap, "goroutines": metrics.Goroutines, "active_version_id": version, "sampled_at": metrics.At, "admin_ready": true, "inference_ready": !metrics.Operations.SampleStale && !s.draining.Load() && metrics.Ready, "max_request_duration_seconds": int64(s.config.Limits.MaxRequestDuration.Seconds()), "operations": metrics.Operations, "capabilities": map[string]bool{"admin_read": true, "config_write": true, "inference": true, "request_logs": true, "cluster": s.config.Storage.Driver == "postgres"}})
}
