package domain

import (
	"encoding/json"
	"testing"
)

func tierTestQuote(t *testing.T) Price {
	t.Helper()
	upper := int64(200000)
	m := func(s string) *Money {
		v, err := ParseMoney(s)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}
	return Price{Currency: "CNY", BillingType: TokenBilling, Tiered: &TieredQuote{Basis: "context_length", Tiers: []QuoteTier{
		{UpTo: &upper, QuoteAmounts: QuoteAmounts{Input: m("1.5"), Output: m("3"), CacheRead: m("0")}},
		{QuoteAmounts: QuoteAmounts{Input: m("2"), Output: m("5")}},
	}}}
}

func TestTieredQuoteBoundariesValidationAndRoundtrip(t *testing.T) {
	p := tierTestQuote(t)
	if err := p.ValidatePublish(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int64{0, 199999, 200000, 200001, 9000000} {
		want := "1.5"
		if n > 200000 {
			want = "2"
		}
		if p.Tiered.At(n).Input.String() != want {
			t.Fatal(n)
		}
	}
	raw, _ := json.Marshal(p)
	var read Price
	if err := DecodeStrict(raw, &read); err != nil || read.ValidatePublish() != nil || read.Tiered.At(200001).Output.String() != "5" {
		t.Fatal(read, err)
	}
	for name, change := range map[string]func(*Price){
		"request":           func(p *Price) { p.BillingType = RequestBilling },
		"mixed":             func(p *Price) { p.Input = p.Tiered.Tiers[0].Input },
		"basis":             func(p *Price) { p.Tiered.Basis = "total_tokens" },
		"single":            func(p *Price) { p.Tiered.Tiers = p.Tiered.Tiers[:1] },
		"unbounded_middle":  func(p *Price) { p.Tiered.Tiers[0].UpTo = nil },
		"bounded_last":      func(p *Price) { p.Tiered.Tiers[1].UpTo = p.Tiered.Tiers[0].UpTo },
		"negative_boundary": func(p *Price) { v := int64(-1); p.Tiered.Tiers[0].UpTo = &v },
		"too_large":         func(p *Price) { v := MaxTierTokens + 1; p.Tiered.Tiers[0].UpTo = &v },
		"missing":           func(p *Price) { p.Tiered.Tiers[0].Input = nil },
		"negative_price":    func(p *Price) { v := Money(-1); p.Tiered.Tiers[1].Output = &v },
		"request_amount":    func(p *Price) { p.Tiered.Tiers[1].PerRequest = p.Tiered.Tiers[1].Input },
	} {
		t.Run(name, func(t *testing.T) {
			next := tierTestQuote(t)
			change(&next)
			if next.ValidatePublish() == nil {
				t.Fatal("invalid tier accepted")
			}
		})
	}
	zero := Money(0)
	p.Tiered.Tiers[0].Input, p.Tiered.Tiers[0].Output = &zero, &zero
	p.FreeConfirmed = true
	if p.ValidatePublish() == nil {
		t.Fatal("model confirmation bypassed free tier")
	}
	p.Tiered.Tiers[0].FreeConfirmed = true
	if err := p.ValidatePublish(); err != nil {
		t.Fatal(err)
	}
}
