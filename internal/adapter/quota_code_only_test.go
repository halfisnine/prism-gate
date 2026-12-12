package adapter

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestQuotaCodeOnlyClassification(t *testing.T) {
	base := domain.QuotaRule{ID: "trusted_billing", Enabled: true, Statuses: []int{403, 429}, Codes: []string{"wallet_empty", "key_allowance_empty"}, Reason: "balance"}
	cases := []struct {
		name, body string
		status     int
		change     func(*domain.QuotaRule)
		want       bool
	}{
		{"message omitted", `{"error":{"code":"wallet_empty"}}`, 403, nil, true},
		{"message changed", `{"error":{"code":"wallet_empty","message":"服务商更新了提示"}}`, 403, nil, true},
		{"alternative code and status", `{"error":{"code":"key_allowance_empty","message":"Other wording"}}`, 429, nil, true},
		{"nested error", `{"response":{"error":{"code":"wallet_empty"}}}`, 403, nil, true},
		{"wrong code", `{"error":{"code":"rate_limit_exceeded","message":"wallet quota insufficient"}}`, 403, nil, false},
		{"exact code", `{"error":{"code":"WALLET_EMPTY"}}`, 403, nil, false},
		{"no code", `{"error":{"message":"wallet quota insufficient"}}`, 403, nil, false},
		{"wrong status", `{"error":{"code":"wallet_empty"}}`, 500, nil, false},
		{"status omitted", `{"error":{"code":"wallet_empty"}}`, 500, func(r *domain.QuotaRule) { r.Statuses = nil }, true},
		{"disabled", `{"error":{"code":"wallet_empty"}}`, 403, func(r *domain.QuotaRule) { r.Enabled = false }, false},
		{"optional message still ANDed", `{"error":{"code":"wallet_empty","message":"different message"}}`, 403, func(r *domain.QuotaRule) { r.Message = "wallet quota insufficient" }, false},
		{"message AND code", `{"error":{"code":"wallet_empty","message":"wallet quota insufficient"}}`, 403, func(r *domain.QuotaRule) { r.Message = "wallet quota insufficient" }, true},
		{"malformed", `{"error":{"code":"wallet_empty"}`, 403, nil, false},
		{"success without error envelope", `{"code":"wallet_empty"}`, 200, nil, false},
		{"subscription guard", `{"error":{"code":"wallet_empty","message":"no active subscription"}}`, 403, nil, false},
		{"oversize message", `{"error":{"code":"wallet_empty","message":"` + strings.Repeat("x", MaxFieldBytes+1) + `"}}`, 403, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			if tc.change != nil {
				tc.change(&r)
			}
			rules, err := domain.CompileQuotaRules([]domain.QuotaRule{r})
			if err != nil {
				t.Fatal(err)
			}
			got := Classify(domain.NewAPI, tc.status, []byte(tc.body), rules)
			if (got.Category == "quota_insufficient") != tc.want {
				t.Fatalf("want quota=%v got=%+v", tc.want, got)
			}
			if tc.want && (got.RuleID != "channel.trusted_billing" || got.Reason != "balance") {
				t.Fatal(got)
			}
		})
	}
}
