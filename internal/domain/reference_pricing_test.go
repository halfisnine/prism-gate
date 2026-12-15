package domain

import (
	"reflect"
	"testing"
)

func referenceMoney(s string) *Money {
	v, e := ParseMoney(s)
	if e != nil {
		panic(e)
	}
	return &v
}

func TestAudioReferenceOptionalPricesAndFreeValidation(t *testing.T) {
	rule := ReferencePricing{BillingType: TokenBilling, Multiplier: *referenceMoney("1.5")}
	items := []ReferenceItem{
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{Input: referenceMoney("2"), Output: referenceMoney("10"), AudioInput: referenceMoney("4"), AudioOutput: referenceMoney("0")}}},
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("3")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{Input: referenceMoney("4"), Output: referenceMoney("20"), AudioInput: referenceMoney("8"), AudioOutput: referenceMoney("0")}}},
	}
	out, e := ReferenceAverage(rule, items)
	if e != nil || out.Error != "" || out.Reference.AudioInput.String() != "7" || out.Suggested.AudioInput.String() != "10.5" || out.Suggested.AudioOutput.String() != "0" || out.Suggested.CacheWrite != nil {
		t.Fatal(out, e)
	}
	items[1].Price.AudioInput = nil
	out, e = ReferenceAverage(rule, items)
	if e != nil || out.Warning == "" || out.Suggested.AudioInput != nil || out.Suggested.AudioOutput.String() != "0" {
		t.Fatal(out, e)
	}
	p := Price{BillingType: TokenBilling, Input: referenceMoney("0"), Output: referenceMoney("0"), AudioInput: referenceMoney("1")}
	if e := p.ValidatePublish(); e != nil {
		t.Fatal("audio fee is not free", e)
	}
	p.AudioInput = referenceMoney("0")
	if p.ValidatePublish() == nil {
		t.Fatal("all-zero audio quote needs free confirmation")
	}
	p.FreeConfirmed = true
	if e := p.ValidatePublish(); e != nil {
		t.Fatal(e)
	}
	negative := Money(-1)
	p.AudioOutput = &negative
	if p.ValidateDraft() == nil {
		t.Fatal("negative audio quote accepted")
	}
}
func TestReferenceAverageDecimalWeightsAndManualBoundary(t *testing.T) {
	rule := ReferencePricing{BillingType: RequestBilling, Multiplier: *referenceMoney("1.2")}
	items := []ReferenceItem{{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("0.25")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: referenceMoney("0.06")}}}, {ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("0.75")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: referenceMoney("0.1")}}}, {ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("100")}, Status: "different_billing"}, {ReferenceTarget: ReferenceTarget{Enabled: true, Weight: 0}, Status: "missing_price"}}
	out, e := ReferenceAverage(rule, items)
	if e != nil || out.Reference.PerRequest.String() != "0.09" || out.Suggested.PerRequest.String() != "0.108" {
		t.Fatal(out, e)
	}
	before := *out.Suggested.PerRequest
	manual := FormalQuote{BillingType: RequestBilling, QuoteAmounts: QuoteAmounts{PerRequest: referenceMoney("0.01")}}
	if manual.PerRequest.String() != "0.01" || *out.Suggested.PerRequest != before {
		t.Fatal("manual unexpectedly depends on reference")
	}
	items[0].Status = "missing_price"
	out, e = ReferenceAverage(rule, items)
	if e != nil || out.Error == "" || out.Suggested != nil {
		t.Fatal(out, e)
	}
	items[0].Enabled = false
	items[1].Weight = 0
	out, _ = ReferenceAverage(rule, items)
	if out.Suggested != nil || out.Error == "" {
		t.Fatal(out)
	}
}
func TestReferenceCacheMissingNotZeroAndWeightValidation(t *testing.T) {
	rule := ReferencePricing{BillingType: TokenBilling, Multiplier: *referenceMoney("1")}
	items := []ReferenceItem{{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{Input: referenceMoney("2"), Output: referenceMoney("6"), CacheRead: referenceMoney("0")}}}, {ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{Input: referenceMoney("4"), Output: referenceMoney("8")}}}}
	out, e := ReferenceAverage(rule, items)
	if e != nil || out.Warning == "" || out.Suggested.CacheRead != nil || out.Suggested.Input.String() != "3" {
		t.Fatal(out, e)
	}
	m := Model{ID: "m", ChannelBindings: []ModelChannel{{ID: "assoc", ChannelID: "ch", Routes: []TargetRoute{{ID: "target", DownstreamName: "old"}}}}}
	rule.Targets = []ReferenceTarget{{AssociationID: "assoc", TargetID: "target", Enabled: true, Weight: *referenceMoney("0.123456")}}
	if e := rule.Validate(m); e != nil {
		t.Fatal(e)
	}
	rule.Targets[0].Weight = *referenceMoney("0.1234567")
	if rule.Validate(m) == nil {
		t.Fatal("excess weight precision accepted")
	}
}
func TestPricingHeadersPatchAndExportGuard(t *testing.T) {
	old := map[string]string{"Cookie": "old", "Referer": "https://example.test"}
	x := "new"
	h, e := PatchPricingHeaders(old, map[string]*string{"cookie": &x, "Referer": nil}, false)
	if e != nil || !reflect.DeepEqual(h, map[string]string{"Cookie": "new"}) || old["Cookie"] != "old" {
		t.Fatal(h, e)
	}
	for _, h := range []map[string]string{{"user-agent": ""}, {"host": "bad"}, {"a\nb": "x"}, {"Cookie": "x\r\ny"}, {"X-Test": "a", "x-test": "b"}} {
		if ValidatePricingHeaders(h) == nil {
			t.Fatal(h)
		}
	}
	c := EmptyConfig()
	c.Settings.PricingExport = &PricingExport{Mode: "cny", CNYPerUnit: *referenceMoney("1")}
	c.Prices = []Price{{Currency: "USD"}}
	if err := c.ValidatePricingExport(); err != nil {
		t.Fatal("historical export settings blocked independent prices", err)
	}
	c.Prices[0].Currency = "CNY"
	if e := c.ValidatePricingExport(); e != nil {
		t.Fatal(e)
	}
}

func TestSourceMultiplierWeightedAmountsAndLegacy(t *testing.T) {
	rule := ReferencePricing{BillingType: RequestBilling, Multiplier: *referenceMoney("9")}
	items := []ReferenceItem{}
	for i, amount := range []string{"0.06", "0.025", "0.025"} {
		items = append(items, ReferenceItem{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney([]string{"1", "2", "1"}[i]), Multiplier: referenceMoney([]string{"1.5", "2", "3"}[i])}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: referenceMoney(amount)}}})
	}
	out, err := ReferenceAverage(rule, items)
	if err != nil || out.Error != "" || out.Reference.PerRequest.String() != "0.03375" || out.Suggested.PerRequest.String() != "0.06625" {
		t.Fatal(out, err)
	}
	// Explicit zero must not inherit the old model factor.
	items[0].Multiplier = referenceMoney("0")
	out, err = ReferenceAverage(rule, items)
	if err != nil || out.Suggested.PerRequest.String() != "0.04375" {
		t.Fatal(out, err)
	}
	items[0].Multiplier = nil
	rule.Multiplier = *referenceMoney("1.5")
	out, err = ReferenceAverage(rule, items)
	if err != nil || out.Suggested.PerRequest.String() != "0.06625" {
		t.Fatal("legacy inheritance", out, err)
	}
	// All six token dimensions use per-source factors; absent optional prices stay absent.
	rule.BillingType = TokenBilling
	for _, item := range items {
		p := item.Price.PerRequest
		item.Price.QuoteAmounts = QuoteAmounts{Input: p, Output: p, CacheRead: referenceMoney("0"), AudioInput: p, AudioOutput: p}
	}
	out, err = ReferenceAverage(rule, items)
	if err != nil || out.Error != "" || out.Suggested.Input.String() != "0.06625" || out.Suggested.Output.String() != "0.06625" || out.Suggested.CacheRead.String() != "0" || out.Suggested.CacheWrite != nil || out.Suggested.AudioInput.String() != "0.06625" || out.Suggested.AudioOutput.String() != "0.06625" {
		t.Fatal(out, err)
	}
	items[0].Price.AudioInput = nil
	out, _ = ReferenceAverage(rule, items)
	if out.Warning == "" || out.Suggested.AudioInput != nil {
		t.Fatal("missing audio treated as zero", out)
	}
}
func TestSourceMultiplierRoundOnlyAfterWeighting(t *testing.T) {
	rule := ReferencePricing{BillingType: RequestBilling, Multiplier: *referenceMoney("1")}
	items := []ReferenceItem{}
	for _, factor := range []string{"0.4", "0.4", "1.4"} {
		items = append(items, ReferenceItem{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1"), Multiplier: referenceMoney(factor)}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: referenceMoney("0.000000001")}}})
	}
	out, err := ReferenceAverage(rule, items)
	if err != nil || out.Suggested.PerRequest.String() != "0.000000001" {
		t.Fatal(out, err)
	}
	m := Model{ID: "m", ChannelBindings: []ModelChannel{{ID: "a", ChannelID: "ch", Routes: []TargetRoute{{ID: "t", DownstreamName: "native"}}}}}
	rule.Targets = []ReferenceTarget{{AssociationID: "a", TargetID: "t", Multiplier: referenceMoney("0"), Weight: *referenceMoney("1")}}
	if err = rule.Validate(m); err != nil {
		t.Fatal(err)
	}
	negative := Money(-1)
	rule.Targets[0].Multiplier = &negative
	if rule.Validate(m) == nil {
		t.Fatal("negative source multiplier accepted")
	}
}

func TestCacheWriteChoicesValidationAndFingerprint(t *testing.T) {
	source := PricingSource{Format: "sub2api", Mode: "import", Group: "11", UnitsPerCNY: *referenceMoney("1"), DisplayMultiplier: *referenceMoney("1")}
	baseline := source.Fingerprint()
	source.CacheWriteChoices = map[string]string{}
	if source.Fingerprint() != baseline {
		t.Fatal("empty choices changed old fingerprint")
	}
	source.CacheWriteChoices = map[string]string{"claude": "standard"}
	if source.Validate() != nil || source.Fingerprint() == baseline {
		t.Fatal("choices missing from fingerprint")
	}
	standard := source.Fingerprint()
	source.CacheWriteChoices["claude"] = "1h"
	if source.Fingerprint() == standard {
		t.Fatal("duration not fingerprinted")
	}
	for _, kind := range []string{"", "auto", "cheapest", "5m"} {
		source.CacheWriteChoices["claude"] = kind
		if source.Validate() == nil {
			t.Fatal("invalid choice accepted", kind)
		}
	}
	source.CacheWriteChoices = map[string]string{"": "1h"}
	if source.Validate() == nil {
		t.Fatal("invalid model accepted")
	}
}
