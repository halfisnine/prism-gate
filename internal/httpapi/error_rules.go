package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"net/http"
	"strings"
)

func (s *Server) manageErrorRules(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {

	case "/api/admin/quota-rules/defaults":
		var req domain.QuotaDefaultsRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if !domain.ValidAdapter(req.Adapter) {
			s.managementError(w, domain.Invalid("adapter", "invalid"))
			return true
		}
		data(w, domain.DefaultQuotaRules(req.Adapter))
		return true
	case "/api/admin/quota-rules/preview":
		var req domain.QuotaPreviewRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if !domain.ValidAdapter(req.Adapter) || req.Status < 100 || req.Status > 599 || len(req.Body) > 64<<10 {
			s.managementError(w, domain.Invalid("quota_preview", "invalid"))
			return true
		}
		if req.Scope != "" && req.Scope != "global" {
			s.managementError(w, domain.Invalid("quota_preview", "invalid"))
			return true
		}
		channel := domain.Channel{Adapter: req.Adapter, QuotaRules: req.Rules, QuotaMode: req.QuotaMode}
		globals := req.GlobalRules
		if req.Scope == "global" {
			channel.QuotaRules = nil
			channel.QuotaMode = "inherit"
			globals = req.Rules
		}
		rules, err := domain.CompileEffectiveQuotaRules(channel, domain.Settings{GlobalQuotaRules: map[domain.Adapter][]domain.QuotaRule{req.Adapter: globals}})
		if err != nil {
			s.managementError(w, err)
			return true
		}
		result := domain.QuotaPreviewResult{Evidence: map[string]string{}, Explanation: "未命中欠费规则，不会因欠费停用 Key。后续行为仍由模型策略决定。"}
		if req.Incomplete {
			result.Explanation = "样本已截断或不完整，不能作为自动停用 Key 的依据。"
			data(w, result)
			return true
		}
		classification := adapter.Classify(req.Adapter, req.Status, []byte(req.Body), rules)
		if classification.Evidence != nil {
			result.Evidence = classification.Evidence
		}
		if classification.Category == "quota_insufficient" {
			result.Matched = true
			result.RuleScope, result.RuleID, _ = strings.Cut(classification.RuleID, ".")
			result.Reason = classification.Reason
			for _, compiled := range rules {
				rule := compiled.Rule
				if rule.ID == result.RuleID && compiled.Origin == result.RuleScope {
					result.RuleName = rule.Name
					if result.RuleName == "" {
						result.RuleName = rule.ID
					}
					break
				}
			}
			result.Explanation = "已确认欠费；实际请求中会按状态版本保护停用当前 Key。是否继续尝试由模型策略和请求状态决定；本次测试不修改状态。"
		}
		data(w, result)
		return true
	case "/api/admin/error-rules/new-id":
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			s.storageError(w)
			return true
		}
		data(w, map[string]string{"id": "rule_" + hex.EncodeToString(id[:])})
		return true
	case "/api/admin/error-rules/preview":
		var req finalerror.PreviewRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if err := req.Validate(); err != nil {
			s.managementError(w, err)
			return true
		}
		data(w, finalerror.Resolve(req.Protocol, req.Error, req.Global, req.Channel, req.Quota))
		return true
	}
	return false
}
