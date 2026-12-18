package httpapi

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func readPricingJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
	raw, e := io.ReadAll(r.Body)
	if e != nil {
		writeError(w, 413, "body_too_large", "价格请求超过3MiB")
		return false
	}
	if e = domain.DecodeStrict(raw, dst); e != nil {
		writeError(w, 400, "invalid_request", "价格请求JSON字段或格式无效")
		return false
	}
	return true
}
func (s *Server) manageReferencePricing(w http.ResponseWriter, r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/admin/"), "/")
	exportRoute := len(parts) == 1 && parts[0] == "pricing-export"
	sourceRoute := len(parts) >= 3 && len(parts) <= 4 && parts[0] == "channels" && (parts[2] == "pricing-source" && (len(parts) == 3 || (parts[3] == "test" || parts[3] == "headers")) || parts[2] == "pricing-snapshots" && len(parts) == 3)
	referenceRoute := (len(parts) == 3 || len(parts) == 4) && parts[0] == "models" && parts[2] == "reference" && (len(parts) == 3 || parts[3] == "preview")
	if !sourceRoute && !referenceRoute && !exportRoute {
		return false
	}
	if !exportRoute && !domain.ValidID(parts[1]) {
		writeError(w, 404, "not_found", "配置不存在")
		return true
	}
	method := "PUT"
	if sourceRoute && (len(parts) == 4 || parts[2] == "pricing-snapshots") || referenceRoute && len(parts) == 4 {
		method = "POST"
	}
	if sourceRoute && parts[2] == "pricing-snapshots" && r.Method == "GET" {
		method = "GET"
	}
	if r.Method != method {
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
	if exportRoute {
		writeError(w, http.StatusGone, "pricing_export_retired", "金额换算设置已停用，正式报价会直接同步银月，无需额外设置。")
		return true
	}
	if sourceRoute && parts[2] == "pricing-source" && len(parts) == 3 {
		var req domain.PricingSourceWrite
		if !readPricingJSON(w, r, &req) {
			return true
		}
		d, e := s.repo.WritePricingSource(ctx, parts[1], req)
		if e != nil {
			s.managementError(w, e)
		} else {
			data(w, d)
		}
		return true
	}
	d, e := s.repo.Draft(ctx)
	if e != nil {
		s.managementError(w, e)
		return true
	}
	if sourceRoute {
		var ch domain.Channel
		for _, v := range d.Config.Channels {
			if v.ID == parts[1] {
				ch = v
			}
		}
		if ch.ID == "" {
			s.managementError(w, domain.ErrNotFound)
			return true
		}
		if len(parts) == 4 && parts[2] == "pricing-source" && parts[3] == "headers" {
			var req domain.RevisionRequest
			if !readManagementJSON(w, r, &req) {
				return true
			}
			if req.DraftRevision != d.Revision {
				s.managementError(w, domain.ErrConflict)
				return true
			}
			if ch.PricingSource == nil {
				s.managementError(w, domain.ErrNotFound)
				return true
			}
			headers, err := s.repo.ResolvePricingHeaders(ctx, ch.ID, ch.PricingSource.SecretRef)
			if err != nil {
				s.storageError(w)
				return true
			}
			latest, err := s.repo.Draft(ctx)
			if err != nil {
				s.managementError(w, err)
				return true
			}
			if latest.Revision != d.Revision {
				s.managementError(w, domain.ErrConflict)
				return true
			}
			w.Header().Set("Cache-Control", "no-store")
			data(w, domain.PricingHeadersView{Headers: headers})
			return true
		}
		if method == "GET" {
			if ch.PricingSource == nil {
				s.managementError(w, domain.ErrNotFound)
				return true
			}
			out, e := s.repo.PricingSnapshot(ctx, ch.ID, ch.PricingSource.Fingerprint())
			if e != nil {
				s.managementError(w, e)
			} else {
				data(w, out)
			}
			return true
		}
		var req domain.PricingFetchRequest
		if !readPricingJSON(w, r, &req) {
			return true
		}
		if req.DraftRevision != d.Revision {
			s.managementError(w, domain.ErrConflict)
			return true
		}
		out, e := s.fetchChannelPrices(ctx, ch, req)
		if e != nil {
			writeError(w, 422, "pricing_fetch_failed", e.Error())
			return true
		}
		if len(parts) == 3 {
			if req.Candidate != nil {
				s.managementError(w, domain.Invalid("candidate", "test_only"))
				return true
			}
			out, e = s.repo.SavePricingSnapshot(ctx, ch.ID, d.Revision, ch.PricingSource.Fingerprint(), out)
			if e != nil {
				s.managementError(w, e)
				return true
			}
		}
		data(w, out)
		return true
	}
	var req domain.ReferenceWrite
	if !readPricingJSON(w, r, &req) {
		return true
	}
	if req.DraftRevision != d.Revision {
		s.managementError(w, domain.ErrConflict)
		return true
	}
	var m domain.Model
	for _, v := range d.Config.Models {
		if v.ID == parts[1] {
			m = v
		}
	}
	if m.ID == "" {
		s.managementError(w, domain.ErrNotFound)
		return true
	}
	if e = req.Reference.Validate(m); e != nil {
		s.managementError(w, e)
		return true
	}
	if len(parts) == 3 {
		out, e := s.repo.WriteReference(ctx, m.ID, req)
		if e != nil {
			s.managementError(w, e)
		} else {
			data(w, out)
		}
		return true
	}
	out, e := s.referencePreview(ctx, d, m, req)
	if e != nil {
		s.managementError(w, e)
	} else {
		data(w, out)
	}
	return true
}
func (s *Server) fetchChannelPrices(ctx context.Context, ch domain.Channel, req domain.PricingFetchRequest) (domain.PricingResult, error) {
	var zero domain.PricingResult
	if ch.Adapter != domain.NewAPI && ch.Adapter != domain.Sub2API {
		return zero, errors.New("价格来源目前支持NewAPI和Sub2API")
	}
	source := ch.PricingSource
	headers := map[string]string{}
	if source != nil {
		var e error
		headers, e = s.repo.ResolvePricingHeaders(ctx, ch.ID, source.SecretRef)
		if e != nil {
			return zero, errors.New("价格来源认证不可用，请重新配置")
		}
	}
	if req.Candidate != nil {
		candidate := req.Candidate
		copy := candidate.Source
		copy.Format = ""
		if ch.Adapter == domain.Sub2API {
			copy.Format = "sub2api"
		}
		copy.SecretRef = ""
		copy.HeaderNames = nil
		if source != nil && source.SecretRef != "" && !candidate.ClearHeaders {
			a, _ := url.Parse(source.URL)
			b, e := url.Parse(copy.URL)
			if e != nil || b == nil || a.Scheme != b.Scheme || a.Host != b.Host {
				return zero, errors.New("价格地址跨源变化，请清除或重新指定认证")
			}
		}
		var e error
		headers, e = domain.PatchPricingHeaders(headers, candidate.Headers, candidate.ClearHeaders)
		if e != nil {
			return zero, e
		}
		source = &copy
	}
	if source == nil {
		return zero, errors.New("请先配置渠道价格来源")
	}
	if (source.Format == "sub2api") != (ch.Adapter == domain.Sub2API) && req.Candidate == nil {
		return zero, errors.New("渠道类型已变化，请重新保存价格来源配置")
	}
	if e := source.Validate(); e != nil {
		return zero, e
	}
	raw := []byte(req.Content)
	if req.Content == "" {
		if source.Mode == "import" {
			return zero, errors.New("请选择对应渠道类型的价格JSON进行导入")
		}
		var e error
		raw, e = s.toolClient.FetchPricing(ctx, *source, headers)
		if e != nil {
			return zero, e
		}
	}
	if ch.Adapter == domain.Sub2API {
		return adapter.ParseSub2APIPricing(raw, *source)
	}
	return adapter.ParseNewAPIPricing(raw, *source)
}
func (s *Server) referencePreview(ctx context.Context, d domain.Draft, m domain.Model, req domain.ReferenceWrite) (domain.ReferenceResult, error) {
	results := map[string]domain.PricingResult{}
	displayResults := map[string]domain.PricingResult{}
	failures := map[string]string{}
	tokens := map[string]string{}
	items := []domain.ReferenceItem{}
	for _, target := range req.Reference.Targets {
		b, t, _ := m.ReferenceTarget(target)
		var ch domain.Channel
		for _, c := range d.Config.Channels {
			if c.ID == b.ChannelID {
				ch = c
			}
		}
		it := domain.ReferenceItem{ReferenceTarget: target, ChannelID: ch.ID, ChannelName: ch.Name, DownstreamName: t.DownstreamName, Status: "excluded"}
		if target.Enabled && target.Weight > 0 {
			res, found := results[ch.ID]
			if !found && failures[ch.ID] == "" {
				var e error
				if ch.PricingSource == nil {
					e = errors.New("未配置价格来源")
				} else if req.Refresh && ch.PricingSource.Mode == "remote" {
					res, e = s.fetchChannelPrices(ctx, ch, domain.PricingFetchRequest{})
					if e == nil {
						res, e = s.repo.SavePricingSnapshot(ctx, ch.ID, d.Revision, ch.PricingSource.Fingerprint(), res)
					}
				} else {
					res, e = s.repo.PricingSnapshot(ctx, ch.ID, ch.PricingSource.Fingerprint())
				}
				if e != nil {
					failures[ch.ID] = "价格获取失败或尚无快照，请在渠道价格来源中检查并获取。"
				} else {
					results[ch.ID] = res
					tokens[ch.ID] = res.Token
				}
			}
			it.Status = "missing_price"
			it.FetchedAt = res.FetchedAt
			if failures[ch.ID] != "" {
				it.Status = failures[ch.ID]
			} else {
				for _, p := range res.Items {
					if p.ModelName == t.DownstreamName {
						copy := p
						it.Price = &copy
						switch {
						case p.BillingType != "" && p.BillingType != req.Reference.BillingType:
							it.Status = "different_billing"
						case p.Error != "":
							it.Status = p.Error
						default:
							it.Status = "included"
						}
						break
					}
				}
			}
		} else if ch.PricingSource != nil {
			// Display existing quotes even for excluded targets, without fetching
			// remote sources or binding unused rows to the calculation's evidence.
			res, found := displayResults[ch.ID]
			if !found {
				res, _ = s.repo.PricingSnapshot(ctx, ch.ID, ch.PricingSource.Fingerprint())
				displayResults[ch.ID] = res
			}
			it.FetchedAt = res.FetchedAt
			for _, p := range res.Items {
				if p.ModelName == t.DownstreamName {
					copy := p
					it.Price = &copy
					break
				}
			}
		}
		items = append(items, it)
	}
	out, e := domain.ReferenceAverage(req.Reference, items)
	out.Snapshots = tokens
	out.MappingFingerprint = m.ReferenceMappingFingerprint()
	return out, e
}
