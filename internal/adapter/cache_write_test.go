package adapter

import "testing"

func TestNewAPICacheWriteDurationsFixedAndTiered(t *testing.T) {
	for _, expr := range []string{`p*2+c*4+cc*3+cc1h*5+cc12h*0`, `len<=100000?p*2+c*4+cc*3+cc1h*5+cc12h*0:p*4+c*8+cc1h*7+cc12h*9`} {
		out, e := ParseNewAPIPricing(expressionDocument(expr), pricingSource())
		if e != nil || out.Items[0].Error != "" {
			t.Fatal(out, e)
		}
		p := out.Items[0]
		q, page := p.QuoteAmounts, p.PagePrice
		if p.Tiered != nil {
			q = p.Tiered.At(100000)
			v := p.PageTiered.At(100000)
			page = &v
			last := p.Tiered.At(100001)
			if last.CacheWrite != nil || last.CacheWrite1h.String() != "0.0175" || last.CacheWrite12h.String() != "0.0225" {
				t.Fatal(last)
			}
		}
		if q.CacheWriteMode != "duration" || q.CacheWrite.String() != "0.0075" || q.CacheWrite1h.String() != "0.0125" || q.CacheWrite12h.String() != "0" || page.CacheWrite1h.String() != "2.5" {
			t.Fatal(p, q, page)
		}
	}
	out, e := ParseNewAPIPricing(expressionDocument(`p*2+cc12h*3`), pricingSource())
	if e != nil || out.Items[0].Error != "" || out.Items[0].CacheWrite != nil || out.Items[0].CacheWrite1h != nil || out.Items[0].CacheWrite12h.String() != "0.0075" {
		t.Fatal(out, e)
	}
}
