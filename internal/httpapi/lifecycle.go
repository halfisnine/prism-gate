package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func (s *Server) manageLifecycle(w http.ResponseWriter, r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/")
	if path != "resources/lifetimes" && path != "resources/collect" && !(strings.HasPrefix(path, "keys/") && strings.HasSuffix(path, "/reservations")) {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	switch {
	case r.Method == "GET" && path == "resources/lifetimes":
		before, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		if r.URL.Query().Get("before") == "" {
			before = 0
			err = nil
		}
		if err != nil || before < 0 || before > domain.MaxRevision {
			writeError(w, 400, "invalid_cursor", "版本游标无效。")
			return true
		}
		rows, err := s.repo.VersionLifetimes(ctx, domain.VersionID(before))
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, rows)
		}
	case r.Method == "POST" && path == "resources/collect":
		select {
		case s.managementSlots <- struct{}{}:
			defer func() { <-s.managementSlots }()
		default:
			writeError(w, 429, "management_busy", "管理操作繁忙。")
			return true
		}
		var req struct {
			DraftRevision domain.DraftRevision `json:"draft_revision"`
		}
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if req.DraftRevision < 1 {
			writeError(w, 400, "invalid_revision", "草稿revision必填。")
			return true
		}
		result, err := s.repo.CollectResources(ctx, req.DraftRevision, s.snapshots.InUseVersions())
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
	case r.Method == "GET":
		parts := strings.Split(path, "/")
		if len(parts) != 3 || !domain.ValidID(parts[1]) {
			writeError(w, 404, "not_found", "Key不存在。")
			return true
		}
		result, err := s.repo.IPReservations(ctx, parts[1])
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
	default:
		writeError(w, 404, "not_found", "接口不存在。")
	}
	return true
}
