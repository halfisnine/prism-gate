package domain

import "strconv"

// DefaultQuotaRules is initialization data, never a runtime classification fallback.
func DefaultQuotaRules(kind Adapter) []QuotaRule {
	if kind != NewAPI {
		return []QuotaRule{}
	}
	rules := []QuotaRule{
		{ID: "preset_token_preconsume", Name: "Key 预扣额度不足", Codes: []string{"pre_consume_token_quota_failed"}, Message: `^token quota is not enough, token remain quota:(?s:.*), need quota:`, Regex: true, Reason: "preconsume"},
		{ID: "preset_wallet_preconsume_en", Name: "账户预扣额度不足（英文）", Message: `^not enough quota to pre-consume for this request:`, Regex: true, Reason: "preconsume"},
		{ID: "preset_wallet_preconsume_zh", Name: "账户预扣额度不足（中文）", Message: `^预扣费额度失败, 用户剩余额度:`, Regex: true, Reason: "preconsume"},
		{ID: "preset_wallet_en", Name: "账户余额不足（英文）", Message: `^insufficient user quota, remaining quota:`, Regex: true, Reason: "balance"},
		{ID: "preset_wallet_zh", Name: "账户余额不足（中文）", Message: `^用户额度不足, 剩余额度:`, Regex: true, Reason: "balance"},
		{ID: "preset_wallet", Name: "账户余额不足", Message: `wallet quota insufficient`, Reason: "balance"},
		{ID: "preset_subscription", Name: "订阅额度不足", Message: `^(?s:.*): subscription quota insufficient, need=(?P<need>[+-]?[0-9]+)$`, Regex: true, PositiveCapture: "need", Reason: "balance"},
	}
	for i := range rules {
		rules[i].Enabled = true
		rules[i].IgnoreCase = true
		rules[i].Preset = true
		rules[i].Statuses = []int{200, 403, 429}
		if len(rules[i].Codes) == 0 {
			rules[i].Codes = []string{"insufficient_user_quota"}
		}
	}
	return rules
}

func MigrateQuotaRules(kind Adapter, existing []QuotaRule) []QuotaRule {
	used := map[string]bool{}
	for _, r := range existing {
		used[r.ID] = true
	}
	defaults := DefaultQuotaRules(kind)
	for i := range defaults {
		base := defaults[i].ID
		for n := 2; used[defaults[i].ID]; n++ {
			defaults[i].ID = base + "_" + strconv.Itoa(n)
		}
		used[defaults[i].ID] = true
	}
	// Legacy built-ins ran before supplemental rules.
	return append(defaults, existing...)
}
