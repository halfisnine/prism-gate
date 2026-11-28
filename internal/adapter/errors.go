// Package adapter owns downstream-specific error interpretation. It never changes
// Key state or chooses an upstream response.
package adapter

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strconv"
	"strings"
)

const MaxErrorBytes = 32 << 10
const MaxFieldBytes = 4096

type Classification struct {
	Category string            `json:"category"`
	RuleID   string            `json:"rule_id,omitempty"`
	Reason   string            `json:"reason,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}
type errorNode struct {
	Code    json.RawMessage `json:"code"`
	Type    string          `json:"type"`
	Message string          `json:"message"`
	Status  string          `json:"status"`
}
type envelope struct {
	Type     string          `json:"type"`
	Code     json.RawMessage `json:"code"`
	Message  string          `json:"message"`
	Error    *errorNode      `json:"error"`
	Response struct {
		Error *errorNode `json:"error"`
	} `json:"response"`
	Data struct {
		Error *errorNode `json:"error"`
	} `json:"data"`
}

// Bounded complete JSON only. Oversized/compressed/malformed evidence never
// authorizes auto-disable. Native error events and nested response/data errors
// use the same adapter-specific evidence rules.
func Classify(kind domain.Adapter, status int, raw []byte, rules []domain.CompiledQuotaRule) Classification {
	result := Classification{Category: "provider_error"}
	if status < 400 {
		result.Category = "success"
	}
	if status == 401 || status == 403 {
		result.Category = "auth_error"
	}
	if status == 429 {
		result = Classification{Category: "rate_limited", RuleID: "http.rate_limit.v1", Reason: "http_status", Evidence: map[string]string{"http.status": "429"}}
	}
	if status == 408 {
		result.Category = "timeout"
	}
	if status == 502 || status == 503 || status == 504 {
		result = Classification{Category: "temporary_unavailable", RuleID: "http.temporary.v1", Reason: "http_status", Evidence: map[string]string{"http.status": strconv.Itoa(status)}}
	}
	if len(raw) > MaxErrorBytes {
		return result
	}
	var e envelope
	if json.Unmarshal(raw, &e) != nil {
		return result
	}
	n, path := e.Error, "error"
	if n == nil {
		n, path = e.Response.Error, "response.error"
	}
	if n == nil {
		n, path = e.Data.Error, "data.error"
	}
	if n == nil && e.Type == "error" {
		n = &errorNode{Code: e.Code, Message: e.Message}
		path = "event"
	}
	if n == nil {
		if status < 400 {
			result.Category = "success"
		}
		return result
	}
	if status < 400 {
		result.Category = "provider_error"
	}
	code := ""
	_ = json.Unmarshal(n.Code, &code)
	if len(code) > 128 || len(n.Type) > 128 || len(n.Message) > MaxFieldBytes {
		return result
	}
	evidence := map[string]string{"http.status": strconv.Itoa(status), path + ".code": code, path + ".type": n.Type, path + ".message": n.Message}
	result.Evidence = evidence
	msg := strings.ToLower(n.Message)
	quota := func(id, reason string) Classification {
		return Classification{Category: "quota_insufficient", RuleID: id, Reason: reason, Evidence: evidence}
	}
	// Never infer a balance failure from an absent subscription or an internal
	// reservation error, even though certain NewAPI versions reuse quota codes.
	missing := strings.Contains(msg, "no active subscription") || strings.Contains(msg, "subscription is not configured")
	if missing {
		return result
	}
	if kind == domain.NewAPI && (status == 200 || status == 403 || status == 429) {
		if code == "pre_consume_token_quota_failed" && strings.HasPrefix(msg, "token quota is not enough, token remain quota:") && strings.Contains(msg, ", need quota:") {
			return quota("newapi.token_preconsume.v1", "preconsume")
		}
		if code == "insufficient_user_quota" {
			if strings.HasPrefix(msg, "not enough quota to pre-consume for this request:") || strings.HasPrefix(msg, "预扣费额度失败, 用户剩余额度:") {
				return quota("newapi.wallet_preconsume.v1", "preconsume")
			}
			if strings.HasPrefix(msg, "insufficient user quota, remaining quota:") || strings.HasPrefix(msg, "用户额度不足, 剩余额度:") || msg == "wallet quota insufficient" {
				return quota("newapi.wallet.v1", "balance")
			}
			if subscriptionInsufficient(msg) {
				return quota("newapi.subscription.v1", "balance")
			}
		}
	}
	for _, c := range rules {
		r := c.Rule
		if !r.Enabled || !intMatch(r.Statuses, status) || !stringMatch(r.Codes, code) {
			continue
		}
		if c.Pattern != nil && c.Pattern.MatchString(n.Message) || c.Pattern == nil && n.Message == r.Message {
			return quota("channel."+r.ID, r.Reason)
		}
	}
	// Explicit structured semantic evidence overrides broad HTTP status classes.
	// Stop classes have priority if structured fields disagree with one another.
	for _, group := range []string{"stop", "switch"} {
		for _, value := range []string{code, n.Type, n.Status} {
			semantic := strings.ToLower(value)
			category := ""
			switch semantic {
			case "invalid_api_key", "authentication_error", "permission_denied", "unauthenticated", "permission_error":
				category = "auth_error"
			case "invalid_request_error", "invalid_argument", "context_length_exceeded", "content_policy_violation", "content_filter", "safety":
				category = "request_error"
			case "rate_limit_error", "rate_limit_exceeded", "resource_exhausted":
				if group == "switch" {
					category = "rate_limited"
				}
			case "overloaded_error", "service_unavailable", "unavailable":
				if group == "switch" {
					category = "temporary_unavailable"
				}
			case "model_not_found", "model_not_available", "model_unavailable":
				if group == "switch" {
					category = "model_unavailable"
				}
			}
			if category != "" {
				result.Category = category
				result.RuleID = string(kind) + ".semantic.v1"
				result.Reason = semantic
				return result
			}
		}
	}
	return result
}
func intMatch(values []int, v int) bool {
	if len(values) == 0 {
		return true
	}
	for _, x := range values {
		if x == v {
			return true
		}
	}
	return false
}
func stringMatch(values []string, v string) bool {
	if len(values) == 0 {
		return true
	}
	for _, x := range values {
		if x == v {
			return true
		}
	}
	return false
}

func subscriptionInsufficient(msg string) bool {
	const prefix = ": subscription quota insufficient, need="
	i := strings.LastIndex(msg, prefix)
	if i < 0 {
		return false
	}
	n, err := strconv.ParseInt(msg[i+len(prefix):], 10, 64)
	return err == nil && n > 0
}
