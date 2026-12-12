package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"strings"
	"time"
)

func (s *Server) manageMappingBatch(w http.ResponseWriter, r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/")
	mapping := path == "models/batch-mapping/preview" || path == "models/batch-mapping/apply"
	formal := path == "prices/reference-batch/preview" || path == "prices/reference-batch/apply"
	if !mapping && !formal {
		return false
	}
	if r.Method != "POST" {
		writeError(w, 405, "method_not_allowed", "请求方法无效")
		return true
	}
	select {
	case s.managementSlots <- struct{}{}:
		defer func() { <-s.managementSlots }()
	default:
		writeError(w, 429, "management_busy", "管理操作繁忙")
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	preview := strings.HasSuffix(path, "/preview")
	if mapping {
		var req domain.MappingBatchRequest
		if !readPricingJSON(w, r, &req) {
			return true
		}
		if preview {
			out, e := s.repo.PreviewMappingBatch(ctx, req)
			if e != nil {
				s.managementError(w, e)
			} else {
				data(w, out)
			}
		} else {
			out, e := s.repo.ApplyMappingBatch(ctx, req)
			if e != nil {
				s.managementError(w, e)
			} else {
				data(w, out)
			}
		}
	} else {
		var req domain.FormalBatchRequest
		if !readPricingJSON(w, r, &req) {
			return true
		}
		if preview {
			out, e := s.repo.PreviewFormalBatch(ctx, req)
			if e != nil {
				s.managementError(w, e)
			} else {
				data(w, out)
			}
		} else {
			out, e := s.repo.ApplyFormalBatch(ctx, req)
			if e != nil {
				s.managementError(w, e)
			} else {
				data(w, out)
			}
		}
	}
	return true
}
