package domain

import "testing"

func TestQualityDefaultsAndFingerprintAuthentication(t *testing.T) {
	ch := Channel{Adapter: NewAPI, BaseURL: "https://supplier.test/v1"}
	s, e := PrepareQualitySource(ch, QualitySourceWrite{Source: QualitySource{Enabled: true, SecretRef: "client-injected"}})
	if e != nil || s.Hours != 24 || s.URL != "https://supplier.test/api/perf-metrics/summary" || s.Auth != "none" || s.SecretRef != "" {
		t.Fatal(s, e)
	}
	for _, u := range []string{"ftp://supplier.test/api/perf-metrics/summary", "https://u:p@supplier.test/api/perf-metrics/summary", "https://supplier.test/api/perf-metrics/summary?token=private", "https://supplier.test/wrong"} {
		s.URL = u
		if s.Validate() == nil {
			t.Fatal(u)
		}
	}
	ch.PricingSource = &PricingSource{URL: "https://supplier.test/api/pricing", SecretRef: "old"}
	s, e = PrepareQualitySource(ch, QualitySourceWrite{Source: QualitySource{Enabled: true, Auth: "pricing"}})
	if e != nil {
		t.Fatal(e)
	}
	ch.QualitySource = &s
	a := QualityFingerprint(ch)
	ch.PricingSource.SecretRef = "new"
	if a == QualityFingerprint(ch) {
		t.Fatal("credential change not invalidated")
	}
	if !SameOrigin("https://SUPPLIER.test:443/a", "https://supplier.test/b") || SameOrigin("https://supplier.test", "http://supplier.test") || SameOrigin("https://supplier.test", "https://supplier.test.attacker.test") {
		t.Fatal("origin validation")
	}
}
