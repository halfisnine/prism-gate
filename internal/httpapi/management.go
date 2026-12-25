package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
)

func auditQuery(r *http.Request) (domain.PageQuery, error) {
	q, err := pageQuery(r, 20)
	if err != nil {
		return q, err
	}
	if values, ok := r.URL.Query()["action"]; ok {
		if len(values) != 1 || !domain.ValidAuditAction(domain.AuditAction(values[0])) {
			return q, errors.New("invalid audit action")
		}
		q.Action = domain.AuditAction(values[0])
	}
	return q, nil
}

func pageQuery(r *http.Request, defaultLimit int) (domain.PageQuery, error) {
	q := domain.PageQuery{Limit: defaultLimit}
	values := r.URL.Query()
	if raw, ok := values["limit"]; ok {
		if len(raw) != 1 {
			return q, errors.New("invalid limit")
		}
		v, err := strconv.Atoi(raw[0])
		if err != nil || v < 1 || v > 100 {
			return q, errors.New("invalid limit")
		}
		q.Limit = v
	}
	if raw, ok := values["cursor"]; ok {
		if len(raw) != 1 {
			return q, errors.New("invalid cursor")
		}
		v, err := strconv.ParseInt(raw[0], 10, 64)
		if err != nil || v < 1 || strconv.FormatInt(v, 10) != raw[0] {
			return q, errors.New("invalid cursor")
		}
		q.Before = v
	}
	for name, dst := range map[string]*time.Time{"from": &q.Since, "to": &q.Until} {
		if raw, ok := values[name]; ok {
			if len(raw) != 1 {
				return q, errors.New("invalid audit time")
			}
			value, err := time.Parse(time.RFC3339Nano, raw[0])
			if err != nil || !time.Unix(0, value.UnixNano()).Equal(value) {
				return q, errors.New("invalid audit time")
			}
			*dst = value.UTC()
		}
	}
	if !q.Since.IsZero() && !q.Until.IsZero() && q.Since.After(q.Until) {
		return q, errors.New("invalid audit time range")
	}

	return q, nil
}
func (s *Server) managementError(w http.ResponseWriter, err error) {
	var validation *domain.ValidationError
	switch {
	case errors.Is(err, domain.ErrFailoverUnsupported):
		writeError(w, 503, "failover_not_supported", "当前执行器尚不支持跨渠道策略，草稿已保留。")
	case errors.Is(err, snapshot.ErrBudget):
		writeError(w, 503, "snapshot_budget_exhausted", "配置快照内存预算不足，请等待在途版本释放后重试。")
	case errors.Is(err, domain.ErrStateUncertain):
		writeError(w, 503, "activation_uncertain", "保存结果暂未确认，请重新读取当前配置后核对；不要直接重复提交。")
	case errors.Is(err, domain.ErrConflict):
		writeError(w, 409, "revision_conflict", "配置已被修改，请刷新后重试。")
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, 404, "not_found", "配置项不存在。")
	case errors.As(err, &validation):
		writeJSON(w, 422, map[string]any{"error": map[string]any{"code": "validation_failed", "message": "配置校验失败。", "fields": validation.Fields}})
	default:
		s.storageError(w)
	}
}
func readManagementJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, 413, "body_too_large", "请求正文过大或无法读取。")
		return false
	}
	if err := domain.DecodeStrict(raw, dst); err != nil {
		var validation *domain.ValidationError
		if errors.As(err, &validation) {
			writeJSON(w, 422, map[string]any{"error": map[string]any{"code": "validation_failed", "message": "配置校验失败。", "fields": validation.Fields}})
			return false
		}
		writeError(w, 400, "invalid_request", "JSON 字段或格式无效。")
		return false
	}
	return true
}
func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) {
	var req domain.SettingsPatch
	if !readManagementJSON(w, r, &req) {
		return
	}
	if req.DraftRevision < 1 || int64(req.DraftRevision) >= domain.MaxRevision {
		writeError(w, 422, "validation_failed", "草稿 revision 无效。")
		return
	}
	if err := req.Settings.Validate(int(s.config.Limits.MaxRequestDuration.Seconds())); err != nil {
		s.managementError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	draft, err := s.repo.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		// Older settings clients do not know this field. Their saves must not
		// silently shorten an administrator's existing retention policy.
		if req.Settings.RequestLogRetentionDays == nil {
			req.Settings.RequestLogRetentionDays = c.Settings.RequestLogRetentionDays
		}
		if err := domain.ValidateLegacyRuleTransition(c.Settings.ErrorRules, req.Settings.ErrorRules); err != nil {
			return nil, err
		}
		for _, ch := range c.Channels {
			effective := req.Settings
			if ch.AttemptPolicy != nil {
				effective.AttemptPolicy = *ch.AttemptPolicy
			}
			effective.Timeouts = ch.Timeouts.Resolve(effective.Timeouts)
			if err := effective.Validate(int(s.config.Limits.MaxRequestDuration.Seconds())); err != nil {
				return nil, err
			}
		}
		c.Settings = req.Settings
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		s.managementError(w, err)
		return
	}
	data(w, draft)
}
