package adapter

import "testing"

func TestSourceBillingClassification(t *testing.T) {
	raw := []byte(`{"success":true,"group_ratio":{"default":1},"data":[
 {"model_name":"[次]actually-token","quota_type":0,"model_ratio":1,"completion_ratio":2,"enable_groups":["default"]},
 {"model_name":"request","quota_type":1,"model_price":3,"enable_groups":["default"]},
 {"model_name":"fixed","quota_type":0,"billing_mode":"tiered_expr","billing_expr":"fixed(3)","enable_groups":["default"]},
 {"model_name":"complex","quota_type":0,"billing_mode":"tiered_expr","billing_expr":"tier(\"a\",p*1)+tier(\"b\",p*2)","enable_groups":["default"]},
 {"model_name":"unknown","quota_type":0,"billing_mode":"future","enable_groups":["default"]},
 {"model_name":"audio","quota_type":0,"audio_ratio":1,"enable_groups":["default"]}]}`)
	out, err := ParseNewAPIPricing(raw, pricingSource())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"token", "request", "request", "complex", "unknown", "complex"} {
		if out.Items[i].BillingKind != want {
			t.Fatalf("%s: %s != %s", out.Items[i].ModelName, out.Items[i].BillingKind, want)
		}
	}
	for _, i := range []int{3, 4, 5} {
		if out.Items[i].Error == "" || out.Items[i].Input != nil {
			t.Fatal("unsupported price became usable", out.Items[i])
		}
	}
}
