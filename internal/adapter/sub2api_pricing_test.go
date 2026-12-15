package adapter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func plazaSource(t *testing.T) domain.PricingSource {
	t.Helper()
	one, _ := domain.ParseMoney("1")
	return domain.PricingSource{Format: "sub2api", Mode: "import", Group: "11", UnitsPerCNY: one, DisplayMultiplier: one}
}

func plazaJSON(pricing string) []byte {
	return []byte(`{"code":0,"data":{"groups":[{"id":11,"name":"Claude测试","rate_multiplier":0.5,"models":[{"name":"claude-test","platform":"anthropic","pricing":` + pricing + `}]}]}}`)
}

func TestSub2APIFixedPricesUnitsRatesAndZero(t *testing.T) {
	source := plazaSource(t)
	seven, _ := domain.ParseMoney("7")
	source.UnitsPerCNY, source.DisplayMultiplier = seven, seven
	raw := []byte(`{"code":0,"data":{"groups":[{"id":11,"name":"Claude测试","rate_multiplier":0.5,"user_rate_multiplier":0.15,"models":[
	{"name":"token","pricing":{"billing_mode":"token","input_price":5e-6,"output_price":"0.00003","cache_read_price":0,"cache_write_price":6.25e-6,"cache_write_1h_price":6.25e-6}},
	{"name":"request","pricing":{"billing_mode":"per_request","per_request_price":"0.2"}}
	]}]}}`)
	for _, group := range []string{"11", "Claude测试"} {
		source.Group = group
		out, err := ParseSub2APIPricing(raw, source)
		if err != nil || len(out.Items) != 2 {
			t.Fatal(out, err)
		}
		p, req := out.Items[0], out.Items[1]
		if p.Error != "" || p.Input.String() != "0.75" || p.Output.String() != "4.5" || p.CacheWrite.String() != "0.9375" || p.CacheRead.String() != "0" || p.PagePrice.Input.String() != "5.25" || p.AudioInput != nil || len(p.Protocols) != 0 {
			t.Fatalf("wrong token conversion: %+v", p)
		}
		if req.Error != "" || req.PerRequest.String() != "0.03" || req.PagePrice.PerRequest.String() != "0.21" || req.Input != nil || out.Groups["11"].String() != "0.15" || out.GroupNames["11"] != "Claude测试" {
			t.Fatal(req, out)
		}
	}
	// Zero negotiated rate is an explicit free rate, not a missing override.
	raw = []byte(strings.Replace(string(raw), `"user_rate_multiplier":0.15`, `"user_rate_multiplier":0`, 1))
	out, err := ParseSub2APIPricing(raw, source)
	if err != nil || out.Items[0].Error != "" || out.Items[0].Input.String() != "0" {
		t.Fatal(out, err)
	}
}

func TestSub2APIUnsupportedAndMissingPricesNeverBecomeQuotes(t *testing.T) {
	for _, pricing := range []string{
		`null`,
		`{"billing_mode":"token","input_price":0.000001}`,
		`{"billing_mode":"token","input_price":-1,"output_price":1}`,
		`{"billing_mode":"token","input_price":"NaN","output_price":1}`,
		`{"billing_mode":"token","input_price":1e90,"output_price":1}`,
		`{"billing_mode":"token","input_price":1e-30,"output_price":1}`,
		`{"billing_mode":"token","input_price":1,"output_price":2,"intervals":[{"min_tokens":0},{"min_tokens":200000}]}`,
		`{"billing_mode":"token","input_price":1,"output_price":2,"image_input_price":1}`,
		`{"billing_mode":"token","input_price":1,"output_price":2,"unknown_dimension":0}`,
		`{"billing_mode":"token","input_price":1,"output_price":2,"audio_input_price":1}`,
		`{"billing_mode":"image","per_request_price":0.01}`,
		`{"billing_mode":"per_request"}`,
	} {
		t.Run(pricing, func(t *testing.T) {
			out, err := ParseSub2APIPricing(plazaJSON(pricing), plazaSource(t))
			if err != nil || len(out.Items) != 1 {
				t.Fatal(out, err)
			}
			p := out.Items[0]
			if p.Error == "" || p.Input != nil || p.Output != nil || p.CacheWrite != nil || p.PerRequest != nil || p.PagePrice != nil {
				t.Fatal(p)
			}
		})
	}
	for _, field := range []string{`"peak_rate_enabled":true,`, `"time_pricing":{"periods":[{"multiplier":2}]},`} {
		raw := strings.Replace(string(plazaJSON(`{"billing_mode":"token","input_price":1,"output_price":2}`)), `"models":`, field+`"models":`, 1)
		if strings.HasPrefix(field, `"time`) {
			raw = strings.Replace(raw, field, "", 1)
			raw = strings.Replace(raw, `"platform":"anthropic",`, `"platform":"anthropic",`+field, 1)
		}
		out, err := ParseSub2APIPricing([]byte(raw), plazaSource(t))
		if err != nil || out.Items[0].Error == "" || out.Items[0].Input != nil {
			t.Fatal(out, err)
		}
	}
}

func TestSub2APIGroupCatalogAndMalformedEnvelopes(t *testing.T) {
	source := plazaSource(t)
	source.Group = "default"
	out, err := ParseSub2APIPricing(plazaJSON(`{"billing_mode":"token","input_price":1,"output_price":2}`), source)
	if err != nil || out.GroupNames["11"] != "Claude测试" || out.Items[0].Error == "" || out.Items[0].Input != nil {
		t.Fatal(out, err)
	}
	for _, raw := range []string{
		`{"code":401,"message":"login"}`, `{"data":{"groups":[]}}`, `<html>login</html>`, `{"success":true,"data":[]}`,
		`{"code":0,"data":{"groups":[{"id":1,"name":"a","rate_multiplier":1},{"id":1,"name":"b","rate_multiplier":1}]}}`,
		`{"code":0,"data":{"groups":[{"id":1,"name":"a","rate_multiplier":-1}]}}`,
		`{"code":0,"data":{"groups":[{"id":1,"name":"a","rate_multiplier":1,"models":[{"name":"x"},{"name":"x"}]}]}}`,
	} {
		if _, err := ParseSub2APIPricing([]byte(raw), source); err == nil {
			t.Fatal("accepted malformed plaza", raw)
		}
	}
	// A non-unique display name must never silently select a different group.
	raw := []byte(`{"code":0,"data":{"groups":[{"id":1,"name":"a","rate_multiplier":1,"models":[{"name":"same"}]},{"id":2,"name":"a","rate_multiplier":2,"models":[{"name":"same"}]}]}}`)
	source.Group = "a"
	out, err = ParseSub2APIPricing(raw, source)
	if err != nil || len(out.Items) != 1 || out.Items[0].Error == "" || len(out.Groups) != 2 {
		t.Fatal(out, err)
	}
}

func TestSub2APIExplicitModelMultiplierFallback(t *testing.T) {
	raw := []byte(`{"code":0,"data":{"groups":[{"id":11,"name":"test","rate_multiplier":1,"models":[
	{"name":"explicit","pricing":{"billing_mode":"token","input_multiplier":2,"output_multiplier":3},"official_pricing":{"input_price":0.000001,"output_price":0.000002}},
	{"name":"missing","pricing":{"billing_mode":"token"},"official_pricing":{"input_price":0.000001,"output_price":0.000002}}
	]}]}}`)
	out, err := ParseSub2APIPricing(raw, plazaSource(t))
	if err != nil || out.Items[0].Error != "" || out.Items[0].Input.String() != "2" || out.Items[0].Output.String() != "6" || out.Items[1].Error == "" {
		t.Fatal(out, err)
	}
	encoded, _ := json.Marshal(out)
	var decoded domain.PricingResult
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded.Items[1].Error == "" {
		t.Fatal(string(encoded), err)
	}
}

func TestSub2APIToolUnitsAreNotPerRequest(t *testing.T) {
	raw := []byte(strings.Replace(string(plazaJSON(`{"billing_mode":"per_request","per_request_price":0.01}`)), `"claude-test"`, `"deepseek-tools-tts"`, 1))
	out, err := ParseSub2APIPricing(raw, plazaSource(t))
	if err != nil || out.Items[0].Error == "" || out.Items[0].PerRequest != nil {
		t.Fatal(out, err)
	}
}

func TestSub2APICacheWriteDurationsPreserveFixedPrices(t *testing.T) {
	source := plazaSource(t)
	source.DisplayMultiplier = *plazaMoney(t, "7")
	source.UnitsPerCNY = *plazaMoney(t, "7")
	raw := plazaJSON(`{"billing_mode":"token","input_price":0.000005,"output_price":0.000025,"cache_read_price":0,"cache_write_price":0.00000625,"cache_write_1h_price":0.00001,"cache_write_12h_price":0.00002}`)
	out, err := ParseSub2APIPricing(raw, source)
	if err != nil {
		t.Fatal(err)
	}
	p := out.Items[0]
	if p.Error != "" || p.CacheWriteChoiceRequired || p.SelectedCacheWrite != "" || p.CacheWriteMode != "duration" || p.CacheWrite == nil || p.CacheWrite.String() != "3.125" || p.CacheWrite1h.String() != "5" || p.CacheWrite12h.String() != "10" || p.PagePrice.CacheWrite12h.String() != "70" || p.Input.String() != "2.5" || p.Output.String() != "12.5" || p.CacheRead.String() != "0" || len(p.CacheWriteOptions) != 3 {
		t.Fatal(p)
	}
	if p.CacheWriteOptions[0].Price.String() != "3.125" || p.CacheWriteOptions[1].Price.String() != "5" || p.CacheWriteOptions[1].PagePrice.String() != "35" {
		t.Fatal(p)
	}
	for _, kind := range []string{"standard", "1h", "12h"} {
		source.CacheWriteChoices = map[string]string{"claude-test": kind}
		out, err = ParseSub2APIPricing(raw, source)
		p = out.Items[0]
		if err != nil || p.Error != "" || p.CacheWriteChoiceRequired || p.SelectedCacheWrite != "" || p.CacheWrite.String() != "3.125" || p.CacheWrite1h.String() != "5" || p.CacheWrite12h.String() != "10" || p.Input.String() != "2.5" {
			t.Fatal(p, err)
		}
	}
	// Historical selections remain readable but do not collapse new duration quotes.
	source.CacheWriteChoices = map[string]string{"claude-test": "12h"}
	changed := []byte(strings.Replace(string(raw), `,"cache_write_12h_price":0.00002`, "", 1))
	out, err = ParseSub2APIPricing(changed, source)
	p = out.Items[0]
	if err != nil || p.Error != "" || p.CacheWriteChoiceRequired || p.CacheWrite12h != nil || p.CacheWrite.String() != "3.125" || p.CacheWrite1h.String() != "5" || p.Input.String() != "2.5" {
		t.Fatal(p, err)
	}
	encoded, _ := json.Marshal(out)
	var decoded domain.PricingResult
	if err = json.Unmarshal(encoded, &decoded); err != nil || len(decoded.Items[0].CacheWriteOptions) != 2 || decoded.Items[0].CacheWriteChoiceRequired || decoded.Items[0].CacheWrite12h != nil {
		t.Fatal(decoded, err)
	}
}
func TestSub2APICacheWriteZeroMissingEqualAndInvalid(t *testing.T) {
	for _, tt := range []struct {
		pricing string
		choice  string
		want    string
		blocked bool
	}{
		{`"cache_write_price":0,"cache_write_1h_price":0.00001`, "", "0", false},
		{`"cache_write_price":0,"cache_write_1h_price":0.00001`, "standard", "0", false},
		{`"cache_write_1h_price":0.00001`, "", "", false},
		{`"cache_write_price":0.00001,"cache_write_1h_price":0.00001`, "", "5", false},
		{`"cache_write_price":0.00001,"cache_write_1h_price":-1`, "standard", "", true},
		{`"cache_write_price":0.00001,"cache_write_1h_price":1e90`, "standard", "", true},
		{`"cache_write_price":0.00001,"cache_write_1h_price":1e-30`, "standard", "", true},
		{`"cache_write_price":null`, "1h", "", false},
	} {
		t.Run(tt.pricing+tt.choice, func(t *testing.T) {
			source := plazaSource(t)
			if tt.choice != "" {
				source.CacheWriteChoices = map[string]string{"claude-test": tt.choice}
			}
			out, err := ParseSub2APIPricing(plazaJSON(`{"billing_mode":"token","input_price":0.000005,"output_price":0.000025,`+tt.pricing+`}`), source)
			if err != nil {
				t.Fatal(err)
			}
			p := out.Items[0]
			if p.Input == nil || p.Input.String() != "2.5" || (p.Error != "") != tt.blocked {
				t.Fatal(p)
			}
			if tt.blocked {
				if p.CacheWrite != nil {
					t.Fatal(p)
				}
			} else if tt.want == "" && p.CacheWrite != nil || tt.want != "" && (p.CacheWrite == nil || p.CacheWrite.String() != tt.want) {
				t.Fatal(p)
			}
		})
	}
}

func plazaMoney(t *testing.T, value string) *domain.Money {
	t.Helper()
	m, e := domain.ParseMoney(value)
	if e != nil {
		t.Fatal(e)
	}
	return &m
}

func TestSub2APICacheDurationsRetainZeroAndMissing(t *testing.T) {
	out, err := ParseSub2APIPricing(plazaJSON(`{"billing_mode":"token","input_price":0.000001,"output_price":0.000002,"cache_read_price":0.0000001,"cache_write_price":0.000006,"cache_write_1h_price":0.000004,"cache_write_12h_price":0}`), plazaSource(t))
	if err != nil {
		t.Fatal(err)
	}
	p := out.Items[0]
	if p.Error != "" || p.SelectedCacheWrite != "" || p.CacheWriteMode != "duration" || p.CacheWrite.String() != "3" || p.CacheWrite1h.String() != "2" || p.CacheWrite12h.String() != "0" || p.CacheRead.String() != "0.05" {
		t.Fatal(p)
	}
	out, err = ParseSub2APIPricing(plazaJSON(`{"billing_mode":"token","input_price":0.000001,"output_price":0.000002}`), plazaSource(t))
	if err != nil || out.Items[0].Error != "" || out.Items[0].CacheRead != nil || out.Items[0].CacheWrite != nil || out.Items[0].SelectedCacheWrite != "" {
		t.Fatal(out, err)
	}
}
