package catalog

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestCatalogSkipsUnpricedAndRejectsZeroInputNonzeroPrices(t *testing.T) {
	c := domain.EmptyConfig()
	c.Models = []domain.Model{{ID: "m", PublicName: "m"}}
	unpriced, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	quote, _ := unpriced.Pricing(1)
	models, _ := unpriced.Complete(1)
	if strings.Contains(string(quote), `"model_name":"m"`) || !strings.Contains(string(models), `"id":"m"`) {
		t.Fatal(string(quote), string(models))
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

func TestOptionalCachePriceExport(t *testing.T) {
	for _, free := range []bool{false, true} {
		for _, readOn := range []bool{false, true} {
			for _, writeOn := range []bool{false, true} {
				c := domain.EmptyConfig()
				c.Models = []domain.Model{{ID: "m", PublicName: "m"}}
				input, output, read, write := domain.Money(2*domain.MoneyScale), domain.Money(10*domain.MoneyScale), domain.Money(0), domain.Money(domain.MoneyScale)
				if free {
					input, output, write = 0, 0, 0
				}
				p := domain.Price{ModelID: "m", BillingType: domain.TokenBilling, Input: &input, Output: &output, FreeConfirmed: free}
				if readOn {
					p.CacheRead = &read
				}
				if writeOn {
					p.CacheWrite = &write
				}
				c.Prices = []domain.Price{p}
				out, err := Build(c)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := out.Pricing(1)
				if err != nil {
					t.Fatal(err)
				}
				var body struct{ Data []map[string]json.RawMessage }
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				for field, enabled := range map[string]bool{"cache_ratio": readOn, "create_cache_ratio": writeOn} {
					value, present := body.Data[0][field]
					if present != enabled {
						t.Fatalf("%s present=%v enabled=%v: %s", field, present, enabled, raw)
					}
					if enabled && field == "cache_ratio" && !free && string(value) != "0" {
						t.Fatal("explicit zero cache price lost", string(raw))
					}
				}
			}
		}
	}
}
