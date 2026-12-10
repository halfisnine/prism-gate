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
func TestCNYExportPendingMixedUnitsAndSilvermoonContract(t *testing.T) {
	c := domain.EmptyConfig()
	c.Models = []domain.Model{{ID: "a", PublicName: "old"}, {ID: "b", PublicName: "new"}}
	c.Prices = []domain.Price{{ModelID: "a", BillingType: domain.RequestBilling, PerRequest: catalogMoney("1")}, {ModelID: "b", Currency: "CNY", BillingType: domain.RequestBilling, PerRequest: catalogMoney("7.3")}}
	cat, e := Build(c)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := cat.Pricing(1)
	var doc struct{ Data json.RawMessage }
	json.Unmarshal(raw, &doc)
	parsed, e := testcontract.ParseSilvermoonPricing(doc.Data)
	if e != nil || len(parsed["model_price"].(map[string]any)) != 1 {
		t.Fatal(string(raw), e)
	}
	c.Settings.PricingExport = &domain.PricingExport{Mode: "legacy_usd", CNYPerUnit: *catalogMoney("7.3")}
	cat, e = Build(c)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ = cat.Pricing(2)
	json.Unmarshal(raw, &doc)
	parsed, e = testcontract.ParseSilvermoonPricing(doc.Data)
	prices := parsed["model_price"].(map[string]any)
	if e != nil || prices["old"] != float64(1) || prices["new"] != float64(1) {
		t.Fatal(parsed, e)
	}
	c.Prices[1] = domain.Price{ModelID: "b", Currency: "CNY", BillingType: domain.TokenBilling, Input: catalogMoney("14.6"), Output: catalogMoney("43.8"), CacheRead: catalogMoney("0")}
	cat, e = Build(c)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ = cat.Pricing(3)
	json.Unmarshal(raw, &doc)
	parsed, e = testcontract.ParseSilvermoonPricing(doc.Data)
	if e != nil || parsed["model_ratio"].(map[string]any)["new"] != float64(1) || parsed["completion_ratio"].(map[string]any)["new"] != float64(3) {
		t.Fatal(parsed, e)
	}
	c.Prices[1].Input = catalogMoney("0")
	c.Prices[1].Output = catalogMoney("0")
	c.Prices[1].FreeConfirmed = true
	if _, e = Build(c); e != nil {
		t.Fatal(e)
	}
	c.Prices[1].Output = catalogMoney("1")
	if _, e = Build(c); e == nil {
		t.Fatal("unrepresentable zero input")
	}
}
