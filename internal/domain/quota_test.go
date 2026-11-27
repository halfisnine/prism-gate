package domain

import "testing"

func TestQuotaRulesBoundedRE2(t *testing.T) {
	valid := QuotaRule{ID: "account_exhausted", Enabled: true, Message: "^Account funds exhausted: [0-9.]+$", Regex: true, Reason: "balance"}
	if _, err := CompileQuotaRules([]QuotaRule{valid}); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"quota", "balance", "^quota.*", "^balance.*", ".*insufficient.*", "^Account funds exhausted: (a{1000}){1000}", "^Account funds exhausted: (?=script)", "^Account funds exhausted: (x)\\1"} {
		r := valid
		r.Message = pattern
		if _, err := CompileQuotaRules([]QuotaRule{r}); err == nil {
			t.Fatalf("accepted unsafe/broad %q", pattern)
		}
	}
	if _, err := CompileQuotaRules([]QuotaRule{valid, valid}); err == nil {
		t.Fatal("duplicate id")
	}
	rules := make([]QuotaRule, 17)
	if _, err := CompileQuotaRules(rules); err == nil {
		t.Fatal("unbounded rules")
	}
}
