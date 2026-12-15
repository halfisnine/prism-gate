package catalog

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestCacheWriteDurationExportAndLegacyUnchanged(t *testing.T) {
	old := domain.QuoteAmounts{Input: catalogMoney("1"), Output: catalogMoney("2"), CacheWrite: catalogMoney("3")}
	if got := tokenExpression("a", old); got != `tier("a", p * 1 + c * 2 + cc * 3 + cc1h * 3 + cc12h * 3)` {
		t.Fatal(got)
	}
	q := domain.QuoteAmounts{Input: catalogMoney("1"), Output: catalogMoney("2"), CacheWriteMode: "duration", CacheWrite: catalogMoney("3"), CacheWrite1h: catalogMoney("5"), CacheWrite12h: catalogMoney("0")}
	if got := tokenExpression("a", q); got != `tier("a", p * 1 + c * 2 + cc * 3 + cc1h * 5 + cc12h * 0)` {
		t.Fatal(got)
	}
	q.CacheWrite1h = nil
	if got := tokenExpression("a", q); strings.Contains(got, "cc1h") || !strings.Contains(got, "cc12h * 0") {
		t.Fatal(got)
	}
}

func TestDurationTierMissingPricesUseExactSilvermoonFallback(t *testing.T) {
	upper := int64(100000)
	first := domain.QuoteAmounts{Input: catalogMoney("1"), Output: catalogMoney("2"), CacheWriteMode: "duration", CacheWrite: catalogMoney("1.25")}
	second := domain.QuoteAmounts{Input: catalogMoney("2"), Output: catalogMoney("4"), CacheWriteMode: "duration", CacheWrite1h: catalogMoney("4"), CacheWrite12h: catalogMoney("8")}
	q := domain.TieredQuote{Basis: "context_length", Tiers: []domain.QuoteTier{{UpTo: &upper, QuoteAmounts: first}, {QuoteAmounts: second}}}
	want := `len <= 100000 ? tier("tier_1", p * 1 + c * 2 + cc * 1.25 + cc1h * 2 + cc12h * 2.5) : tier("tier_2", p * 2 + c * 4 + cc * 2 + cc1h * 4 + cc12h * 8)`
	if got := tieredExpression(q); got != want {
		t.Fatal(got)
	}
	q.Tiers[0].CacheWrite = catalogMoney("0.000000001")
	if got := tieredExpression(q); !strings.Contains(got, "cc1h * 0.0000000016") {
		t.Fatal(got)
	}
	q.Tiers[0].CacheWrite12h = catalogMoney("0")
	if got := tieredExpression(q); !strings.Contains(got, "cc12h * 0)") {
		t.Fatal(got)
	}
	if q.Tiers[0].CacheWrite1h != nil || q.Tiers[1].CacheWrite != nil {
		t.Fatal("export mutated saved quote")
	}
}
