package domain

import "testing"

func TestQuotaCodeOnlyValidation(t *testing.T) {
	base := QuotaRule{ID: "trusted_billing", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "balance"}
	cases := []struct {
		name   string
		change func(*QuotaRule)
		valid  bool
	}{
		{"code only", func(r *QuotaRule) {}, true},
		{"code and status", func(r *QuotaRule) { r.Statuses = []int{403} }, true},
		{"unused regex mode", func(r *QuotaRule) { r.Regex = true }, true},
		{"no evidence", func(r *QuotaRule) { r.Codes = nil }, false},
		{"status only", func(r *QuotaRule) { r.Codes = nil; r.Statuses = []int{403, 429} }, false},
		{"empty code", func(r *QuotaRule) { r.Codes = []string{""} }, false},
		{"spaces message", func(r *QuotaRule) { r.Message = "            " }, false},
		{"short message still rejected", func(r *QuotaRule) { r.Message = "quota" }, false},
		{"broad regex still rejected", func(r *QuotaRule) { r.Message = "^quota.*"; r.Regex = true }, false},
		{"capture needs a message", func(r *QuotaRule) { r.Regex = true; r.PositiveCapture = "need" }, false},
		{"message only", func(r *QuotaRule) { r.Codes = nil; r.Message = "wallet quota insufficient" }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.change(&r)
			compiled, err := CompileQuotaRules([]QuotaRule{r})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if tc.valid && r.Message == "" && !compiled[0].MatchesMessage("any provider message") {
				t.Fatal("empty message condition was not skipped")
			}
		})
	}
	if (CompiledQuotaRule{Rule: QuotaRule{}}).MatchesMessage("anything") {
		t.Fatal("unconstrained rule matched")
	}
}
