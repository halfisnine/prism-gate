package adapter

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestQuotaRulesAreOnlyAuthority(t *testing.T) {
	raw := []byte(`{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`)
	defaults := domain.DefaultQuotaRules(domain.NewAPI)
	cases := []struct {
		name  string
		rules []domain.QuotaRule
		want  bool
	}{{"defaults", defaults, true}, {"deleted", []domain.QuotaRule{}, false}, {"nil", nil, false}}
	disabled := domain.DefaultQuotaRules(domain.NewAPI)
	for i := range disabled {
		disabled[i].Enabled = false
	}
	cases = append(cases, struct {
		name  string
		rules []domain.QuotaRule
		want  bool
	}{"disabled", disabled, false})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := domain.CompileQuotaRules(tc.rules)
			if err != nil {
				t.Fatal(err)
			}
			c := Classify(domain.NewAPI, 403, raw, rules)
			if (c.Category == "quota_insufficient") != tc.want {
				t.Fatal(c)
			}
		})
	}
}
func TestSubscriptionPositiveCaptureAndSafety(t *testing.T) {
	rules, err := domain.CompileQuotaRules(domain.DefaultQuotaRules(domain.NewAPI))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"1", "+1", "0001", "9223372036854775807", "0", "-1", "9223372036854775808", "1x", ""} {
		message := "arbitrary prefix: subscription quota insufficient, need=" + v
		raw, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "insufficient_user_quota", "message": message}})
		c := Classify(domain.NewAPI, 403, raw, rules)
		want := v == "1" || v == "+1" || v == "0001" || v == "9223372036854775807"
		if (c.Category == "quota_insufficient") != want {
			t.Fatal(v, c)
		}
	}
	r := domain.QuotaRule{ID: "guard", Enabled: true, Message: "^Account funds exhausted:.*", Regex: true, Reason: "balance"}
	for _, pattern := range []string{"^(Account funds exhausted:)?quota", "^Account funds exhausted:|x", "^(Account funds exhausted:)*quota"} {
		r.Message = pattern
		if _, err := domain.CompileQuotaRules([]domain.QuotaRule{r}); err == nil {
			t.Fatal("optional evidence accepted", pattern)
		}
	}
	for _, msg := range []string{"wallet quota insufficient no active subscription", strings.Repeat("x", MaxFieldBytes+1)} {
		raw, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "insufficient_user_quota", "message": msg}})
		if Classify(domain.NewAPI, 403, raw, rules).Category == "quota_insufficient" {
			t.Fatal(msg)
		}
	}
}
