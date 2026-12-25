package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/store"
)

func (s *Server) manageDiagnostics(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/admin/diagnostics/") {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" {
		writeError(w, 405, "method_not_allowed", "仅支持只读查询。")
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/admin/diagnostics/"), "/")
	if len(parts) > 2 || parts[0] == "" || diagnostic.ID(parts[0]) == "" {
		writeError(w, 400, "invalid_id", "请求编号无效。")
		return true
	}
	var err error
	if len(parts) == 1 {
		var result any
		result, err = s.repo.Diagnostics(ctx, parts[0])
		if err == nil {
			data(w, map[string]any{"records": result, "health": s.logs.Health()})
			return true
		}
	} else if parts[1] == "body" {
		attempt, e := strconv.Atoi(r.URL.Query().Get("attempt"))
		if e != nil || attempt < 0 || attempt > 10000 {
			writeError(w, 400, "invalid_attempt", "尝试序号无效。")
			return true
		}
		var raw []byte
		raw, err = s.repo.DiagnosticBody(ctx, parts[0], attempt, r.URL.Query().Get("kind"))
		if err == nil {
			w.Header().Set("Content-Type", "application/octet-stream")
			filename := "request-body.bin"
			if r.URL.Query().Get("kind") == "response" {
				filename = "response-body.bin"
			}
			w.Header().Set("Content-Disposition", "attachment; filename="+filename)
			w.WriteHeader(200)
			_, _ = w.Write(raw)
			return true
		}
	} else if parts[1] == "preview" {
		attempt, e := strconv.Atoi(r.URL.Query().Get("attempt"))
		if e != nil || attempt < 0 || attempt > 10000 {
			writeError(w, 400, "invalid_attempt", "尝试序号无效。")
			return true
		}
		var result any
		result, err = s.repo.DiagnosticPreview(ctx, parts[0], attempt)
		if err == nil {
			data(w, result)
			return true
		}
	} else {
		writeError(w, 404, "not_found", "接口不存在。")
		return true
	}
	if errors.Is(err, store.ErrLogExpired) {
		writeError(w, 410, "log_expired", "诊断记录已超过当前设置的保留期。")
	} else {
		s.managementError(w, err)
	}
	return true
}
