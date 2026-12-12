package domain

import "testing"

func moneyPtr(t *testing.T, s string) *Money {
	t.Helper()
	v, e := ParseMoney(s)
	if e != nil {
		t.Fatal(e)
	}
	return &v
}
func TestPrecisePriceOperationsAndPublishGate(t *testing.T) {
	for _, tc := range []struct{ old, op, value, want string }{{"0.1", "multiply", "3", "0.3"}, {"0.1", "add", "0.2", "0.3"}, {"2", "up", "20", "2.4"}, {"2", "down", "20", "1.6"}, {"0.000000001", "multiply", "0.5", "0.000000001"}, {"0.000000001", "down", "50", "0.000000001"}, {"10", "set", "0", "0"}} {
		got, e := AdjustPrice(*moneyPtr(t, tc.old), tc.op, *moneyPtr(t, tc.value))
		if e != nil || got.String() != tc.want {
			t.Fatalf("%+v got %s %v", tc, got.String(), e)
		}
	}
	if _, e := AdjustPrice(*moneyPtr(t, "9223372036.854775807"), "up", *moneyPtr(t, "1")); e == nil {
		t.Fatal("overflow accepted")
	}
	if _, e := AdjustPrice(1, "down", *moneyPtr(t, "100.000000001")); e == nil {
		t.Fatal("negative price accepted")
	}
	p := Price{BillingType: TokenBilling, Input: moneyPtr(t, "2"), Output: moneyPtr(t, "10"), CacheRead: moneyPtr(t, "0.2"), CacheWrite: moneyPtr(t, "2.5")}
	if e := p.ValidatePublish(); e != nil {
		t.Fatal(e)
	}
	ratio, e := PriceRatio(*p.Output, *p.Input)
	if e != nil || ratio.RatString() != "5" {
		t.Fatal("inexact ratio")
	}
	p.Input = moneyPtr(t, "0")
	if e := p.ValidatePublish(); e != nil {
		t.Fatal("absolute output price with zero input rejected", e)
	}
	if _, e := PriceRatio(1, 0); e == nil {
		t.Fatal("division by zero allowed")
	}
	p.Output = moneyPtr(t, "0")
	p.CacheRead = moneyPtr(t, "0")
	p.CacheWrite = moneyPtr(t, "0")
	if e := p.ValidatePublish(); e == nil {
		t.Fatal("free without confirmation")
	}
	p.FreeConfirmed = true
	if e := p.ValidatePublish(); e != nil {
		t.Fatal(e)
	}
	p.CacheWrite = nil
	if e := p.ValidatePublish(); e != nil {
		t.Fatal("disabled cache write must not block confirmed free pricing", e)
	}
	p = Price{BillingType: RequestBilling, PerRequest: moneyPtr(t, "0"), FreeConfirmed: true}
	if e := p.ValidatePublish(); e != nil {
		t.Fatal(e)
	}
}

func TestCachePricesAreOptionalAndZeroIsEnabled(t *testing.T) {
	for _, caches := range []struct{ read, write *Money }{
		{}, {moneyPtr(t, "0"), nil}, {nil, moneyPtr(t, "0")},
		{moneyPtr(t, "0.2"), moneyPtr(t, "2.5")},
	} {
		p := Price{BillingType: TokenBilling, Input: moneyPtr(t, "2"), Output: moneyPtr(t, "10"), CacheRead: caches.read, CacheWrite: caches.write}
		if err := p.ValidatePublish(); err != nil {
			t.Fatal(err)
		}
		want := 2
		if caches.read != nil {
			want++
		}
		if caches.write != nil {
			want++
		}
		if len(p.ApplicableFields()) != want {
			t.Fatal(p.ApplicableFields())
		}
		p.Input = nil
		if p.ValidatePublish() == nil {
			t.Fatal("missing input accepted")
		}
		p.Input, p.Output = moneyPtr(t, "2"), nil
		if p.ValidatePublish() == nil {
			t.Fatal("missing output accepted")
		}
	}
	p := Price{BillingType: TokenBilling, Input: moneyPtr(t, "0"), Output: moneyPtr(t, "0")}
	if p.ValidatePublish() == nil {
		t.Fatal("unconfirmed free price accepted")
	}
	p.FreeConfirmed = true
	if err := p.ValidatePublish(); err != nil {
		t.Fatal(err)
	}
	p.CacheRead = moneyPtr(t, "1")
	if err := p.ValidatePublish(); err != nil {
		t.Fatal("absolute cache price with zero input rejected", err)
	}
}
