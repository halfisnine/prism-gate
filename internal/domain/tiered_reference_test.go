package domain

import "testing"

func tierReferenceSource(boundary int64, low, high string) *SourcePrice {
	return &SourcePrice{BillingType: TokenBilling, Tiered: &TieredQuote{Basis: "context_length", Tiers: []QuoteTier{{UpTo: &boundary, QuoteAmounts: QuoteAmounts{Input: referenceMoney(low), Output: referenceMoney(low), CacheRead: referenceMoney("0")}}, {QuoteAmounts: QuoteAmounts{Input: referenceMoney(high), Output: referenceMoney(high), CacheRead: referenceMoney("0")}}}}}
}

func TestTieredReferenceUnionPerSourceMultiplierAndFixedMix(t *testing.T) {
	rule := ReferencePricing{BillingType: TokenBilling, Multiplier: *referenceMoney("99")}
	items := []ReferenceItem{
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1"), Multiplier: referenceMoney("1.5")}, Status: "included", Price: tierReferenceSource(100000, "2", "4")},
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("2"), Multiplier: referenceMoney("2")}, Status: "included", Price: tierReferenceSource(200000, "4", "8")},
		{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1"), Multiplier: referenceMoney("3")}, Status: "included", Price: &SourcePrice{BillingType: TokenBilling, QuoteAmounts: QuoteAmounts{Input: referenceMoney("6"), Output: referenceMoney("6"), CacheRead: referenceMoney("0")}}},
	}
	out, err := ReferenceAverage(rule, items)
	if err != nil || out.Error != "" || out.Warning != "" || out.Suggested.Tiered == nil || len(out.Suggested.Tiered.Tiers) != 3 {
		t.Fatal(out, err)
	}
	for _, tc := range []struct {
		n           int64
		raw, scaled string
	}{{100000, "4", "9.25"}, {100001, "4.5", "10"}, {200000, "4.5", "10"}, {200001, "6.5", "14"}} {
		if out.Reference.Tiered.At(tc.n).Input.String() != tc.raw || out.Suggested.Tiered.At(tc.n).Input.String() != tc.scaled || out.Suggested.Tiered.At(tc.n).CacheRead.String() != "0" {
			t.Fatal(tc, out)
		}
	}
	items[1].Price.Tiered.Basis = "input_tokens"
	out, err = ReferenceAverage(rule, items)
	if err != nil || out.Error == "" || out.Suggested != nil {
		t.Fatal("mixed basis silently averaged", out, err)
	}
	items[1].Price.Tiered.Basis = "context_length"
	items[1].Price.Tiered.Tiers[1].CacheRead = nil
	out, err = ReferenceAverage(rule, items)
	if err != nil || out.Warning == "" || out.Suggested.Tiered.At(200001).CacheRead != nil || out.Suggested.Tiered.At(100000).CacheRead == nil {
		t.Fatal("missing cache became free", out, err)
	}
	items[1].Status = "missing_price"
	out, err = ReferenceAverage(rule, items)
	if err != nil || out.Error == "" || out.Suggested != nil {
		t.Fatal(out, err)
	}
}

func TestTieredReferenceAmountOverflowAndPrecision(t *testing.T) {
	for _, tc := range []struct{ price, multiplier string }{{"9223372036.854775807", "2"}, {"0.000000001", "0.01"}} {
		items := []ReferenceItem{{ReferenceTarget: ReferenceTarget{Enabled: true, Weight: *referenceMoney("1")}, Status: "included", Price: tierReferenceSource(100000, tc.price, tc.price)}}
		out, err := ReferenceAverage(ReferencePricing{BillingType: TokenBilling, Multiplier: *referenceMoney(tc.multiplier)}, items)
		if err != nil || out.Error == "" || out.Suggested != nil {
			t.Fatal(tc, out, err)
		}
	}
}
