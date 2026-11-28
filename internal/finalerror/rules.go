// Package finalerror resolves the one terminal cause without affecting retry or Key state.
package finalerror

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/jsonfield"
	"strings"
	"unicode/utf8"
)

const MatchBytes = 32 << 10
const RecordBytes = 64 << 10

// Error is created once at termination. Body contains original error bytes;
// matcher never uses the generated response or an earlier attempt.
type Error struct {
	Source      string `json:"source"`
	Category    string `json:"category"`
	Attempt     int    `json:"attempt"`
	Status      int    `json:"status"`
	Code        string `json:"code"`
	Body        string `json:"body"`
	LocalReason string `json:"local_reason"`
	Incomplete  bool   `json:"incomplete"`
}
type Result struct {
	RuleID             string `json:"rule_id"`
	RuleName           string `json:"rule_name"`
	Origin             string `json:"origin"`
	Reason             string `json:"reason"`
	Status             int    `json:"status"`
	Body               string `json:"body"`
	Passthrough        bool   `json:"passthrough"`
	MatchBodyTruncated bool   `json:"match_body_truncated"`
}
type PreviewRequest struct {
	Protocol domain.Protocol       `json:"protocol"`
	Error    Error                 `json:"error"`
	Global   []domain.ErrorRule    `json:"global_rules"`
	Channel  []domain.ErrorRule    `json:"channel_rules"`
	Quota    *domain.QuotaResponse `json:"quota_override"`
}

func Prefix(body string, limit int) (string, bool) {
	n := len(body)
	if n > limit {
		n = limit
	}
	i := 0
	for i < n {
		r, size := utf8.DecodeRuneInString(body[i:n])
		if r == utf8.RuneError && size == 1 {
			break
		}
		i += size
	}
	return body[:i], i < len(body)
}

type compiledRule struct {
	rule     domain.ErrorRule
	contains []string
}
type CompiledRules struct{ rules []compiledRule }

func Compile(rules []domain.ErrorRule) CompiledRules {
	out := CompiledRules{rules: make([]compiledRule, 0, len(rules))}
	for _, r := range rules {
		c := compiledRule{rule: r}
		for _, v := range r.Match.Contains {
			c.contains = append(c.contains, strings.ToLower(v))
		}
		out.rules = append(out.rules, c)
	}
	return out
}
func Resolve(p domain.Protocol, err Error, global, channel []domain.ErrorRule, q *domain.QuotaResponse) Result {
	return ResolveCompiled(p, err, Compile(global), Compile(channel), q)
}
func ResolveCompiled(p domain.Protocol, err Error, global, channel CompiledRules, q *domain.QuotaResponse) Result {
	if err.Source == "inbound" || err.Source == "association" {
		return Result{Status: err.Status, Body: err.Body, Passthrough: true, Reason: "outside_scope"}
	}
	// Exhaustion belongs to the public model, never to the last failed channel.
	if err.Source == "local" && err.LocalReason == "routing_exhausted" {
		channel = CompiledRules{}
	}
	window, truncated := Prefix(err.Body, MatchBytes)
	window = strings.ToLower(window)
	result := Result{Status: err.Status, Reason: "no_match", MatchBodyTruncated: truncated || err.Incomplete}
	rewrite := func(id, name, origin, message string) Result {
		result.RuleID, result.RuleName, result.Origin = id, name, origin
		result.Status = 503
		result.Body = Envelope(p, id, message)
		if err.Source == "local" && err.LocalReason == "routing_exhausted" {
			result.Body = envelope(p, "gateway_routing_exhausted", message, 503)
		}
		result.Reason = "matched"
		return result
	}
	if err.Source == "downstream" && err.Category == "quota" {
		if q != nil {
			if q.Enabled {
				return rewrite("builtin_quota", "渠道欠费覆盖", "channel_override", q.Message)
			}
			result.Reason = "channel_quota_disabled"
			return fallback(p, err, result)
		}
		enabled := false
		for _, c := range global.rules {
			r := c.rule
			if r.Builtin == "quota" {
				enabled = r.Enabled
			}
		}
		if !enabled {
			result.Reason = "global_quota_disabled"
			return fallback(p, err, result)
		}
	}
	for i, rules := range []CompiledRules{channel, global} {
		for _, c := range rules.rules {
			r := c.rule
			if matches(c, err, window) {
				origin := "channel"
				if i == 1 {
					origin = "global"
				}
				return rewrite(r.ID, r.Name, origin, r.Response.Message)
			}
		}
	}
	return fallback(p, err, result)
}
func matches(c compiledRule, e Error, window string) bool {
	r := c.rule
	if !r.Enabled || r.Source != e.Source {
		return false
	}
	m := r.Match
	if e.Source == "local" {
		return containsValue(m.LocalReasons, e.LocalReason)
	}
	if m.Category != "" && m.Category != e.Category {
		return false
	}
	if len(m.Statuses) > 0 {
		found := false
		for _, s := range m.Statuses {
			found = found || s == e.Status
		}
		if !found {
			return false
		}
	}
	if len(m.Codes) > 0 && (e.Code == "" || !containsValue(m.Codes, e.Code)) {
		return false
	}
	if len(m.Contains) > 0 {
		found := false
		for _, v := range c.contains {
			found = found || strings.Contains(window, v)
		}
		if !found {
			return false
		}
	}
	return true
}
func containsValue(vs []string, v string) bool {
	for _, s := range vs {
		if s == v {
			return true
		}
	}
	return false
}
func Envelope(p domain.Protocol, id, message string) string { return envelope(p, id, message, 503) }
func envelope(p domain.Protocol, id, message string, status int) string {
	code := "rule_" + id
	if id == "gateway_routing_exhausted" {
		code = "model_unavailable"
	}
	if id == "builtin_quota" {
		code = "quota_exhausted"
	}
	if strings.HasPrefix(id, "gateway_") && id != "gateway_routing_exhausted" {
		code = id
	}
	var value any
	switch p {
	case domain.Messages:
		value = map[string]any{"type": "error", "error": map[string]any{"type": "api_error", "message": message, "code": code}}
	case domain.Gemini:
		value = map[string]any{"error": map[string]any{"code": status, "status": geminiStatus(status), "message": message, "details": []any{map[string]any{"reason": code}}}}
	default:
		value = map[string]any{"error": map[string]any{"type": "server_error", "code": code, "message": message, "param": nil}}
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}
func NativeError(p domain.Protocol, raw string) bool {
	b := []byte(raw)
	if !utf8.ValidString(raw) || !json.Valid(b) {
		return false
	}
	node, ok := jsonfield.Field(b, "error")
	if !ok && p == domain.Responses {
		response, found := jsonfield.Field(b, "response")
		if found {
			node, ok = jsonfield.Field(response, "error")
		}
	}
	if !ok && p == domain.Responses {
		kind, _ := jsonfield.Field(b, "type")
		if string(kind) == `"error"` {
			node = b
			ok = true
		}
	}
	if !ok {
		return false
	}
	message, ok := jsonfield.Field(node, "message")
	if !ok || len(message) == 0 || message[0] != '"' {
		return false
	}
	if p == domain.Messages {
		kind, _ := jsonfield.Field(b, "type")
		t, _ := jsonfield.Field(node, "type")
		return string(kind) == `"error"` && len(t) > 2 && t[0] == '"'
	}
	if p == domain.Gemini {
		code, _ := jsonfield.Field(node, "code")
		status, _ := jsonfield.Field(node, "status")
		var n int
		return json.Unmarshal(code, &n) == nil && n >= 100 && len(status) > 2 && status[0] == '"'
	}
	return true
}
func fallback(p domain.Protocol, e Error, r Result) Result {
	if e.Source == "local" {
		if e.LocalReason == "routing_exhausted" {
			r.Status = 503
			r.Body = envelope(p, "gateway_routing_exhausted", "当前模型暂时不可用，请稍后重试。", 503)
			return r
		}
		messages := map[string]string{"total_timeout": "请求处理超时，请稍后重试。", "no_available_key": "当前没有可用Key。", "connect_failed": "无法连接下游服务。", "internal_error": "网关内部错误。"}
		statuses := map[string]int{"total_timeout": 504, "no_available_key": 503, "connect_failed": 502, "internal_error": 500}
		r.Status = statuses[e.LocalReason]
		if e.Status >= 500 && e.Status <= 599 {
			r.Status = e.Status
		}
		if r.Status == 0 {
			r.Status = 500
		}
		message := messages[e.LocalReason]
		if e.Body != "" {
			fragment, t := Prefix(e.Body, RecordBytes)
			message += ": " + fragment
			r.MatchBodyTruncated = r.MatchBodyTruncated || t || e.Incomplete
		}
		r.Body = envelope(p, "gateway_"+e.LocalReason, message, r.Status)
		return r
	}
	if !e.Incomplete && NativeError(p, e.Body) {
		r.Passthrough = true
		r.Body = e.Body
		return r
	}
	message, t := Prefix(e.Body, RecordBytes)
	r.MatchBodyTruncated = r.MatchBodyTruncated || t
	r.Body = envelope(p, "downstream_error", message, r.Status)
	return r
}

func (r PreviewRequest) Validate() error {
	if r.Protocol != domain.Chat && r.Protocol != domain.Responses && r.Protocol != domain.Messages && r.Protocol != domain.Gemini {
		return domain.Invalid("protocol", "invalid")
	}
	if err := domain.ValidateGlobalErrorRules(r.Global); err != nil {
		return err
	}
	if err := domain.ValidateChannelErrorRules(r.Channel); err != nil {
		return err
	}
	if len(r.Error.Body) > RecordBytes || len(r.Error.Code) > 256 || !utf8.ValidString(r.Error.Body) {
		return domain.Invalid("error", "too_large_or_invalid")
	}
	if r.Error.Source == "local" {
		if !containsValue([]string{"total_timeout", "no_available_key", "connect_failed", "internal_error", "routing_exhausted"}, r.Error.LocalReason) {
			return domain.Invalid("local_reason", "invalid")
		}
	} else if r.Error.Source != "downstream" || r.Error.Status < 100 || r.Error.Status > 599 || !containsValue([]string{"quota", "auth", "model", "rate_limit", "other"}, r.Error.Category) {
		return domain.Invalid("error", "invalid")
	}
	if r.Quota != nil && r.Quota.Enabled && (!utf8.ValidString(r.Quota.Message) || strings.TrimSpace(r.Quota.Message) == "" || len(r.Quota.Message) > 1024) {
		return domain.Invalid("quota_override", "invalid")
	}
	return nil
}

func geminiStatus(status int) string {
	m := map[int]string{400: "INVALID_ARGUMENT", 401: "UNAUTHENTICATED", 403: "PERMISSION_DENIED", 404: "NOT_FOUND", 429: "RESOURCE_EXHAUSTED", 500: "INTERNAL", 503: "UNAVAILABLE", 504: "DEADLINE_EXCEEDED"}
	if s := m[status]; s != "" {
		return s
	}
	return "UNKNOWN"
}
