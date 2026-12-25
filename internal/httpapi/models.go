package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) manageModels(w http.ResponseWriter, r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/")
	if path != "models" && !strings.HasPrefix(path, "models/") && path != "prices" && !strings.HasPrefix(path, "prices/") {
		return false
	}
	if r.Method != http.MethodGet {
		select {
		case s.managementSlots <- struct{}{}:
			defer func() { <-s.managementSlots }()
		default:
			writeError(w, 429, "management_busy", "管理操作繁忙，请稍后重试。")
			return true
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if path == "models/batch-rename" && r.Method == http.MethodPost {
		var req domain.BatchRenameRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.RenameModels(ctx, req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if path == "models/batch-delete" && r.Method == http.MethodPost {
		var req domain.BatchDeleteRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.DeleteEntities(ctx, "model", req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if path == "models" && r.Method == http.MethodGet {
		order := r.URL.Query().Get("sort")
		if len(r.URL.Query()["sort"]) > 1 || order != "" && order != "name_asc" && order != "name_desc" {
			writeError(w, 400, "invalid_sort", "模型排序参数无效。")
			return true
		}
		limit, offset, rev, ok := modelCursor(w, r)
		if !ok {
			return true
		}
		result, err := s.repo.Models(ctx, r.URL.Query().Get("channel_id"), r.URL.Query().Get("query"), limit, offset, rev, order)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if path == "prices" && r.Method == http.MethodPatch {
		var req domain.PricesWrite
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.WritePrices(ctx, req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if (path == "prices/preview" || path == "prices/apply") && r.Method == http.MethodPost {
		var req domain.BatchPriceRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		var result domain.BatchPriceResult
		var err error
		if path == "prices/preview" {
			result, err = s.repo.PreviewPrices(ctx, req)
		} else {
			result, err = s.repo.ApplyPrices(ctx, req)
		}
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	id := ""
	if strings.HasPrefix(path, "models/") {
		id = strings.TrimPrefix(path, "models/")
		if !domain.ValidID(id) {
			writeError(w, 404, "not_found", "模型不存在。")
			return true
		}
	}
	if (id == "" && path == "models" && r.Method == http.MethodPost) || (id != "" && r.Method == http.MethodPatch) {
		var req domain.ModelWrite
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if id == "" && req.RoutingPolicy == nil {
			req.RoutingPolicy = domain.DefaultRoutingPolicy()
		}
		if req.RoutingPolicy != nil {
			if err := req.RoutingPolicy.Validate(int(s.config.Limits.MaxRequestDuration.Seconds())); err != nil {
				s.managementError(w, err)
				return true
			}
		}
		result, err := s.repo.WriteModel(ctx, id, req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if id != "" && r.Method == http.MethodDelete {
		var req domain.RevisionRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.DeleteModel(ctx, id, req.DraftRevision)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	writeError(w, 404, "not_found", "接口不存在。")
	return true
}
func modelCursor(w http.ResponseWriter, r *http.Request) (int, int, domain.DraftRevision, bool) {
	limit, offset, rev := 50, 0, int64(0)
	q := r.URL.Query()
	bad := func() (int, int, domain.DraftRevision, bool) {
		writeError(w, 400, "invalid_pagination", "分页参数无效。")
		return 0, 0, 0, false
	}
	if raw, ok := q["limit"]; ok {
		v, err := strconv.Atoi(raw[0])
		if len(raw) != 1 || err != nil || v < 1 || v > 100 {
			return bad()
		}
		limit = v
	}
	if raw, ok := q["cursor"]; ok {
		if len(raw) != 1 {
			return bad()
		}
		left, right, ok := strings.Cut(raw[0], ".")
		v, err := strconv.ParseInt(left, 10, 64)
		n, e := strconv.Atoi(right)
		if !ok || err != nil || e != nil || v < 1 || n < 1 || strconv.FormatInt(v, 10) != left || strconv.Itoa(n) != right {
			return bad()
		}
		rev = v
		offset = n
	}
	return limit, offset, domain.DraftRevision(rev), true
}
