package domain

import "testing"

func adjMoney(t *testing.T, s string) *Money {
	t.Helper()
	m, e := ParseMoney(s)
	if e != nil {
		t.Fatal(e)
	}
	return &m
}
func TestQuoteAdjustmentExactWeightedSelectedAndMissing(t *testing.T) {
	p := func(in, out, read string) *SourcePrice {
		return &SourcePrice{BillingType: TokenBilling, QuoteAmounts: QuoteAmounts{Input: adjMoney(t, in), Output: adjMoney(t, out), CacheRead: adjMoney(t, read), CacheWriteMode: "duration"}}
	}
	rule := ReferencePricing{BillingType: TokenBilling, Multiplier: *adjMoney(t, "9"), Adjustment: &QuoteAdjustment{Mode: "add", Amount: "+0.1", Fields: []string{"input", "output"}}}
	items := []ReferenceItem{{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "1")}, Price: p("0.2", "0.4", "0"), Status: "included"}, {ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "3")}, Price: p("0.4", "0.8", "0"), Status: "included"}}
	r, e := ReferenceAverage(rule, items)
	if e != nil || r.Error != "" || r.Suggested.Input.String() != "0.45" || r.Suggested.Output.String() != "0.8" || r.Suggested.CacheRead.String() != "0" || r.Suggested.CacheWrite != nil {
		t.Fatal(r, e)
	}
	items[1].Adjustment = &QuoteAdjustment{Mode: "add", Amount: "-0.01", Fields: []string{"input"}}
	r, e = ReferenceAverage(rule, items)
	if e != nil || r.Suggested.Input.String() != "0.3675" || r.Suggested.Output.String() != "0.725" {
		t.Fatal(r, e)
	}
}
func TestQuoteAdjustmentNegativeAndOverflowCannotCancelAcrossSources(t *testing.T) {
	rule := ReferencePricing{BillingType: RequestBilling, Multiplier: *adjMoney(t, "1"), Adjustment: &QuoteAdjustment{Mode: "add", Amount: "-0.1"}}
	items := []ReferenceItem{{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "1")}, Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: adjMoney(t, "0.01")}}, Status: "included"}, {ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "100")}, Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: adjMoney(t, "100")}}, Status: "included"}}
	r, e := ReferenceAverage(rule, items)
	if e != nil || r.Error == "" || r.Suggested != nil {
		t.Fatal(r, e)
	}
	rule.Adjustment.Amount = "+0.000000001"
	items[0].Price.PerRequest = adjMoney(t, "9223372036.854775807")
	r, e = ReferenceAverage(rule, items)
	if e != nil || r.Error == "" {
		t.Fatal(r, e)
	}
}
func TestQuoteAdjustmentAllTiersAndDurationPrices(t *testing.T) {
	n := int64(100)
	q := QuoteAmounts{Input: adjMoney(t, "1"), Output: adjMoney(t, "2"), CacheRead: adjMoney(t, "0"), CacheWrite: adjMoney(t, "3"), CacheWrite1h: adjMoney(t, "4"), CacheWrite12h: adjMoney(t, "5"), AudioInput: adjMoney(t, "6"), CacheWriteMode: "duration"}
	rule := ReferencePricing{BillingType: TokenBilling, Multiplier: *adjMoney(t, "2"), Adjustment: &QuoteAdjustment{Mode: "add", Amount: "+0.01"}}
	result, e := ReferenceAverage(rule, []ReferenceItem{{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "1")}, Status: "included", Price: &SourcePrice{BillingType: TokenBilling, Tiered: &TieredQuote{Basis: "context_length", Tiers: []QuoteTier{{UpTo: &n, QuoteAmounts: q}, {QuoteAmounts: q}}}}}})
	if e != nil || result.Error != "" || result.Suggested == nil || result.Suggested.Tiered == nil {
		t.Fatal(result, e)
	}
	for _, tier := range result.Suggested.Tiered.Tiers {
		if tier.Input.String() != "1.01" || tier.CacheRead.String() != "0.01" || tier.CacheWrite1h.String() != "4.01" || tier.CacheWrite12h.String() != "5.01" || tier.AudioInput.String() != "6.01" || tier.AudioOutput != nil {
			t.Fatal(tier)
		}
	}
	for _, a := range []*QuoteAdjustment{{Mode: "add", Amount: "0.0000000001"}, {Mode: "add", Amount: "--1"}, {Mode: "add", Amount: "1", Fields: []string{"input", "input"}}, {Mode: "add", Amount: "1", Fields: []string{"bogus"}}} {
		if a.Validate() == nil {
			t.Fatal(a)
		}
	}
}

func TestQuoteMultiplierOverflowCannotBeHiddenByWeights(t *testing.T) {
	rule := ReferencePricing{BillingType: RequestBilling, Multiplier: *adjMoney(t, "1")}
	items := []ReferenceItem{
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "1"), Multiplier: adjMoney(t, "2")}, Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: adjMoney(t, "9000000000")}}, Status: "included"},
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *adjMoney(t, "100")}, Price: &SourcePrice{QuoteAmounts: QuoteAmounts{PerRequest: adjMoney(t, "1")}}, Status: "included"},
	}
	for _, adjustment := range []*QuoteAdjustment{nil, {Mode: "multiply"}} {
		items[0].Adjustment = adjustment
		r, e := ReferenceAverage(rule, items)
		if e != nil || r.Error == "" || r.Suggested != nil {
			t.Fatal("overflow concealed by weighted average", r, e)
		}
	}
}
