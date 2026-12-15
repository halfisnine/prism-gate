package adapter

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestNewAPITieredConditionsAndAllBranchPrices(t *testing.T) {
	for _, expr := range []string{
		`len <= 200000 ? tier("standard",p*1675+c*13400+cr*167.5) : tier("long_context",p*3350+c*20100+cr*335)`,
		`len > 200000 ? p*3350+c*20100+cr*335 : p*1675+c*13400+cr*167.5`,
		`len < 200001 ? p*1675+c*13400+cr*167.5 : p*3350+c*20100+cr*335`,
		`len >= 200001 ? p*3350+c*20100+cr*335 : p*1675+c*13400+cr*167.5`,
	} {
		source := pricingSource()
		source.DisplayMultiplier = *plazaMoney(t, "2")
		out, err := ParseNewAPIPricing(expressionDocument(expr), source)
		if err != nil {
			t.Fatal(err)
		}
		p := out.Items[0]
		if p.Error != "" || p.Tiered == nil || p.PageTiered == nil || p.PagePrice != nil || p.Input != nil || p.BillingKind != "token" {
			t.Fatal(p)
		}
		if p.Tiered.Basis != "context_length" || *p.Tiered.Tiers[0].UpTo != 200000 || p.Tiered.At(200000).Input.String() != "8.375" || p.Tiered.At(200001).Output.String() != "100.5" || p.Tiered.At(200001).CacheRead.String() != "1.675" || p.PageTiered.At(200001).Input.String() != "3350" {
			t.Fatal(p)
		}
	}
	out, err := ParseNewAPIPricing(expressionDocument(`p<=100000 ? p*2 : p<=200000 ? p*4 : p*8`), pricingSource())
	if err != nil || out.Items[0].Error != "" || out.Items[0].Tiered.Basis != "input_tokens" || len(out.Items[0].Tiered.Tiers) != 3 {
		t.Fatal(out, err)
	}
	for _, expr := range []string{`len<=100 ? p*2 : p<=200 ? p*4 : p*8`, `len<=100?fixed(2):p*4`, `len<=100?p*2:unknown*3`, `len<=2147483648?p*2:p*4`, `len<0?p*2:p*4`, `len<=10?len<=20?p*2:p*3:p*4`, `len<=100?p*1e90:p*4`, `len<=100?p*0.000000001:p*4`, `len<=100?p*2:p*4;evil()`, `len<=100?p*2:p*4/*comment*/`} {
		out, err := ParseNewAPIPricing(expressionDocument(expr), pricingSource())
		if err != nil || out.Items[0].Error == "" || out.Items[0].Tiered != nil || out.Items[0].Input != nil {
			t.Fatal("unsafe expression", expr, out, err)
		}
	}
}

func plazaTiersJSON(intervals string) []byte {
	return plazaJSON(`{"billing_mode":"token","input_price":1,"output_price":2,"image_input_price":0,"image_output_price":0,"intervals":` + intervals + `}`)
}

func TestSub2APITiersCacheDurationsZeroImagesAndInclusiveBoundaries(t *testing.T) {
	intervals := `[{"min_tokens":0,"max_tokens":100000,"input_price":0.0000001,"output_price":0.0000005,"cache_read_price":0.00000001,"cache_write_price":0.000000125,"cache_write_1h_price":0.0000002},{"min_tokens":100000,"max_tokens":null,"input_price":0.0000005,"output_price":0.0000025,"cache_read_price":0.00000005,"cache_write_price":0.000000625,"cache_write_1h_price":0.000001}]`
	source := plazaSource(t)
	out, err := ParseSub2APIPricing(plazaTiersJSON(intervals), source)
	if err != nil {
		t.Fatal(err)
	}
	p := out.Items[0]
	if p.Tiered == nil || p.Error != "" || p.CacheWriteChoiceRequired || p.SelectedCacheWrite != "" || p.Tiered.At(100000).Input.String() != "0.05" || p.Tiered.At(100001).Input.String() != "0.25" || len(p.CacheWriteTierOptions) != 2 || p.Tiered.At(100001).CacheWrite == nil || p.Tiered.At(100001).CacheWrite.String() != "0.3125" || p.Tiered.At(100001).CacheWrite1h.String() != "0.5" {
		t.Fatal(p)
	}
	source.CacheWriteChoices = map[string]string{"claude-test": "1h"}
	out, err = ParseSub2APIPricing(plazaTiersJSON(intervals), source)
	if err != nil {
		t.Fatal(err)
	}
	p = out.Items[0]
	if p.Error != "" || p.SelectedCacheWrite != "" || p.Tiered.At(100000).CacheWrite.String() != "0.0625" || p.Tiered.At(100000).CacheWrite1h.String() != "0.1" || p.Tiered.At(100001).CacheWrite.String() != "0.3125" || p.Tiered.At(100001).CacheWrite1h.String() != "0.5" || p.Tiered.At(100001).Output.String() != "1.25" {
		t.Fatal(p)
	}
	encoded, _ := json.Marshal(out)
	var read domain.PricingResult
	if err = json.Unmarshal(encoded, &read); err != nil || read.Items[0].Tiered.At(100001).Input.String() != "0.25" || len(read.Items[0].CacheWriteTierOptions) != 2 {
		t.Fatal(read, err)
	}
	for _, bad := range []string{
		strings.Replace(intervals, `"min_tokens":100000`, `"min_tokens":100001`, 1),
		strings.Replace(intervals, `"min_tokens":100000`, `"min_tokens":99999`, 1),
		strings.Replace(intervals, `"max_tokens":null`, `"max_tokens":200000`, 1),
		strings.Replace(intervals, `"max_tokens":100000`, `"max_tokens":null`, 1),
		strings.Replace(intervals, `"input_price":0.0000005,`, "", 1),
		strings.Replace(intervals, `"cache_write_1h_price":0.000001`, `"cache_write_1h_price":-1`, 1),
	} {
		out, err = ParseSub2APIPricing(plazaTiersJSON(bad), source)
		if err != nil || out.Items[0].Error == "" {
			t.Fatal("invalid tier accepted", bad, out, err)
		}
	}
	for _, field := range []string{`"image_input_price":0`, `"image_input_price":"0"`, `"image_output_price":0`, `"image_input_price":null`} {
		source.CacheWriteChoices = nil
		out, err := ParseSub2APIPricing(plazaJSON(`{"billing_mode":"token","input_price":0.000001,"output_price":0.000002,`+field+`}`), source)
		if err != nil || out.Items[0].Error != "" || out.Items[0].Input.String() != "0.5" {
			t.Fatal(out, err)
		}
	}
	raw := strings.Replace(string(plazaTiersJSON(intervals)), `"platform":"anthropic",`, `"platform":"anthropic","long_context_basis":"marginal",`, 1)
	out, err = ParseSub2APIPricing([]byte(raw), source)
	if err != nil || out.Items[0].Error == "" || out.Items[0].Tiered != nil {
		t.Fatal("marginal incorrectly treated as whole request", out, err)
	}
}

func TestSub2APITiersRetainDifferentDurationAvailability(t *testing.T) {
	raw := plazaTiersJSON(`[{"min_tokens":0,"max_tokens":100000,"input_price":0.000001,"output_price":0.000002,"cache_write_price":0.000001},{"min_tokens":100000,"max_tokens":null,"input_price":0.000002,"output_price":0.000004,"cache_write_1h_price":0.000003}]`)
	out, err := ParseSub2APIPricing(raw, plazaSource(t))
	if err != nil {
		t.Fatal(err)
	}
	p := out.Items[0]
	if p.Tiered == nil || p.Error != "" || p.CacheWriteChoiceRequired || p.SelectedCacheWrite != "" || len(p.CacheWriteOptions) != 0 {
		t.Fatal(p)
	}
	if p.Tiered.Tiers[0].CacheWrite.String() != "0.5" || p.Tiered.Tiers[0].CacheWrite1h != nil || p.Tiered.Tiers[1].CacheWrite != nil || p.Tiered.Tiers[1].CacheWrite1h.String() != "1.5" {
		t.Fatal(p)
	}
	// A third tier must retain its own types independently.
	raw = plazaTiersJSON(`[{"min_tokens":0,"max_tokens":100000,"input_price":0.000001,"output_price":0.000002,"cache_write_price":0.000001},{"min_tokens":100000,"max_tokens":200000,"input_price":0.000002,"output_price":0.000004,"cache_write_1h_price":0.000003},{"min_tokens":200000,"max_tokens":null,"input_price":0.000003,"output_price":0.000006,"cache_write_price":0.000002}]`)
	out, err = ParseSub2APIPricing(raw, plazaSource(t))
	if err != nil || out.Items[0].Error != "" || out.Items[0].Tiered.Tiers[2].CacheWrite.String() != "1" {
		t.Fatal(out, err)
	}
}

func TestSub2APITiersAllCacheDurations(t *testing.T) {
	raw := plazaTiersJSON(`[{"min_tokens":0,"max_tokens":100000,"input_price":0.000001,"output_price":0.000002,"cache_read_price":0.0000001,"cache_write_price":0.000001,"cache_write_1h_price":0.000002,"cache_write_12h_price":0.000003},{"min_tokens":100000,"max_tokens":null,"input_price":0.000002,"output_price":0.000004,"cache_read_price":0.0000002,"cache_write_price":0.000002,"cache_write_1h_price":0.000004}]`)
	source := plazaSource(t)
	out, err := ParseSub2APIPricing(raw, source)
	if err != nil {
		t.Fatal(err)
	}
	p := out.Items[0]
	if p.Error != "" || p.CacheWriteChoiceRequired || p.SelectedCacheWrite != "" || len(p.CacheWriteOptions) != 0 || p.Tiered.Tiers[0].CacheWrite.String() != "0.5" || p.Tiered.Tiers[1].CacheWrite.String() != "1" || p.Tiered.Tiers[0].CacheWrite1h.String() != "1" || p.Tiered.Tiers[1].CacheWrite1h.String() != "2" || p.Tiered.Tiers[0].CacheWrite12h.String() != "1.5" || p.Tiered.Tiers[1].CacheWrite12h != nil || p.PageTiered.Tiers[0].CacheWrite.String() != "0.5" || p.Tiered.Tiers[0].CacheRead.String() != "0.05" {
		t.Fatal(p)
	}
	source.CacheWriteChoices = map[string]string{"claude-test": "standard"}
	out, err = ParseSub2APIPricing(raw, source)
	p = out.Items[0]
	if err != nil || p.Error != "" || p.SelectedCacheWrite != "" || p.Tiered.Tiers[0].CacheWrite.String() != "0.5" || p.Tiered.Tiers[1].CacheWrite.String() != "1" {
		t.Fatal(p, err)
	}
}
