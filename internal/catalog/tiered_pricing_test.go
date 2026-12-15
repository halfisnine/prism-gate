package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/testcontract"
)

func TestTieredFormalQuoteExportsAllBoundariesAndSilvermoonContract(t *testing.T) {
	for _, basis := range []string{"context_length", "input_tokens"} {
		a, b := int64(100000), int64(200000)
		c := domain.EmptyConfig()
		c.Models = []domain.Model{{ID: "m", PublicName: "tiered"}}
		c.Prices = []domain.Price{{ModelID: "m", BillingType: domain.TokenBilling, Tiered: &domain.TieredQuote{Basis: basis, Tiers: []domain.QuoteTier{
			{UpTo: &a, QuoteAmounts: domain.QuoteAmounts{Input: catalogMoney("0.004"), Output: catalogMoney("0.02"), CacheRead: catalogMoney("0")}},
			{UpTo: &b, QuoteAmounts: domain.QuoteAmounts{Input: catalogMoney("0.02"), Output: catalogMoney("0.1"), CacheWrite: catalogMoney("0.03")}},
			{QuoteAmounts: domain.QuoteAmounts{Input: catalogMoney("1"), Output: catalogMoney("5"), AudioInput: catalogMoney("0.3")}},
		}}}}
		out, err := Build(c)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := out.Pricing(1)
		var doc struct{ Data json.RawMessage }
		if err = json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		parsed, err := testcontract.ParseSilvermoonPricing(doc.Data)
		if err != nil {
			t.Fatal(err)
		}
		expr := parsed["billing_expr"].(map[string]any)["tiered"].(string)
		variable := "len"
		if basis == "input_tokens" {
			variable = "p"
		}
		for _, fragment := range []string{variable + " <= 100000 ?", variable + " <= 200000 ?", `tier("tier_3", p * 1 + c * 5 + ai * 0.3)`, `cc1h * 0.03`, `cc12h * 0.03`, `cr * 0`} {
			if !strings.Contains(expr, fragment) {
				t.Fatal(expr, fragment)
			}
		}
		if strings.Contains(string(raw), "model_ratio") {
			t.Fatal("legacy quote exported")
		}
	}
}
