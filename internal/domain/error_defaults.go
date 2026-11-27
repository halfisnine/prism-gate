package domain

func DefaultErrorRules() []ErrorRule {
	rules := []ErrorRule{
		{ID: "builtin_quota", Name: "欠费最终失败", Builtin: "quota", Source: "downstream", Match: ErrorMatch{Category: "quota"}, Response: RuleResponse{"当前服务暂不可用，请稍后重试。"}},
		{ID: "downstream_auth", Name: "下游鉴权失败", Source: "downstream", Match: ErrorMatch{Statuses: []int{401}}, Response: RuleResponse{"下游认证异常，请联系管理员。"}},
		{ID: "model_code", Name: "模型不可用（错误码）", Source: "downstream", Match: ErrorMatch{Codes: []string{"model_not_found"}}, Response: RuleResponse{"当前模型暂不可用，请稍后重试。"}},
		{ID: "model_text", Name: "模型不可用（正文）", Source: "downstream", Match: ErrorMatch{Contains: []string{"no available channel for model", "model not found"}}, Response: RuleResponse{"当前模型暂不可用，请稍后重试。"}},
		{ID: "rate_limited", Name: "请求频率过高", Source: "downstream", Match: ErrorMatch{Statuses: []int{429}}, Response: RuleResponse{"当前请求较多，请稍后重试。"}},
		{ID: "request_timeout", Name: "请求总超时", Source: "local", Match: ErrorMatch{LocalReasons: []string{"total_timeout"}}, Response: RuleResponse{"请求处理超时，请稍后重试。"}},
		{ID: "no_keys", Name: "没有可用Key", Source: "local", Match: ErrorMatch{LocalReasons: []string{"no_available_key"}}, Response: RuleResponse{"当前没有可用的服务凭证，请联系管理员。"}},
	}
	for i := range rules {
		rules[i].Enabled = true
	}
	return rules
}
func ValidateGlobalErrorRules(rules []ErrorRule) error {
	if err := ValidateErrorRules(rules); err != nil {
		return err
	}
	count := 0
	for _, r := range rules {
		if r.Builtin == "quota" {
			count++
		}
		if r.ID == "builtin_quota" && r.Builtin != "quota" {
			return Invalid("error_rules", "builtin_required")
		}
	}
	if count != 1 {
		return Invalid("error_rules", "builtin_required")
	}
	return nil
}
func ValidateChannelErrorRules(rules []ErrorRule) error {
	if err := ValidateErrorRules(rules); err != nil {
		return err
	}
	for _, r := range rules {
		if r.Builtin != "" || r.ID == "builtin_quota" {
			return Invalid("error_rules", "channel_builtin_forbidden")
		}
	}
	return nil
}

// The compatibility allowance is established by legacy decoding, never by an
// administrator's submitted settings. Removing it is irreversible for that draft.
func ValidateLegacyRuleTransition(previous, next []ErrorRule) error {
	allowed := false
	for _, r := range previous {
		allowed = allowed || r.Builtin == "quota" && r.LegacyExtraSlot
	}
	for _, r := range next {
		if r.LegacyExtraSlot && !allowed {
			return Invalid("error_rules", "legacy_slot_read_only")
		}
	}
	return nil
}
