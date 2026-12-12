package catalog

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestCatalogUnpricedZeroInputAndExtremePrices(t *testing.T) {
	c := domain.EmptyConfig()
	c.Models = []domain.Model{{ID: "m", PublicName: "m"}}
	out, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	quote, _ := out.Pricing(1)
	models, _ := out.Complete(1)
	if strings.Contains(string(quote), `"model_name":"m"`) || !strings.Contains(string(models), `"id":"m"`) {
		t.Fatal(string(quote), string(models))
	}
	c.Prices = []domain.Price{{ModelID: "m", BillingType: domain.TokenBilling, Input: catalogMoney("0"), Output: catalogMoney("1"), CacheRead: catalogMoney("0.000000001")}}
	out, err = Build(c)
	if err != nil {
		t.Fatal(err)
	}
	quote, _ = out.Pricing(1)
	var doc struct {
		Data []struct {
			Expr string `json:"billing_expr"`
		}
	}
	json.Unmarshal(quote, &doc)
	if doc.Data[0].Expr != `tier("base", p * 0 + c * 1 + cr * 0.000000001)` {
		t.Fatal(string(quote))
	}
	max := domain.Money(9223372036854775807)
	c.Prices[0].Input = &max
	out, err = Build(c)
	if err != nil {
		t.Fatal(err)
	}
	quote, _ = out.Pricing(1)
	if !strings.Contains(string(quote), `9223372036.854775807`) {
		t.Fatal(string(quote))
	}
}
func TestOptionalCachePriceExport(t *testing.T) {
	for _, free := range []bool{false, true} {
		for _, readOn := range []bool{false, true} {
			for _, writeOn := range []bool{false, true} {
				c := domain.EmptyConfig()
				c.Models = []domain.Model{{ID: "m", PublicName: "m"}}
				p := domain.Price{ModelID: "m", BillingType: domain.TokenBilling, Input: catalogMoney("2"), Output: catalogMoney("10"), FreeConfirmed: free}
				if free {
					p.Input = catalogMoney("0")
					p.Output = catalogMoney("0")
				}
				if readOn {
					p.CacheRead = catalogMoney("0")
				}
				if writeOn {
					p.CacheWrite = catalogMoney("1")
					if free {
						p.CacheWrite = catalogMoney("0")
					}
				}
				c.Prices = []domain.Price{p}
				out, err := Build(c)
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := out.Pricing(1)
				var doc struct{ Data []map[string]any }
				if err = json.Unmarshal(raw, &doc); err != nil {
					t.Fatal(err)
				}
				row := doc.Data[0]
				expr := row["billing_expr"].(string)
				for field, enabled := range map[string]bool{"cr": readOn, "cc": writeOn, "cc1h": writeOn, "cc12h": writeOn} {
					if strings.Contains(expr, " + "+field+" * ") != enabled {
						t.Fatal(field, enabled, expr)
					}
				}
				for _, field := range []string{"model_ratio", "model_price", "completion_ratio", "cache_ratio", "create_cache_ratio"} {
					if _, ok := row[field]; ok {
						t.Fatal("legacy field", field)
					}
				}
			}
		}
	}
}
