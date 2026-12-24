package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
	"net/http"
	"strings"
	"time"
)

// enterLive exposes active configuration through the existing entity handlers.
// The context is server-owned; a JSON field cannot opt into activation.
func (s *Server) enterLive(w http.ResponseWriter, r *http.Request) (*http.Request, func(), bool) {
	if !strings.HasPrefix(r.URL.Path, "/api/admin/live/") {
		return r, func() {}, true
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/live/")
	if path == "draft/publish" || path == "draft/discard" || path == "releases/rollback" {
		writeError(w, 404, "not_found", "当前配置保存后直接生效，请使用配置变更记录恢复历史。")
		return r, func() {}, false
	}
	cloned := r.Clone(r.Context())
	u := *r.URL
	u.Path = "/api/admin/" + path
	cloned.URL = &u
	ctx := store.WithImmediate(r.Context(), int(s.config.Limits.MaxRequestDuration.Seconds()), nil)
	release := func() {}
	mutation := r.Method != "GET" && (path == "draft" || path == "channels" || path == "models" || path == "prices" || strings.HasPrefix(path, "prices/") || strings.HasPrefix(path, "channels/") || strings.HasPrefix(path, "models/") || strings.HasPrefix(path, "keys/") || path == "keys/import" || path == "history/restore")
	for _, suffix := range []string{"/probe", "/discover-models", "/test-config", "/state", "/candidate", "/pricing-fetch", "/test", "/pricing-source/headers", "/pricing-snapshots", "/quality-snapshots", "/auto-disable-protection"} {
		if strings.HasSuffix(path, suffix) {
			mutation = false
		}
	}
	if strings.HasSuffix(path, "/preview") {
		mutation = false
	}
	if mutation {
		bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
		prepare, done, err := s.snapshots.BeginEdit(bounded)
		if err != nil {
			cancel()
			s.managementError(w, err)
			return r, release, false
		}
		release = func() { done(); cancel() }
		ctx = store.WithImmediate(bounded, int(s.config.Limits.MaxRequestDuration.Seconds()), prepare)
	}
	return cloned.WithContext(ctx), release, true
}
func (s *Server) manageLiveHistory(w http.ResponseWriter, r *http.Request) bool {
	if !store.Immediate(r.Context()) {
		return false
	}
	if r.URL.Path == "/api/admin/history/pending" && r.Method == "GET" {
		d, err := s.repo.Draft(store.WithLegacy(r.Context()))
		if err != nil {
			s.managementError(w, err)
			return true
		}
		raw, err := s.repo.VersionConfig(r.Context(), d.BaseVersionID)
		if err != nil {
			s.managementError(w, err)
			return true
		}
		base, err := domain.DecodeConfig([]byte(raw))
		if err != nil {
			s.managementError(w, err)
			return true
		}
		data(w, map[string]any{"draft": d, "changes": domain.SemanticChanges(base, d.Config)})
		return true
	}
	if r.URL.Path != "/api/admin/history/restore" {
		return false
	}
	if r.Method != "POST" {
		writeError(w, 404, "not_found", "接口不存在。")
		return true
	}
	var req struct {
		ExpectedVersion domain.DraftRevision `json:"expected_version"`
		SourceVersion   domain.VersionID     `json:"source_version"`
	}
	if !readManagementJSON(w, r, &req) {
		return true
	}
	repo, ok := s.repo.(interface {
		RestoreImmediate(context.Context, domain.DraftRevision, domain.VersionID) (domain.Draft, error)
	})
	if !ok {
		s.storageError(w)
		return true
	}
	if req.SourceVersion < 1 {
		s.managementError(w, domain.Invalid("source_version", "invalid"))
		return true
	}
	result, err := repo.RestoreImmediate(r.Context(), req.ExpectedVersion, req.SourceVersion)
	if err != nil {
		s.managementError(w, err)
	} else {
		data(w, result)
	}
	return true
}
