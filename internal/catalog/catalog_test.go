package catalog

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestCatalogRejectsMissingAndZeroInputNonzeroPrices(t *testing.T) {
	c := domain.EmptyConfig()
	c.Models = []domain.Model{{ID: "m", PublicName: "m"}}
	if _, err := Build(c); err == nil {
		t.Fatal("missing price exported")
	}
	z, one := domain.Money(0), domain.Money(1)
	c.Prices = []domain.Price{{ModelID: "m", BillingType: domain.TokenBilling, Input: &z, Output: &one, CacheRead: &z, CacheWrite: &z}}
	if _, err := Build(c); err == nil {
		t.Fatal("unrepresentable zero input exported")
	}
	max := domain.Money(9223372036854775807)
	c.Prices[0].Input = &max
	c.Prices[0].CacheRead = &one
	out, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := out.Pricing(1)
	if strings.Contains(string(raw), `"cache_ratio":0,`) {
		t.Fatal("positive tiny ratio became zero", string(raw))
	}
}
