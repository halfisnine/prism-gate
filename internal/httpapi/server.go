package httpapi

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/gateway"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/halfisnine/prism-gate/internal/requestlog"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"github.com/halfisnine/prism-gate/internal/store"
)

type Server struct {
	logs            *requestlog.Logger
	snapshots       *snapshot.Manager
	engine          *gateway.Engine
	states          *keystate.Service
	managementSlots chan struct{}
	config          bootstrap.Config
	repo            store.Repository
	auth            credentials
	started         time.Time
	draining        atomic.Bool
	assets          fs.FS
	version         string
	sample          atomic.Pointer[resourceSample]
}
type resourceSample struct {
	Heap       uint64
	Goroutines int
	At         string
}

func New(c bootstrap.Config, repo store.Repository, assets fs.FS, version string) *Server {
	s := &Server{managementSlots: make(chan struct{}, 2), states: keystate.New(repo), snapshots: snapshot.New(repo, c.Limits.SnapshotBytes, int(c.Limits.MaxRequestDuration.Seconds())), config: c, repo: repo, auth: newCredentials(c), started: time.Now(), assets: assets, version: version}
	s.engine = gateway.New(c, s.snapshots, s.states, repo)
	s.logs = requestlog.New(repo, c.Limits.LogsDatabaseBytes)
	s.engine.Observe, s.engine.ObserveAttempt = s.logs.Request, s.logs.Attempt
	s.sampleResources()
	return s
}
func (s *Server) sampleResources() {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s.sample.Store(&resourceSample{mem.HeapAlloc, runtime.NumGoroutine(), time.Now().UTC().Format(time.RFC3339Nano)})
}
func (s *Server) RunSampler(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sampleResources()
			if !s.states.Healthy() {
				reconcile, cancel := context.WithTimeout(ctx, 3*time.Second)
				_ = s.states.Reconcile(reconcile)
				cancel()
			}
		}
	}
}
func (s *Server) Drain() { s.draining.Store(true) }
func (s *Server) Close() {
	s.engine.Close()
	ctx, cancel := context.WithTimeout(context.Background(), s.config.Shutdown.LogFlushTimeout)
	defer cancel()
	s.logs.Close(ctx)
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if !s.draining.Load() && s.engine.Ready(r.Context()) {
			writeJSON(w, 200, map[string]string{"status": "ready"})
			return
		}
		writeJSON(w, 503, map[string]string{"status": "not_ready"})
	})
	mux.HandleFunc("/api/admin/", s.admin)
	mux.HandleFunc("GET /api/pricing", s.pricing)
	mux.HandleFunc("GET /v1/models", s.models)
	mux.HandleFunc("GET /v1beta/models", s.models)
	for _, p := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages", "/v1/messages/", "/v1beta/models/", "/v1/files", "/v1/files/", "/v1/batches", "/v1/batches/"} {
		mux.HandleFunc(p, s.inference)
	}
	mux.HandleFunc("/admin/", s.static)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (r.URL.Path == "/" || r.URL.Path == "/admin") {
			http.Redirect(w, r, "/admin/", http.StatusTemporaryRedirect)
			return
		}
		writeError(w, 404, "not_found", "接口不存在。")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.RequestURI) > 8<<10 {
			s.protocolError(w, r, 414, "uri_too_long", "请求URL超过限制。")
			return
		}
		headerBytes := 0
		for name, values := range r.Header {
			for _, value := range values {
				headerBytes += len(name) + len(value) + 4
			}
		}
		if headerBytes > 32<<10 {
			s.protocolError(w, r, 431, "headers_too_large", "请求头超过限制。")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func data(w http.ResponseWriter, v any) { writeJSON(w, 200, map[string]any{"data": v}) }

func (s *Server) admin(w http.ResponseWriter, r *http.Request) {
	if !s.auth.authorized(r, true) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="PrismGate admin"`)
		writeError(w, 401, "unauthorized", "管理员凭证无效或缺失。")
		return
	}
	if s.draining.Load() {
		writeError(w, 503, "draining", "服务正在停止，请稍后重试。")
		return
	}
	if s.manageLogs(w, r) {
		return
	}
	if s.manageErrorRules(w, r) {
		return
	}
	if s.managePublication(w, r) {
		return
	}
	if s.manageModels(w, r) {
		return
	}
	if s.manageEntities(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		if r.Method == http.MethodPatch && r.URL.Path == "/api/admin/draft" {
			s.patchSettings(w, r)
			return
		}
		writeError(w, 501, "feature_not_implemented", "当前阶段尚未实现配置写入操作。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	switch r.URL.Path {
	case "/api/admin/audits":
		q, err := pageQuery(r, 20)
		if err != nil {
			writeError(w, 400, "invalid_pagination", "分页参数无效。")
			return
		}
		page, err := s.repo.Audits(ctx, q)
		if err != nil {
			s.managementError(w, err)
			return
		}
		data(w, page)
	case "/api/admin/session":
		data(w, map[string]any{"role": "admin", "upstream_slots": []string{"upstream-a", "upstream-b"}})
	case "/api/admin/draft":
		d, err := s.repo.Draft(ctx)
		if err != nil {
			s.storageError(w)
			return
		}
		data(w, d)
	case "/api/admin/releases":
		limit, before := 50, int64(0)
		query := r.URL.Query()
		if raw, ok := query["limit"]; ok {
			var err error
			if len(raw) != 1 {
				writeError(w, 400, "invalid_pagination", "分页参数无效。")
				return
			}
			limit, err = strconv.Atoi(raw[0])
			if err != nil || limit < 1 || limit > 100 {
				writeError(w, 400, "invalid_pagination", "每页数量必须为 1–100。")
				return
			}
		}
		if raw, ok := query["cursor"]; ok {
			var err error
			if len(raw) != 1 {
				writeError(w, 400, "invalid_pagination", "分页参数无效。")
				return
			}
			before, err = strconv.ParseInt(raw[0], 10, 64)
			if err != nil || before < 1 || strconv.FormatInt(before, 10) != raw[0] {
				writeError(w, 400, "invalid_pagination", "分页游标无效。")
				return
			}
		}
		versions, err := s.repo.Releases(ctx, before, limit)
		if err != nil {
			s.storageError(w)
			return
		}
		data(w, versions)
	case "/api/admin/runtime":
		version, err := s.repo.ActiveVersion(ctx)
		if err != nil {
			s.storageError(w)
			return
		}
		metrics := s.sample.Load()
		data(w, map[string]any{"version": s.version, "go_version": runtime.Version(), "mode": "standalone", "database": "sqlite", "database_tls": false, "uptime_seconds": int64(time.Since(s.started).Seconds()), "heap_alloc_bytes": metrics.Heap, "goroutines": metrics.Goroutines, "active_version_id": version, "sampled_at": metrics.At, "admin_ready": true, "inference_ready": !s.draining.Load() && s.engine.Ready(ctx), "max_request_duration_seconds": int64(s.config.Limits.MaxRequestDuration.Seconds()), "capabilities": map[string]bool{"admin_read": true, "config_write": true, "inference": true, "request_logs": true, "cluster": false}})
	default:
		writeError(w, 404, "not_found", "接口不存在。")
	}
}
func (s *Server) storageError(w http.ResponseWriter) {
	writeError(w, 503, "storage_unavailable", "无法读取持久数据，请稍后重试。")
}
func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	if !s.auth.authorized(r, false) {
		s.protocolError(w, r, 401, "unauthorized", "上游凭证无效或缺失。")
		return
	}
	if s.draining.Load() {
		s.protocolError(w, r, 503, "draining", "服务正在停止。")
		return
	}
	if _, err := s.repo.ActiveVersion(r.Context()); err != nil {
		s.protocolError(w, r, 503, "storage_unavailable", "无法读取已发布配置。")
		return
	}
	if r.URL.Path == "/v1beta/models" {
		writeJSON(w, 200, map[string]any{"models": []any{}})
		return
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": []any{}})
}
func (s *Server) pricing(w http.ResponseWriter, r *http.Request) {
	if s.draining.Load() {
		writeError(w, 503, "draining", "服务正在停止。")
		return
	}
	version, err := s.repo.ActiveVersion(r.Context())
	if err != nil {
		s.storageError(w)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": []any{}, "group_ratio": map[string]int{"default": 1}, "config_version": version})
}
func (s *Server) inference(w http.ResponseWriter, r *http.Request) {
	if !s.auth.authorized(r, false) {
		s.protocolError(w, r, 401, "unauthorized", "上游凭证无效或缺失。")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/messages/") || strings.HasPrefix(r.URL.Path, "/v1/files") || strings.HasPrefix(r.URL.Path, "/v1/batches") || strings.HasSuffix(r.URL.Path, ":countTokens") {
		s.protocolError(w, r, 501, "feature_not_implemented", "此辅助接口或协议尚未实现。")
		return
	}
	if r.Method != http.MethodPost {
		s.protocolError(w, r, 405, "method_not_allowed", "该接口需要 POST 请求。")
		return
	}
	if r.URL.Path == "/v1/chat/completions" {
		s.engine.Inference(w, r, s.auth.upstreamSlot(r), domain.Chat)
		return
	}
	if r.URL.Path == "/v1/responses" {
		s.engine.Inference(w, r, s.auth.upstreamSlot(r), domain.Responses)
		return
	}
	if r.URL.Path == "/v1/messages" {
		s.engine.Inference(w, r, s.auth.upstreamSlot(r), domain.Messages)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1beta/models/") && (strings.HasSuffix(r.URL.Path, ":generateContent") || strings.HasSuffix(r.URL.Path, ":streamGenerateContent")) {
		s.engine.Inference(w, r, s.auth.upstreamSlot(r), domain.Gemini)
		return
	}
	s.protocolError(w, r, 501, "feature_not_implemented", "此辅助接口或协议尚未实现。")
}
func (s *Server) protocolError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if strings.HasPrefix(r.URL.Path, "/v1beta/") {
		name := "UNIMPLEMENTED"
		if status == 401 {
			name = "UNAUTHENTICATED"
		}
		if status == 503 {
			name = "UNAVAILABLE"
		}
		if status == 405 {
			name = "INVALID_ARGUMENT"
		}
		writeJSON(w, status, map[string]any{"error": map[string]any{"code": status, "status": name, "message": message}})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/messages") {
		kind := "api_error"
		if status == 401 {
			kind = "authentication_error"
		}
		writeJSON(w, status, map[string]any{"type": "error", "error": map[string]string{"type": kind, "message": message}})
		return
	}
	writeJSON(w, status, map[string]any{"error": map[string]any{"type": "server_error", "code": code, "message": message, "param": nil}})
}
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, 405, "method_not_allowed", "方法不支持。")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/admin/")
	if name == "" {
		name = "index.html"
	}
	if strings.HasPrefix(path.Base(name), ".") {
		http.NotFound(w, r)
		return
	}
	if _, err := fs.Stat(s.assets, name); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.StripPrefix("/admin/", http.FileServer(http.FS(s.assets))).ServeHTTP(w, r)
}
