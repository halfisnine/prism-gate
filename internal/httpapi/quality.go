package httpapi

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) qualityHeaders(ctx context.Context, ch domain.Channel, src domain.QualitySource, req *domain.QualitySourceWrite) (map[string]string, error) {
	h := map[string]string{}
	var e error
	switch src.Auth {
	case "pricing":
		if ch.PricingSource == nil || !domain.SameOrigin(src.URL, ch.PricingSource.URL) {
			return nil, domain.Invalid("quality_source", "pricing_auth_requires_same_origin")
		}
		h, e = s.repo.ResolvePricingHeaders(ctx, ch.ID, ch.PricingSource.SecretRef)
	case "custom":
		h, e = s.repo.ResolveQualityHeaders(ctx, ch.ID, src.SecretRef)
		if e == nil && req != nil {
			h, e = domain.PatchPricingHeaders(h, req.Headers, req.ClearHeaders)
		}
	}
	if e != nil {
		return nil, errors.New("质量认证配置不可用，请重新配置")
	}
	return h, nil
}
func (s *Server) manageQuality(w http.ResponseWriter, r *http.Request) bool {
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/admin/"), "/")
	if len(p) < 3 || len(p) > 4 || p[0] != "channels" || (p[2] != "quality-source" && p[2] != "quality-snapshots" && p[2] != "quality-detail") {
		return false
	}
	if !domain.ValidID(p[1]) {
		s.managementError(w, domain.ErrNotFound)
		return true
	}
	detailTest := len(p) == 4 && p[2] == "quality-detail" && p[3] == "test"
	test := len(p) == 4 && p[3] == "test" && (p[2] == "quality-source" || detailTest)
	valid := len(p) == 3 && (p[2] == "quality-source" && r.Method == "PUT" || p[2] == "quality-snapshots" && (r.Method == "GET" || r.Method == "POST") || p[2] == "quality-detail" && r.Method == "GET") || test && r.Method == "POST"
	if !valid {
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
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if p[2] == "quality-source" && !test {
		var req domain.QualitySourceWrite
		if !readManagementJSON(w, r, &req) {
			return true
		}
		out, e := s.repo.WriteQualitySource(ctx, p[1], req)
		if e != nil {
			s.managementError(w, e)
		} else {
			data(w, out)
		}
		return true
	}
	started := time.Now().UnixNano()
	d, e := s.repo.Draft(ctx)
	if e != nil {
		s.managementError(w, e)
		return true
	}
	var ch domain.Channel
	for _, c := range d.Config.Channels {
		if c.ID == p[1] {
			ch = c
			break
		}
	}
	if ch.ID == "" {
		s.managementError(w, domain.ErrNotFound)
		return true
	}
	var req domain.QualityFetchRequest
	var testModel string
	if r.Method == "POST" {
		if detailTest {
			var detailReq domain.QualityDetailTestRequest
			if !readManagementJSON(w, r, &detailReq) {
				return true
			}
			req = domain.QualityFetchRequest{DraftRevision: detailReq.DraftRevision, Hours: detailReq.Hours, Candidate: detailReq.Candidate}
			testModel = detailReq.Model
		} else {
			if !readManagementJSON(w, r, &req) {
				return true
			}
		}
		if req.DraftRevision != d.Revision {
			s.managementError(w, domain.ErrConflict)
			return true
		}
		if !test && req.Candidate != nil {
			s.managementError(w, domain.Invalid("candidate", "test_only"))
			return true
		}
	}
	src := ch.QualitySource
	if test && req.Candidate != nil {
		candidate, err := domain.PrepareQualitySource(ch, *req.Candidate)
		if err != nil {
			s.managementError(w, err)
			return true
		}
		src = &candidate
	}
	if src == nil || !src.Enabled || ch.Adapter != domain.NewAPI {
		s.managementError(w, domain.ErrNotFound)
		return true
	}
	if e = src.Validate(); e != nil {
		s.managementError(w, e)
		return true
	}
	hours := req.Hours
	if r.Method == "GET" && r.URL.Query().Has("hours") {
		hours, e = strconv.Atoi(r.URL.Query().Get("hours"))
		if e != nil || hours == 0 {
			s.managementError(w, domain.Invalid("hours", "invalid_range"))
			return true
		}
	}
	if hours == 0 {
		hours = src.Hours
	}
	if !domain.ValidQualityHours(hours) {
		s.managementError(w, domain.Invalid("hours", "invalid_range"))
		return true
	}
	fp := domain.QualityFingerprint(ch)
	if r.Method == "GET" && p[2] == "quality-snapshots" {
		out, err := s.repo.QualitySnapshot(ctx, ch.ID, fp, hours)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, out)
		}
		return true
	}
	model := ""
	if p[2] == "quality-detail" {
		model = r.URL.Query().Get("model")
		if detailTest {
			model = testModel
		}
		if model == "" || len(model) > 512 || strings.ContainsAny(model, "\r\n\x00") {
			s.managementError(w, domain.Invalid("model", "invalid"))
			return true
		}
	}
	h, e := s.qualityHeaders(ctx, ch, *src, req.Candidate)
	var raw []byte
	if e == nil {
		raw, e = s.toolClient.FetchQuality(ctx, *src, h, hours, model)
	}
	if model != "" {
		var detail domain.QualityDetail
		if e == nil {
			detail, e = adapter.ParseQualityDetail(raw, model, hours)
		}
		if e != nil {
			writeError(w, 422, "quality_fetch_failed", e.Error())
		} else {
			current, err := s.repo.Draft(ctx)
			if err != nil {
				s.managementError(w, err)
			} else if current.Revision != d.Revision {
				s.managementError(w, domain.ErrConflict)
			} else {
				data(w, detail)
			}
		}
		return true
	}
	var result domain.QualityResult
	if e == nil {
		result, e = adapter.ParseQualitySummary(raw, hours)
	}
	if test {
		if e != nil {
			writeError(w, 422, "quality_fetch_failed", e.Error())
		} else {
			data(w, domain.QualitySnapshot{Result: &result, LastAttemptAt: time.Unix(0, started).UTC().Format(time.RFC3339Nano)})
		}
		return true
	}
	out := domain.QualitySnapshot{Result: &result}
	if e != nil {
		out.Result = nil
		out.Error = "fetch_failed"
	}
	// Persist errors using a fresh bounded context: a timed-out fetch must still mark
	// the previous successful result as stale. CAS prevents stale configuration writes.
	saveCtx, saveCancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer saveCancel()
	out, e = s.repo.SaveQualitySnapshot(saveCtx, ch.ID, d.Revision, fp, hours, started, out)
	if e != nil {
		s.managementError(w, e)
	} else {
		data(w, out)
	}
	return true
}
