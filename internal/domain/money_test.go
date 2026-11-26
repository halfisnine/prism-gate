package domain

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"testing"
)

func TestMoneyExactBoundsAndJSON(t *testing.T) {
	for _, value := range []string{"0", "0.000000001", "0.1", "2.5", "9223372036.854775807"} {
		m, err := ParseMoney(value)
		if err != nil {
			t.Fatalf("parse %s: %v", value, err)
		}
		encoded, _ := json.Marshal(m)
		var restored Money
		if json.Unmarshal(encoded, &restored) != nil || m != restored {
			t.Fatalf("not exact: %s", value)
		}
	}
	for _, value := range []string{"", "-1", "01", ".1", "1.", "1e2", "NaN", "0.0000000001", "9223372036.854775808", " 1", "1\n"} {
		if _, err := ParseMoney(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	for _, raw := range []string{"1.1", "null", "true", "{}"} {
		var m Money
		if json.Unmarshal([]byte(raw), &m) == nil {
			t.Errorf("accepted money %s", raw)
		}
	}
	a, _ := ParseMoney("0.1")
	factor, _ := ParseMoney("3")
	product, err := a.Multiply(factor)
	if err != nil || product.String() != "0.3" {
		t.Fatal(product, err)
	}
	half, _ := ParseMoney("0.5")
	rounded, err := Money(1).Multiply(half)
	if err != nil || rounded != 1 {
		t.Fatal("half-up failure", rounded, err)
	}
	if _, err := Money(math.MaxInt64).Add(1); err == nil {
		t.Fatal("addition overflow accepted")
	}
	if _, err := Money(math.MaxInt64).Multiply(factor); err == nil {
		t.Fatal("multiplication overflow accepted")
	}
}
func TestPricePresenceAndStrictContract(t *testing.T) {
	var change PriceChange
	if err := DecodeStrict([]byte(`{"draft_revision":1,"model_id":"m","values":{"input_usd_per_million":null,"output_usd_per_million":"0"}}`), &change); err != nil {
		t.Fatal(err)
	}
	if _, ok := change.Values["cache_read_usd_per_million"]; ok {
		t.Fatal("missing value became present")
	}
	if value, ok := change.Values["input_usd_per_million"]; !ok || value != nil {
		t.Fatal("explicit null lost")
	}
	if value := change.Values["output_usd_per_million"]; value == nil || *value != 0 {
		t.Fatal("explicit zero lost")
	}
	for _, raw := range []string{`{"draft_revision":1,"settings":{"attempt_policy":{"mode":"magic"}}}`, `{"draft_revision":1,"settings":{},"secret":"bad"}`, `{} {}`} {
		var patch SettingsPatch
		if DecodeStrict([]byte(raw), &patch) == nil {
			t.Fatal("invalid request accepted")
		}
	}
}

func TestMoneySchemaMatchesParser(t *testing.T) {
	pattern := regexp.MustCompile(MoneyJSONPattern())
	values := []string{"0", "0.000000001", "1.0000000000", "01", "-1", "1e2", "9999999999.000000000", "9223372036.854775807", "9223372036.854775808", "9223372036.9", "9223372036.85", "9223372036.86", "9223372036.854775800", "9223372035.999999999"}
	for i := int64(-200); i < 200; i++ {
		values = append(values, fmt.Sprintf("9223372036.%09d", 854775807+i))
	}
	for _, value := range values {
		_, err := ParseMoney(value)
		if pattern.MatchString(value) != (err == nil) {
			t.Fatalf("schema/parser disagree for %q", value)
		}
	}
}
