package httpapi

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const logTimeLayout = "2006-01-02T15:04:05.000000000Z"

func (s *Server) manageLogs(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" || r.URL.Path != "/api/admin/overview" && !strings.HasPrefix(r.URL.Path, "/api/admin/logs") {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	query := r.URL.Query()
	limit := 50
	var err error
	if raw := query.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			writeError(w, 400, "invalid_pagination", "分页参数无效。")
			return true
		}
	}
	if r.URL.Path == "/api/admin/overview" {
		window := 24 * time.Hour
		switch query.Get("range") {
		case "", "24h":
		case "7d":
			window = 7 * 24 * time.Hour
		default:
			writeError(w, 400, "invalid_filter", "概览范围仅支持24h或7d。")
			return true
		}
		to := time.Now().UTC().Truncate(time.Minute).Add(time.Minute)
		from := to.Add(-window)
		out, err := s.repo.LogOverview(ctx, from.Format(time.RFC3339), to.Format(time.RFC3339))
		if err != nil {
			s.storageError(w)
			return true
		}
		out.Health = s.logs.Health()
		s.fillLogChannels(ctx, &out)
		data(w, out)
		return true
	}
	if r.URL.Path == "/api/admin/logs" {
		days, policyErr := s.repo.RequestLogRetentionDays(ctx)
		if policyErr != nil {
			s.storageError(w)
			return true
		}
		q := domain.LogQuery{Source: query.Get("source"), Limit: limit, Model: query.Get("model"), ModelMatch: query.Get("model_match"), Protocol: query.Get("protocol"), ChannelID: query.Get("channel_id"), KeyID: query.Get("key_id"), Result: query.Get("result"), ID: query.Get("id")}
		q.CallerRequestID = strings.TrimSpace(query.Get("caller_request_id"))
		if len(query["caller_request_id"]) > 1 || diagnostic.ID(q.CallerRequestID) != q.CallerRequestID {
			writeError(w, 400, "invalid_filter", "Silvermoon 请求 ID 无效，请输入完整 ID（最多128位字母、数字、短横线、下划线或点）。")
			return true
		}
		if len(query["model_match"]) > 1 || q.ModelMatch != "" && q.ModelMatch != "exact" && q.ModelMatch != "prefix" {
			writeError(w, 400, "invalid_filter", "模型名称匹配方式无效。")
			return true
		}
		if raw := query.Get("before"); raw != "" {
			q.Before, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || q.Before < 1 {
				writeError(w, 400, "invalid_pagination", "分页参数无效。")
				return true
			}
		}
		if q.Source != "" && q.Source != "business" && q.Source != "management" && q.Source != "channel_test" && q.Source != "model_test" && q.Source != "all" {
			writeError(w, 400, "invalid_filter", "请求来源筛选无效。")
			return true
		}
		if q.Protocol != "" && q.Protocol != string(domain.Chat) && q.Protocol != string(domain.Responses) && q.Protocol != string(domain.Messages) && q.Protocol != string(domain.Gemini) {
			writeError(w, 400, "invalid_filter", "协议筛选无效。")
			return true
		}
		if q.Result != "" && q.Result != "success" && q.Result != "error" && q.Result != "rejected" && q.Result != "canceled" && q.Result != "timeout" && q.Result != "switched" && q.Result != "failed" && q.Result != "slow" {
			writeError(w, 400, "invalid_filter", "结果筛选无效。")
			return true
		}
		for _, v := range []string{q.Model, q.ChannelID, q.KeyID, q.ID} {
			if len(v) > 256 {
				writeError(w, 400, "invalid_filter", "筛选值过长。")
				return true
			}
		}
		from, to := time.Now().Add(-time.Duration(days)*24*time.Hour), time.Now().Add(time.Minute)
		if raw := query.Get("from"); raw != "" {
			from, err = time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				writeError(w, 400, "invalid_filter", "开始时间无效。")
				return true
			}
		}
		if raw := query.Get("to"); raw != "" {
			to, err = time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				writeError(w, 400, "invalid_filter", "结束时间无效。")
				return true
			}
		}
		if !from.Before(to) || to.Sub(from) > time.Duration(domain.MaxRequestLogRetentionDays+1)*24*time.Hour {
			writeError(w, 400, "invalid_filter", "时间范围需在366天以内。")
			return true
		}
		q.From, q.To = from.UTC().Format(logTimeLayout), to.UTC().Format(logTimeLayout)
		out, err := s.repo.Logs(ctx, q)
		if err != nil {
			s.storageError(w)
			return true
		}
		out.Health = s.logs.Health()
		data(w, out)
		return true
	}
	tail := strings.TrimPrefix(r.URL.Path, "/api/admin/logs/")
	parts := strings.Split(tail, "/")
	if len(parts) < 1 || len(parts) > 2 || len(parts[0]) != 32 || !domain.ValidID(parts[0]) {
		writeError(w, 404, "not_found", "日志不存在。")
		return true
	}
	id := parts[0]
	if len(parts) == 2 {
		if parts[1] != "snapshot" {
			writeError(w, 404, "not_found", "接口不存在。")
			return true
		}
		suffix := query.Get("attempt")
		if suffix != "final" {
			n, e := strconv.Atoi(suffix)
			if e != nil || n < 1 {
				writeError(w, 400, "invalid_attempt", "尝试序号无效。")
				return true
			}
			suffix = strconv.Itoa(n)
		}
		out, err := s.repo.LogSnapshot(ctx, id+":"+suffix, id)
		if err != nil {
			if errors.Is(err, store.ErrLogExpired) {
				writeError(w, 410, "log_expired", "日志或正文已超过当前设置的保留期，不再提供。")
			} else {
				s.managementError(w, err)
			}
			return true
		}
		data(w, out)
		return true
	}
	after := 0
	if raw := query.Get("after_attempt"); raw != "" {
		after, err = strconv.Atoi(raw)
		if err != nil || after < 0 {
			writeError(w, 400, "invalid_pagination", "尝试分页无效。")
			return true
		}
	}
	out, err := s.repo.LogDetail(ctx, id, after, limit)
	if err != nil {
		if errors.Is(err, store.ErrLogExpired) {
			writeError(w, 410, "log_expired", "日志或正文已超过当前设置的保留期，不再提供。")
		} else {
			s.managementError(w, err)
		}
		return true
	}
	data(w, out)
	return true
}

func (s *Server) fillLogChannels(ctx context.Context, out *domain.LogOverview) {
	h, err := s.snapshots.AcquireActive(ctx)
	if err != nil {
		return
	}
	defer h.Release()
	out.KeyPoolKnown = true
	_, ids := h.Snapshot.EntityIDs()
	seen := map[string]bool{}
	for _, id := range ids {
		ch, ok := h.Snapshot.ForwardChannel(id)
		if !ok {
			continue
		}
		i := 0
		for i < len(out.Channels) && out.Channels[i].ID != id {
			i++
		}
		if i == len(out.Channels) {
			out.Channels = append(out.Channels, domain.LogChannel{ID: id})
		}
		value := &out.Channels[i]
		value.Name, value.Enabled = ch.Name, ch.Enabled
		seen[id] = true
		for _, key := range h.Snapshot.ChannelKeys(id) {
			value.Keys++
			state, known := s.states.Cached(key.ID)
			if !known {
				value.Unknown++
			} else if state.Enabled {
				value.Available++
			}
		}
	}
	for i := range out.Channels {
		if !seen[out.Channels[i].ID] {
			out.Channels[i].Name = "已归档渠道"
		}
	}
}
