package adapter

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAudioSourcePricing(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		ratio                      int
		cache, input, output, read string
	}{
		{"neon", 900, "0.05", "9", "45", "0.45"},
		{"hydrogen", 450, "0.1", "4.5", "22.5", "0.45"},
		{"carbon", 600, "0.1", "6", "30", "0.6"},
		{"argon", 600, "0.1", "6", "30", "0.6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"success": true, "group_ratio": map[string]int{"default": 1}, "data": []any{map[string]any{"model_name": "[premium]gemini-4-" + tc.name, "quota_type": 0, "model_ratio": tc.ratio, "completion_ratio": 5, "cache_ratio": tc.cache, "audio_ratio": 1, "enable_groups": []string{"default"}}}})
			out, e := ParseNewAPIPricing(raw, pricingSource())
			if e != nil {
				t.Fatal(e)
			}
			p := out.Items[0]
			if p.Error != "" || p.BillingKind != "token" || p.Input.String() != tc.input || p.Output.String() != tc.output || p.CacheRead.String() != tc.read || p.AudioInput.String() != tc.input || p.AudioOutput != nil || p.CacheWrite != nil {
				t.Fatalf("unexpected prices: %+v", p)
			}
		})
	}
	for _, tc := range []struct {
		fields, input, output string
		invalid               bool
	}{
		{`"audio_ratio":0,"audio_completion_ratio":3`, "0", "0", false},
		{`"audio_ratio":2,"audio_completion_ratio":3`, "0.04", "0.12", false},
		{`"audio_completion_ratio":3`, "", "0.06", false},
		{`"audio_ratio":null`, "", "", false},
		{`"audio_ratio":-1`, "", "", true},
		{`"audio_ratio":"NaN"`, "", "", true},
		{`"audio_ratio":1e99`, "", "", true},
		{`"audio_ratio":0.000000001`, "", "", true},
		{`"audio_ratio":1,"audio_completion_ratio":"bad"`, "", "", true},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			raw := []byte(`{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"audio","quota_type":0,"model_ratio":2,"completion_ratio":3,"enable_groups":["default"],` + tc.fields + `}]}`)
			out, e := ParseNewAPIPricing(raw, pricingSource())
			if e != nil {
				t.Fatal(e)
			}
			p := out.Items[0]
			if tc.invalid {
				if p.Error == "" || p.Input != nil || p.AudioInput != nil || p.AudioOutput != nil {
					t.Fatal(p)
				}
				return
			}
			for i, v := range []*domain.Money{p.AudioInput, p.AudioOutput} {
				want := []string{tc.input, tc.output}[i]
				if want == "" {
					if v != nil {
						t.Fatal(p)
					}
				} else if v == nil || v.String() != want {
					t.Fatal(p)
				}
			}
		})
	}
	// Expression coefficients use the same channel conversion, never stale ratios.
	out, e := ParseNewAPIPricing(expressionDocument(`tier("base",p*4+c*12+ai*8+ao*0)`), pricingSource())
	if e != nil || out.Items[0].Error != "" || out.Items[0].AudioInput.String() != "0.02" || out.Items[0].AudioOutput.String() != "0" {
		t.Fatal(out, e)
	}
	out, e = ParseNewAPIPricing(expressionDocument(`p>10?ai*4:ai*2`), pricingSource())
	if e != nil || out.Items[0].Error != "" || out.Items[0].Tiered == nil || out.Items[0].Tiered.At(11).AudioInput.String() != "0.01" || out.Items[0].AudioInput != nil || out.Items[0].Input != nil {
		t.Fatal("tiered audio coefficients not preserved", out, e)
	}
}

func pricingSource() domain.PricingSource {
	one, _ := domain.ParseMoney("1")
	u, _ := domain.ParseMoney("200")
	return domain.PricingSource{Mode: "remote", URL: "https://example.test/api/pricing", Group: "default", UnitsPerCNY: u, DisplayMultiplier: one}
}
func TestNewAPIParsingGroupsCacheAndUnsupported(t *testing.T) {
	raw := []byte(`{"success":true,"group_ratio":{"default":0.5},"data":[{"model_name":"a","quota_type":1,"model_price":12,"enable_groups":["default"]},{"model_name":"b","quota_type":0,"model_ratio":2,"completion_ratio":3,"cache_ratio":0,"enable_groups":["default"]},{"model_name":"c","quota_type":0,"model_ratio":2,"completion_ratio":3,"billing_expr":"tier(...) ","enable_groups":["default"]},{"model_name":"audio","quota_type":0,"model_ratio":2,"completion_ratio":3,"audio_ratio":1,"enable_groups":["default"]}]}`)
	out, e := ParseNewAPIPricing(raw, pricingSource())
	if e != nil || len(out.Items) != 4 || out.Items[0].PerRequest.String() != "0.03" || out.Items[1].Input.String() != "0.01" || out.Items[1].Output.String() != "0.03" || out.Items[1].CacheRead == nil || *out.Items[1].CacheRead != 0 || out.Items[1].CacheWrite != nil || out.Items[2].Error == "" || out.Items[3].Error != "" || out.Items[3].AudioInput == nil || out.Items[3].AudioInput.String() != "0.01" {
		t.Fatal(out, e)
	}
	s := pricingSource()
	s.Group = "missing"
	out, e = ParseNewAPIPricing(raw, s)
	if e != nil || out.Items[0].Error == "" || out.Items[0].PerRequest != nil {
		t.Fatal(out, e)
	}
	for _, body := range []string{`<html>login</html>`, `{"success":false,"data":[]}`, `{"success":true,"data":[{"model_name":"a"},{"model_name":"a"}]}`, `{"success":true,"group_ratio":{"default":-1},"data":[]}`} {
		if _, e = ParseNewAPIPricing([]byte(body), pricingSource()); e == nil {
			t.Fatal(body)
		}
	}
}
func TestPricingClientBrowserHeadersAndNoRedirectLeak(t *testing.T) {
	received := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { received++ }))
	defer target.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != domain.BrowserUserAgent || r.Header.Get("Cookie") != "fake-session" || r.Header.Get("New-Api-User") != "123" {
			t.Errorf("headers not sent correctly")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, target.URL, 302)
			return
		}
		w.Write([]byte(`{"success":true,"data":[],"group_ratio":{"default":1}}`))
	}))
	defer src.Close()
	client := NewToolClient()
	defer client.Close()
	s := pricingSource()
	s.URL = src.URL
	if _, e := client.FetchPricing(context.Background(), s, map[string]string{"Cookie": "fake-session", "new-api-user": "123"}); e != nil {
		t.Fatal(e)
	}
	s.URL = src.URL + "/redirect"
	if _, e := client.FetchPricing(context.Background(), s, map[string]string{"Cookie": "fake-session", "new-api-user": "123"}); e == nil || received != 0 {
		t.Fatal("redirect leaked", e, received)
	}
}
func TestNewAPIInvalidNumbersRemainErrors(t *testing.T) {
	for _, v := range []string{`null`, `-1`, `"NaN"`, `1e99`} {
		body := `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"a","quota_type":1,"model_price":` + v + `,"enable_groups":["default"]}]}`
		out, e := ParseNewAPIPricing([]byte(body), pricingSource())
		if e == nil && out.Items[0].Error == "" {
			t.Fatal(v)
		}
	}
	_, e := ParseNewAPIPricing([]byte(strings.Repeat("x", MaxPricingBytes+1)), pricingSource())
	if e == nil {
		t.Fatal("unbounded response")
	}
}
