package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) managePublication(w http.ResponseWriter, r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/")
	if path != "draft/diff" && path != "draft/publish" && path != "draft/discard" && path != "releases/rollback" && !strings.HasPrefix(path, "releases/") {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.Method == http.MethodGet && path == "draft/diff" {
		var result domain.DraftDifference
		var err error
		if r.URL.Query().Get("values") == "1" {
			result, err = s.repo.DraftDifferenceValues(ctx)
		} else {
			result, err = s.repo.DraftDifference(ctx)
		}
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "releases/") {
		id, err := strconv.ParseInt(strings.TrimPrefix(path, "releases/"), 10, 64)
		if err != nil || id < 1 || id > domain.MaxRevision {
			writeError(w, 404, "not_found", "版本不存在。")
			return true
		}
		raw, err := s.repo.VersionConfig(ctx, domain.VersionID(id))
		if err != nil {
			s.managementError(w, err)
			return true
		}
		config, err := domain.DecodeConfig([]byte(raw))
		if err != nil {
			s.managementError(w, err)
		} else {
			previous, e := s.repo.Releases(ctx, id, 1)
			if e != nil {
				s.managementError(w, e)
				return true
			}
			changes := []domain.ConfigDifference{}
			if len(previous.Items) > 0 {
				raw, e := s.repo.VersionConfig(ctx, previous.Items[0].ID)
				if e != nil {
					s.managementError(w, e)
					return true
				}
				before, e := domain.DecodeConfig([]byte(raw))
				if e != nil {
					s.managementError(w, e)
					return true
				}
				changes = domain.SemanticChanges(before, config)
			}
			data(w, map[string]any{"version_id": id, "config": config, "changes": changes})
		}
		return true
	}
	if r.Method != http.MethodPost {
		writeError(w, 404, "not_found", "接口不存在。")
		return true
	}
	select {
	case s.managementSlots <- struct{}{}:
		defer func() { <-s.managementSlots }()
	default:
		writeError(w, 429, "management_busy", "管理操作繁忙，请稍后重试。")
		return true
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
	if path == "draft/discard" {
		var req domain.DiscardRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.DiscardDraft(ctx, req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if path != "draft/publish" && path != "releases/rollback" {
		writeError(w, 404, "not_found", "接口不存在。")
		return true
	}
	var req domain.PublishRequest
	if !readManagementJSON(w, r, &req) {
		return true
	}
	if path == "draft/publish" && req.SourceVersion != 0 || path == "releases/rollback" && req.SourceVersion < 1 {
		s.managementError(w, domain.Invalid("source_version", "invalid"))
		return true
	}
	result, err := s.snapshots.Publish(ctx, req)
	if err != nil {
		s.managementError(w, err)
	} else {
		data(w, result)
	}
	return true
}
