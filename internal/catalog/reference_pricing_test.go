package catalog

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/testcontract"
	"testing"
)

func catalogMoney(s string) *domain.Money {
	v, e := domain.ParseMoney(s)
	if e != nil {
		panic(e)
	}
	return &v
}

func TestAudioExportUsesAbsoluteExpressionPrices(t *testing.T) {
	c := domain.EmptyConfig()
	c.Models = []domain.Model{{ID: "audio", PublicName: "audio"}, {ID: "plain", PublicName: "plain"}}
	c.Prices = []domain.Price{
		{ModelID: "audio", Currency: "CNY", BillingType: domain.TokenBilling, Input: catalogMoney("9"), Output: catalogMoney("45"), CacheRead: catalogMoney("0.45"), AudioInput: catalogMoney("9"), AudioOutput: catalogMoney("0")},
		{ModelID: "plain", Currency: "CNY", BillingType: domain.TokenBilling, Input: catalogMoney("1"), Output: catalogMoney("2")},
	}
	cat, e := Build(c)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := cat.Pricing(1)
	if e != nil {
		t.Fatal(e)
	}
	var doc struct{ Data json.RawMessage }
	if e = json.Unmarshal(raw, &doc); e != nil {
		t.Fatal(e)
	}
	parsed, e := testcontract.ParseSilvermoonPricing(doc.Data)
	if e != nil {
		t.Fatal(e)
	}
	exprs := parsed["billing_expr"].(map[string]any)
	if exprs["audio"] != `tier("base", p * 9 + c * 45 + cr * 0.45 + ai * 9 + ao * 0)` || exprs["plain"] != `tier("base", p * 1 + c * 2)` {
		t.Fatal(exprs)
	}
}
func TestDirectCNYAndLegacyPricesUseSilvermoonExpressionContract(t *testing.T) {
	c := domain.EmptyConfig()
	c.Models = []domain.Model{{ID: "a", PublicName: "old"}, {ID: "b", PublicName: "new"}, {ID: "c", PublicName: "token"}, {ID: "d", PublicName: "unpriced"}}
	c.Prices = []domain.Price{
		{ModelID: "a", Currency: "USD", BillingType: domain.RequestBilling, PerRequest: catalogMoney("1")},
		{ModelID: "b", Currency: "CNY", BillingType: domain.RequestBilling, PerRequest: catalogMoney("0.26")},
		{ModelID: "c", Currency: "CNY", BillingType: domain.TokenBilling, Input: catalogMoney("3.75"), Output: catalogMoney("18.75"), CacheRead: catalogMoney("0"), CacheWrite: catalogMoney("4.6875")},
	}
	want := map[string]string{"old": `tier("request", fixed(1))`, "new": `tier("request", fixed(0.26))`, "token": `tier("base", p * 3.75 + c * 18.75 + cr * 0 + cc * 4.6875 + cc1h * 4.6875 + cc12h * 4.6875)`}
	for _, settings := range []*domain.PricingExport{nil, {Mode: "legacy_usd", CNYPerUnit: *catalogMoney("7.3")}, {Mode: "cny", CNYPerUnit: *catalogMoney("1")}} {
		c.Settings.PricingExport = settings
		cat, e := Build(c)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := cat.Pricing(3)
		if e != nil {
			t.Fatal(e)
		}
		var doc struct{ Data json.RawMessage }
		if e = json.Unmarshal(raw, &doc); e != nil {
			t.Fatal(e)
		}
		parsed, e := testcontract.ParseSilvermoonPricing(doc.Data)
		if e != nil {
			t.Fatal(e)
		}
		modes := parsed["billing_mode"].(map[string]any)
		exprs := parsed["billing_expr"].(map[string]any)
		if len(modes) != 3 || len(parsed) != 2 {
			t.Fatal(parsed)
		}
		for name, expr := range want {
			if modes[name] != "tiered_expr" || exprs[name] != expr {
				t.Fatal(name, parsed)
			}
		}
	}
}
