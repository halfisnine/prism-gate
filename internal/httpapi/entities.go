package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func (s *Server) manageEntities(w http.ResponseWriter, r *http.Request) bool {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/")
	if path != "capabilities" && path != "channels" && !strings.HasPrefix(path, "channels/") && path != "keys" && !strings.HasPrefix(path, "keys/") {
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
	if path == "channels/batch-delete" && r.Method == http.MethodPost {
		var req domain.BatchDeleteRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.DeleteEntities(ctx, "channel", req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if r.Method == http.MethodGet {
		switch path {
		case "capabilities":
			data(w, map[string]any{"max_channels": domain.MaxChannels, "default_routing_policy": domain.DefaultRoutingPolicy(), "failover": domain.FailoverSupported, "max_routing_key_attempts": 100000, "max_routing_calls": 100000, "max_import_items": domain.MaxImportItems, "max_management_body_bytes": 1 << 20, "management_concurrency": cap(s.managementSlots), "max_request_duration_seconds": int(s.config.Limits.MaxRequestDuration.Seconds()), "adapters": []domain.Adapter{domain.NewAPI, domain.Sub2API, domain.Compatible}, "configurable_protocols": []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini}, "channel_write": true, "model_write": true, "price_write": true, "key_write": true, "header_ip_write": true, "key_state_write": true, "probe": true, "model_discovery": true, "inference": true, "chat_nonstream": true, "chat_stream": true, "responses": true, "response_affinity": true})
			return true
		case "channels":
			s.listChannels(ctx, w, r)
			return true
		case "keys":
			q, err := pageQuery(r, 50)
			if err != nil {
				writeError(w, 400, "invalid_pagination", "分页参数无效。")
				return true
			}
			page, err := s.repo.Keys(ctx, r.URL.Query().Get("channel_id"), r.URL.Query().Get("status"), r.URL.Query().Get("query"), q)
			if err != nil {
				s.managementError(w, err)
			} else {
				data(w, page)
			}
			return true
		}
	}
	if path == "channels" && r.Method == http.MethodPost {
		var req domain.ChannelWrite
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.WriteChannel(ctx, "", req, int(s.config.Limits.MaxRequestDuration.Seconds()))
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}
	if path == "keys/import" && r.Method == http.MethodPost {
		var req domain.KeyImport
		if !readManagementJSON(w, r, &req) {
			return true
		}
		result, err := s.repo.ImportKeys(ctx, req)
		if err != nil {
			s.managementError(w, err)
		} else {
			data(w, result)
		}
		return true
	}

	if path == "keys/state" && r.Method == http.MethodPost {
		var req domain.StateWrite
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if len(req.Items) < 1 || len(req.Items) > domain.MaxImportItems {
			s.managementError(w, domain.Invalid("items", "invalid_count"))
			return true
		}
		seen := map[string]bool{}
		for _, item := range req.Items {
			if !domain.ValidID(item.KeyID) || item.ExpectedRevision < 1 || int64(item.ExpectedRevision) >= domain.MaxRevision || seen[item.KeyID] {
				s.managementError(w, domain.Invalid("items", "invalid_or_duplicate"))
				return true
			}
			seen[item.KeyID] = true
		}
		out := domain.StateResults{Items: []domain.StateResult{}}
		for _, item := range req.Items {
			state, err := s.states.Change(ctx, item.KeyID, item.ExpectedRevision, req.Enabled, "管理员手动停用", false)
			result := domain.StateResult{KeyID: item.KeyID, Status: "success"}
			switch {
			case err == nil:
				result.State = &state
			case errors.Is(err, domain.ErrConflict):
				result.Status = "conflict"
				result.State = &state
			case errors.Is(err, domain.ErrNotFound):
				result.Status = "not_found"
			default:
				result.Status = "unavailable"
			}
			out.Items = append(out.Items, result)
		}
		out.Healthy = s.states.Healthy()
		data(w, out)
		return true
	}
	if path == "keys/reconcile" && r.Method == http.MethodPost {
		err := s.states.Reconcile(ctx)
		if err != nil {
			writeError(w, 503, "state_unavailable", "状态尚不能确认，请稍后核对。")
		} else {
			data(w, map[string]bool{"healthy": true})
		}
		return true
	}
	parts := strings.Split(path, "/")
	if len(parts) >= 2 && domain.ValidID(parts[1]) {
		id := parts[1]
		if parts[0] == "keys" && len(parts) == 3 && parts[2] == "auto-disable-protection" && r.Method == http.MethodPatch {
			var req domain.KeyProtectionWrite
			if !readManagementJSON(w, r, &req) {
				return true
			}
			if req.PreventAutoDisable == nil || req.ExpectedRevision < 1 || int64(req.ExpectedRevision) >= domain.MaxRevision {
				s.managementError(w, domain.Invalid("protection", "required_or_invalid_revision"))
				return true
			}
			result, err := s.states.SetProtection(ctx, id, req.ExpectedRevision, *req.PreventAutoDisable)
			if errors.Is(err, domain.ErrStateUncertain) {
				writeError(w, 503, "state_unavailable", "保护设置结果暂未确认，请重新读取Key状态后核对。")
			} else if err != nil {
				s.managementError(w, err)
			} else {
				data(w, result)
			}
			return true
		}
		if len(parts) == 2 && parts[0] == "channels" {
			switch r.Method {
			case http.MethodPatch:
				var req domain.ChannelWrite
				if !readManagementJSON(w, r, &req) {
					return true
				}
				result, err := s.repo.WriteChannel(ctx, id, req, int(s.config.Limits.MaxRequestDuration.Seconds()))
				if err != nil {
					s.managementError(w, err)
				} else {
					data(w, result)
				}
				return true
			case http.MethodDelete:
				var req domain.RevisionRequest
				if !readManagementJSON(w, r, &req) {
					return true
				}
				result, err := s.repo.DeleteChannel(ctx, id, req.DraftRevision)
				if err != nil {
					s.managementError(w, err)
				} else {
					data(w, result)
				}
				return true
			}
		}
		if parts[0] == "keys" {
			if len(parts) == 2 && r.Method == http.MethodPatch {
				var req domain.KeyEdit
				if !readManagementJSON(w, r, &req) {
					return true
				}
				result, err := s.repo.EditKey(ctx, id, req)
				if err != nil {
					s.managementError(w, err)
				} else {
					data(w, result)
				}
				return true
			}
			if len(parts) == 2 && r.Method == http.MethodDelete {
				var req domain.RevisionRequest
				if !readManagementJSON(w, r, &req) {
					return true
				}
				result, err := s.repo.RetireKey(ctx, id, req.DraftRevision)
				if err != nil {
					s.managementError(w, err)
				} else {
					data(w, result)
				}
				return true
			}
			if len(parts) == 3 && parts[2] == "replace" && r.Method == http.MethodPost {
				var req domain.KeyReplace
				if !readManagementJSON(w, r, &req) {
					return true
				}
				result, err := s.repo.ReplaceKey(ctx, id, req)
				if err != nil {
					s.managementError(w, err)
				} else {
					data(w, result)
				}
				return true
			}
		}
	}
	writeError(w, 404, "not_found", "接口不存在。")
	return true
}
func (s *Server) listChannels(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	limit, offset := 50, 0
	values := r.URL.Query()
	if raw, ok := values["limit"]; ok {
		v, err := strconv.Atoi(raw[0])
		if len(raw) != 1 || err != nil || v < 1 || v > 100 {
			writeError(w, 400, "invalid_pagination", "分页参数无效。")
			return
		}
		limit = v
	}
	draft, err := s.repo.Draft(ctx)
	if err != nil {
		s.managementError(w, err)
		return
	}
	if raw, ok := values["cursor"]; ok {
		if len(raw) != 1 {
			writeError(w, 400, "invalid_pagination", "游标无效。")
			return
		}
		rev, pos, ok := strings.Cut(raw[0], ".")
		v, err := strconv.ParseInt(rev, 10, 64)
		offset, _ = strconv.Atoi(pos)
		if !ok || err != nil || v < 1 || offset < 1 || strconv.FormatInt(v, 10) != rev || strconv.Itoa(offset) != pos {
			writeError(w, 400, "invalid_pagination", "游标无效。")
			return
		}
		if domain.DraftRevision(v) != draft.Revision {
			s.managementError(w, domain.ErrConflict)
			return
		}
	}
	query := strings.ToLower(values.Get("query"))
	if len(query) > 256 {
		writeError(w, 400, "invalid_query", "搜索条件过长。")
		return
	}
	modelQuery := values.Get("model_query")
	adapter := values.Get("adapter")
	if len(values["model_query"]) > 1 || len(values["adapter"]) > 1 || len(modelQuery) > 256 || !utf8.ValidString(modelQuery) {
		writeError(w, 400, "invalid_query", "模型搜索条件无效或过长。")
		return
	}
	switch domain.Adapter(adapter) {
	case "", domain.NewAPI, domain.Sub2API, domain.Compatible:
	default:
		writeError(w, 400, "invalid_query", "适配器筛选条件无效。")
		return
	}
	modelQuery = strings.ToLower(strings.TrimSpace(modelQuery))
	mappedChannels := map[string]bool{}
	if modelQuery != "" {
		for _, model := range draft.Config.Models {
			publicMatch := strings.Contains(strings.ToLower(model.PublicName), modelQuery)
			for _, binding := range model.Bindings() {
				if publicMatch {
					mappedChannels[binding.ChannelID] = true
					continue
				}
				for _, target := range binding.Routes {
					if strings.Contains(strings.ToLower(target.DownstreamName), modelQuery) {
						mappedChannels[binding.ChannelID] = true
						break
					}
				}
			}
		}
	}
	filtered := []domain.Channel{}
	for _, ch := range draft.Config.Channels {
		if strings.Contains(strings.ToLower(ch.Name+" "+ch.BaseURL), query) && (adapter == "" || string(ch.Adapter) == adapter) && (modelQuery == "" || mappedChannels[ch.ID]) {
			filtered = append(filtered, ch)
		}
	}
	draft.Config.Channels = filtered
	if offset > len(draft.Config.Channels) {
		writeError(w, 400, "invalid_pagination", "游标无效。")
		return
	}
	end := offset + limit
	if end > len(draft.Config.Channels) {
		end = len(draft.Config.Channels)
	}
	page := domain.ChannelPage{Items: draft.Config.Channels[offset:end], DraftRevision: draft.Revision}
	if end < len(draft.Config.Channels) {
		cursor := strconv.FormatInt(int64(draft.Revision), 10) + "." + strconv.Itoa(end)
		page.NextCursor = &cursor
	}
	data(w, page)
}
