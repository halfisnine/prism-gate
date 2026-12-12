package domain

func ValidQuotaMode(mode string) bool {
	return mode == "" || mode == "local" || mode == "inherit" || mode == "disabled"
}

func CompileGlobalQuotaRules(groups map[Adapter][]QuotaRule) (map[Adapter][]CompiledQuotaRule, error) {
	out := map[Adapter][]CompiledQuotaRule{}
	for kind, rules := range groups {
		if !ValidAdapter(kind) {
			return nil, Invalid("global_quota_rules", "invalid_adapter")
		}
		compiled, err := CompileQuotaRules(rules)
		if err != nil {
			return nil, err
		}
		for i := range compiled {
			compiled[i].Origin = "global"
		}
		out[kind] = compiled
	}
	return out, nil
}

// Global patterns may be shared by every channel of one adapter in a snapshot.
// Append to a fresh local slice, never mutate the shared global rules.
func MergeQuotaRules(ch Channel, global []CompiledQuotaRule) ([]CompiledQuotaRule, error) {
	if !ValidQuotaMode(ch.QuotaMode) {
		return nil, Invalid("quota_mode", "invalid")
	}
	local, err := CompileQuotaRules(ch.QuotaRules)
	if err != nil {
		return nil, err
	}
	if ch.QuotaMode == "disabled" {
		return nil, nil
	}
	for i := range local {
		local[i].Origin = "channel"
	}
	if ch.QuotaMode == "inherit" {
		local = append(local, global...)
	}
	return local, nil
}
func CompileEffectiveQuotaRules(ch Channel, settings Settings) ([]CompiledQuotaRule, error) {
	groups, err := CompileGlobalQuotaRules(settings.GlobalQuotaRules)
	if err != nil {
		return nil, err
	}
	return MergeQuotaRules(ch, groups[ch.Adapter])
}
