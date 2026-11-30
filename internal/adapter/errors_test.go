package adapter

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"os"
	"strings"
	"testing"
)

func TestVersionedErrorSamples(t *testing.T) {
	raw, err := os.ReadFile("testdata/errors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Source, Provenance string
		Synthetic, Supplement    bool
		Adapter                  domain.Adapter
		Status                   int
		Body                     json.RawMessage
		Category, Reason         string
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Source == "" || tc.Provenance == "" {
				t.Fatal("missing provenance")
			}
			rules, compileErr := domain.CompileQuotaRules(domain.DefaultQuotaRules(tc.Adapter))
			if compileErr != nil {
				t.Fatal(compileErr)
			}
			if tc.Supplement {
				rules, err = domain.CompileQuotaRules([]domain.QuotaRule{{ID: "key_empty", Enabled: true, Codes: []string{"key_budget_empty"}, Message: "Key allowance depleted permanently", Reason: "key_quota"}})
				if err != nil {
					t.Fatal(err)
				}
			}
			c := Classify(tc.Adapter, tc.Status, tc.Body, rules)
			if c.Category != tc.Category || c.Reason != tc.Reason {
				t.Fatalf("%+v expected %s/%s", c, tc.Category, tc.Reason)
			}
			if c.Category == "quota_insufficient" && (c.RuleID == "" || len(c.Evidence) == 0) {
				t.Fatal("no evidence", c)
			}
		})
	}
}
func TestSupplementAndNativeProtocolPositions(t *testing.T) {
	rules, err := domain.CompileQuotaRules([]domain.QuotaRule{{ID: "funds", Enabled: true, Statuses: []int{200, 403}, Message: "^Account funds exhausted: [0-9.]+$", Regex: true, Reason: "balance"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"type":"error","error":{"type":"permission_error","message":"Account funds exhausted: 0.12"}}`,
		`{"error":{"code":403,"status":"PERMISSION_DENIED","message":"Account funds exhausted: 0.12"}}`,
		`{"response":{"error":{"code":"x","message":"Account funds exhausted: 0.12"}}}`,
	} {
		c := Classify(domain.Sub2API, 403, []byte(raw), rules)
		if c.Category != "quota_insufficient" {
			t.Fatal(c)
		}
	}
	for _, raw := range []string{`{"error":{"message":"quota"}}`, `{"choices":[{"message":{"content":"Account funds exhausted: 0.12"}}]}`, `{"error":{"message":"Account funds exhausted: 0.12"},"padding":"` + strings.Repeat("x", MaxErrorBytes) + `"}`, `{"error":{"message":"Account funds exhausted: 0.12"}`, `{"error":{"message":"` + strings.Repeat("x", MaxFieldBytes+1) + `"}}`} {
		if c := Classify(domain.Sub2API, 403, []byte(raw), rules); c.Category == "quota_insufficient" {
			t.Fatal("unsafe evidence", c)
		}
	}
	if c := Classify(domain.Sub2API, 500, []byte(`{"error":{"message":"Account funds exhausted: 0.12"}}`), rules); c.Category == "quota_insufficient" {
		t.Fatal("status ignored")
	}
}

func TestFailoverStructuredSemanticsOverrideStatus(t *testing.T) {
	for _, tc := range []struct {
		status         int
		body, category string
	}{
		{503, `{"error":{"code":"opaque","type":"invalid_request_error","message":"bad"}}`, "request_error"},
		{503, `{"error":{"code":"model_not_found","type":"authentication_error","message":"auth"}}`, "auth_error"},
		{200, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"rate"}}`, "rate_limited"},
		{200, `{"error":{"type":"overloaded_error","message":"busy"}}`, "temporary_unavailable"},
		{404, `{"error":{"message":"missing"}}`, "provider_error"},
		{504, `{"error":{"message":"upstream timeout"}}`, "temporary_unavailable"},
	} {
		c := Classify(domain.NewAPI, tc.status, []byte(tc.body), nil)
		if c.Category != tc.category {
			t.Fatal(tc, c)
		}
	}
}
