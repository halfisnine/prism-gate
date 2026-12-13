package domain

import (
	"encoding/json"
	"testing"
)

func TestLegacyUnknownSourceDoesNotHideWholeSnapshot(t *testing.T) {
	var snapshot PricingResult
	err := json.Unmarshal([]byte(`{"items":[{"model_name":"valid","billing_type":"request","per_request":"2"},{"model_name":"unknown","billing_type":"","error":"未知计费类型"}]}`), &snapshot)
	if err != nil || len(snapshot.Items) != 2 || snapshot.Items[0].PerRequest == nil || snapshot.Items[0].PerRequest.String() != "2" || snapshot.Items[1].BillingType != "" {
		t.Fatal(snapshot, err)
	}
	for _, raw := range []string{`{"billing_type":""}`, `{"billing_type":"future","error":"unsupported"}`} {
		var price SourcePrice
		if json.Unmarshal([]byte(raw), &price) == nil {
			t.Fatal("nonlegacy source billing accepted", raw)
		}
	}
	var formal FormalQuote
	if json.Unmarshal([]byte(`{"billing_type":""}`), &formal) == nil {
		t.Fatal("formal billing validation weakened")
	}
}
