package domain

import (
	"encoding/json"
	"testing"
)

func TestCacheWriteDurationCompatibilityAndValidation(t *testing.T) {
	var old Price
	if err := json.Unmarshal([]byte(`{"model_id":"m","billing_type":"token","input_usd_per_million":"1","output_usd_per_million":"2","cache_write_usd_per_million":"3","free_confirmed":false}`), &old); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(old)
	q := old.Amounts().DurationAmounts()
	if q.CacheWrite1h.String() != "3" || q.CacheWrite12h.String() != "3" || old.CacheWrite1h != nil || old.CacheWriteMode != "" {
		t.Fatal(q, old)
	}
	after, _ := json.Marshal(old)
	if string(raw) != string(after) {
		t.Fatal("read mutated legacy quote")
	}
	p := PriceFromInput("m", PriceInput{Currency: "CNY", BillingType: TokenBilling, Input: referenceMoney("1"), Output: referenceMoney("2"), CacheWrite: referenceMoney("0"), CacheWriteMode: "duration", CacheWrite12h: referenceMoney("4")})
	if err := p.ValidatePublish(); err != nil {
		t.Fatal(err)
	}
	q = p.Amounts().DurationAmounts()
	if q.CacheWrite1h != nil || q.CacheWrite.String() != "0" || q.CacheWrite12h.String() != "4" {
		t.Fatal(q)
	}
	back := FormalQuote{BillingType: TokenBilling, QuoteAmounts: q}.Price("m")
	if back.CacheWriteMode != "duration" || back.CacheWrite12h.String() != "4" {
		t.Fatal(back)
	}
	negative := Money(-1)
	p.CacheWrite1h = &negative
	if p.ValidateDraft() == nil {
		t.Fatal("negative duration accepted")
	}
	p.CacheWrite1h = nil
	p.CacheWriteMode = "invalid"
	if p.ValidateDraft() == nil {
		t.Fatal("invalid mode accepted")
	}
	p.CacheWriteMode = "duration"
	p.Input = referenceMoney("0")
	p.Output = referenceMoney("0")
	p.CacheWrite12h = referenceMoney("0")
	if p.ValidatePublish() == nil {
		t.Fatal("free duration quote lacks confirmation")
	}
	p.FreeConfirmed = true
	if err := p.ValidatePublish(); err != nil {
		t.Fatal(err)
	}
}

func TestCacheWriteDurationWeightedRoundingAndMissing(t *testing.T) {
	rule := ReferencePricing{BillingType: TokenBilling, Multiplier: *referenceMoney("1")}
	items := []ReferenceItem{
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1"), Multiplier: referenceMoney("1.5")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{Input: referenceMoney("1"), Output: referenceMoney("2"), CacheWriteMode: "duration", CacheWrite: referenceMoney("1"), CacheWrite1h: referenceMoney("2"), CacheWrite12h: referenceMoney("0")}}},
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("2"), Multiplier: referenceMoney("2")}, Status: "included", Price: &SourcePrice{QuoteAmounts: QuoteAmounts{Input: referenceMoney("1"), Output: referenceMoney("2"), CacheWriteMode: "duration", CacheWrite: referenceMoney("3"), CacheWrite1h: referenceMoney("4"), CacheWrite12h: referenceMoney("0")}}},
	}
	out, e := ReferenceAverage(rule, items)
	if e != nil || out.Error != "" || out.Warning != "" || out.Suggested.CacheWrite.String() != "4.5" || out.Suggested.CacheWrite1h.String() != "6.333333333" || out.Suggested.CacheWrite12h.String() != "0" || out.Suggested.CacheWriteMode != "duration" {
		t.Fatal(out, e)
	}
	items[1].Price.CacheWrite1h = nil
	out, e = ReferenceAverage(rule, items)
	if e != nil || out.Warning == "" || out.Suggested.CacheWrite1h != nil || out.Suggested.CacheWrite12h.String() != "0" {
		t.Fatal(out, e)
	}
	// A historical snapshot's selected price must remain its unified effective price.
	items[1].Price.QuoteAmounts = QuoteAmounts{Input: referenceMoney("1"), Output: referenceMoney("2"), CacheWrite: referenceMoney("6")}
	out, e = ReferenceAverage(rule, items)
	if e != nil || out.Warning != "" || out.Suggested.CacheWrite1h.String() != "9" || out.Suggested.CacheWrite12h.String() != "8" {
		t.Fatal(out, e)
	}
}
