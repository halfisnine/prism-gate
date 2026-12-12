package adapter

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func expressionDocument(expr string) []byte {
	b, _ := json.Marshal(map[string]any{"success": true, "group_ratio": map[string]any{"default": "0.5"}, "data": []any{map[string]any{"model_name": "expr", "billing_mode": "tiered_expr", "billing_expr": expr, "model_price": 999, "model_ratio": 999, "enable_groups": []string{"default"}}}})
	return b
}
func TestExpressionPricingNormalizationAndCompatibility(t *testing.T) {
	for _, tc := range []struct{ expr, billing, input, output, read, write, request string }{
		{`tier("request", fixed(12))`, "request", "", "", "", "", "0.03"},
		{`fixed(0)`, "request", "", "", "", "", "0"},
		{`tier("base", p * 4 + c * 12 + cr * 0)`, "token", "0.01", "0.03", "0", "", ""},
		{`4*p + (c*12) + 5*cc + cc1h*5 + cc12h*5`, "token", "0.01", "0.03", "", "0.0125", ""},
		{`p * 0 + c * 12`, "token", "0", "0.03", "", "", ""},
		{`c * 12`, "token", "0", "0.03", "", "", ""},
		{`p * 012`, "token", "0.03", "0", "", "", ""},
		{`2 * (p + c) + p*2`, "token", "0.01", "0.005", "", "", ""},
		{`p * 4e0 + c * 1.2e1 + cc * 0`, "token", "0.01", "0.03", "", "0", ""},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := ParseNewAPIPricing(expressionDocument(tc.expr), pricingSource())
			if err != nil {
				t.Fatal(err)
			}
			p := got.Items[0]
			if p.Error != "" || string(p.BillingType) != tc.billing {
				t.Fatal(p)
			}
			vals := []*domain.Money{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.PerRequest}
			for i, want := range []string{tc.input, tc.output, tc.read, tc.write, tc.request} {
				if want == "" {
					if vals[i] != nil {
						t.Fatal(i, vals)
					}
				} else if vals[i] == nil || vals[i].String() != want {
					t.Fatal(i, want, vals)
				}
			}
		})
	}
	// Both encodings traverse the same group/display/channel conversion exactly once.
	source := pricingSource()
	source.DisplayMultiplier = domain.Money(3 * domain.MoneyScale)
	old, err := ParseNewAPIPricing([]byte(`{"success":true,"group_ratio":{"default":0.5},"data":[{"model_name":"old","quota_type":0,"model_ratio":2,"completion_ratio":3,"cache_ratio":0,"enable_groups":["default"]}]}`), source)
	if err != nil {
		t.Fatal(err)
	}
	modern, err := ParseNewAPIPricing(expressionDocument(`tier("base",p*4+c*12+cr*0)`), source)
	if err != nil {
		t.Fatal(err)
	}
	a, b := old.Items[0], modern.Items[0]
	if a.Input.String() != b.Input.String() || a.Output.String() != b.Output.String() || b.Input.String() != "0.03" || b.PagePrice.Input.String() != "6" {
		t.Fatal(a, b)
	}
}
func TestExpressionUnsupportedRowsNeverUseLegacyFallback(t *testing.T) {
	for _, expr := range []string{
		`tier("a",p*2)+tier("b",p*4)`, `p>100? p*4 : p*2`, `tier("a",p*2)*(1+0.5) > 1`,
		`p*2+img*4`, `p*2+ai*3`, `p*c`, `fixed(p)`, `p*2+fixed(1)`, `p*2+1`, `-p`, `p*-1`,
		`tier("a",p*2)+1`, `tier("a",p*2) trailing`, `tier("a",p*2)/*x*/`,
		`p*2+cc*3+cc1h*4`, `p*2+cc12h*3`, `tier("a",fixed(1))*(p>1?2:1)`,
		``, `fixed(NaN)`, `p*1e99`, `p*0x10`, `p*1_000`, `p/2`,
		`tier("base", p * (10000000000 * 10000000000) * 0.000000000001)`,
		`fixed(1 + 2)`, `p * (1 + 2)`, `fixed(9223372036854775808)`,
		`p*1e99*1e99*1e99*1e99*1e-99*1e-99*1e-99*1e-99`,
		strings.Repeat("(", 20) + "p" + strings.Repeat(")", 20), strings.Repeat("p+", 300) + "p", strings.Repeat(" ", 8193),
	} {
		t.Run(expr[:min(len(expr), 60)], func(t *testing.T) {
			out, err := ParseNewAPIPricing(expressionDocument(expr), pricingSource())
			if err != nil {
				t.Fatal(err)
			}
			p := out.Items[0]
			if p.Error == "" || p.Input != nil || p.Output != nil || p.PerRequest != nil || p.PagePrice != nil {
				t.Fatal("unsafe fallback", expr, p)
			}
		})
	}
}
func TestExpressionPrecisionAndMixedRows(t *testing.T) {
	for _, expr := range []string{`p*0.000000001`, `fixed(99999999999999999999999)`} {
		out, err := ParseNewAPIPricing(expressionDocument(expr), pricingSource())
		if err != nil {
			t.Fatal(err)
		}
		if out.Items[0].Error == "" {
			t.Fatal(out)
		}
	}
	var doc map[string]any
	json.Unmarshal(expressionDocument(`fixed(12)`), &doc)
	doc["data"] = append(doc["data"].([]any), map[string]any{"model_name": "old", "quota_type": 1, "model_price": 12, "enable_groups": []string{"default"}})
	raw, _ := json.Marshal(doc)
	out, err := ParseNewAPIPricing(raw, pricingSource())
	if err != nil || out.Items[0].Error != "" || out.Items[1].Error != "" || out.Items[0].PerRequest.String() != out.Items[1].PerRequest.String() {
		t.Fatal(out, err)
	}
}

func TestPricingIntegerStringsAreDecimal(t *testing.T) {
	for _, text := range []string{`012`, `"012"`, `12.0`, `12e0`} {
		value, err := pricingNumber([]byte(text))
		if err != nil || value.RatString() != "12" {
			t.Fatal(text, value, err)
		}
	}
}
