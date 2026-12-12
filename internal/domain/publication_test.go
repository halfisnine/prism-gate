package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func publishableConfig() BusinessConfig {
	c := EmptyConfig()
	c.Channels = []Channel{{ID: "ch_a", Name: "channel", Adapter: NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []Protocol{Chat}, RouteIdentityID: "identity_a", IPRewrite: IPRewrite{Headers: []string{}, Addresses: []string{}, Bindings: map[string]string{}}}}
	c.Keys = []KeyConfig{{ID: "key_a", Name: "key", ChannelID: "ch_a", SecretRef: "secret_a"}}
	c.Models = []Model{{ID: "model_a", PublicName: "public-a", ChannelID: "ch_a", Protocols: []Protocol{Chat}, RoutingStrategy: RoundRobin, Routes: []TargetRoute{{ID: "route_a", DownstreamName: "target-a", Enabled: true, Weight: 1}}}}
	one := Money(1000000000)
	c.Prices = []Price{{ModelID: "model_a", BillingType: TokenBilling, Input: &one, Output: &one, CacheRead: &one, CacheWrite: &one}}
	return c
}
func TestPublicationConfigValidation(t *testing.T) {
	if err := ValidateConfig(publishableConfig(), 7200); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*BusinessConfig)
	}{
		{"channel-reference", func(c *BusinessConfig) { c.Models[0].ChannelID = "missing" }},
		{"duplicate-model", func(c *BusinessConfig) { c.Models = append(c.Models, c.Models[0]) }},
		{"duplicate-channel", func(c *BusinessConfig) { c.Channels = append(c.Channels, c.Channels[0]) }},
		{"duplicate-route-identity", func(c *BusinessConfig) {
			next := c.Channels[0]
			next.ID = "ch_b"
			c.Channels = append(c.Channels, next)
		}},
		{"duplicate-key", func(c *BusinessConfig) { c.Keys = append(c.Keys, c.Keys[0]) }},
		{"credential-reference", func(c *BusinessConfig) { c.Keys[0].SecretRef = "" }},
		{"invalid-note", func(c *BusinessConfig) { c.Keys[0].Note = "bad\x00note" }},
		{"protocol-mismatch", func(c *BusinessConfig) { c.Models[0].Protocols = []Protocol{Gemini} }},
		{"duplicate-route", func(c *BusinessConfig) { c.Models[0].Routes = append(c.Models[0].Routes, c.Models[0].Routes[0]) }},
		{"invalid-weight", func(c *BusinessConfig) { c.Models[0].Routes[0].Weight = 0 }},
		{"no-enabled-target", func(c *BusinessConfig) { c.Models[0].Routes[0].Enabled = false }},
		{"incomplete-enabled-price", func(c *BusinessConfig) { c.Prices[0].Input = nil }},
		{"duplicate-price", func(c *BusinessConfig) { c.Prices = append(c.Prices, c.Prices[0]) }},
		{"dangling-price", func(c *BusinessConfig) { c.Prices[0].ModelID = "unknown" }},
		{"protected-header", func(c *BusinessConfig) { c.Channels[0].HeaderSet = map[string]string{"Authorization": "forbidden"} }},
		{"invalid-ip", func(c *BusinessConfig) { c.Channels[0].IPRewrite.Addresses = []string{"bad"} }},
		{"non-normalized-ip", func(c *BusinessConfig) { c.Channels[0].IPRewrite.Addresses = []string{"::ffff:192.0.2.1"} }},
		{"binding-outside-pool", func(c *BusinessConfig) { c.Channels[0].IPRewrite.Bindings = map[string]string{"key_a": "192.0.2.1"} }},
		{"timeout-protection", func(c *BusinessConfig) { c.Settings.Timeouts.Total = 7201 }},
		{"config-size", func(c *BusinessConfig) { c.Keys[0].Note = strings.Repeat("a", MaxConfigBytes) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := publishableConfig()
			tt.mutate(&c)
			if err := ValidateConfig(c, 7200); err == nil {
				t.Fatal("invalid publication accepted")
			}
		})
	}
	c := publishableConfig()
	c.Prices[0].Input = moneyPtr(t, "0")
	if err := ValidateConfig(c, 7200); err != nil {
		t.Fatal("zero input positive output rejected", err)
	}
	c.Prices = nil
	if err := ValidateConfig(c, 7200); err != nil {
		t.Fatal("unpriced model rejected", err)
	}
	c.Settings.Timeouts.Total = 5000
	if err := ValidateConfig(c, 7200); err != nil {
		t.Fatal("hardcoded 3600 cap", err)
	}
}
func TestDifferencesExcludeRawValuesAndOrder(t *testing.T) {
	before := publishableConfig()
	before.SchemaVersion = 5
	before.Models[0].RoutingPolicy = LegacyRoutingPolicy()
	raw, _ := json.Marshal(before)
	after, _ := DecodeConfig(raw)
	after.Channels[0].HeaderSet = map[string]string{"X-Test": "private-value"}
	after.Keys[0].SecretRef = "secret_replaced"
	diff := Differences(before, after)
	encoded, _ := json.Marshal(diff)
	if len(diff) != 2 || strings.Contains(string(encoded), "private-value") || strings.Contains(string(encoded), "secret_replaced") {
		t.Fatal(string(encoded))
	}
}

func TestAllAttemptPolicySurvivesConfigRoundTrip(t *testing.T) {
	c := publishableConfig()
	c.Settings.AttemptPolicy = AttemptPolicy{Mode: All}
	raw, _ := json.Marshal(c)
	decoded, err := DecodeConfig(raw)
	if err != nil || decoded.Settings.AttemptPolicy.MaxAttempts != 0 {
		t.Fatal("all inherited limited count", err, decoded.Settings.AttemptPolicy)
	}
	if err = ValidateConfig(decoded, 3600); err != nil {
		t.Fatal(err)
	}
	if err = DecodeStrict([]byte(`{"mode":"all","unknown":3}`), &decoded.Settings.AttemptPolicy); err == nil {
		t.Fatal("unknown policy field accepted")
	}
}

func TestDetailedDifferencesExactValuesAndBoundedUnicodePreview(t *testing.T) {
	before := publishableConfig()
	before.SchemaVersion = 5
	before.Models[0].RoutingPolicy = LegacyRoutingPolicy()
	raw, _ := json.Marshal(before)
	after, _ := DecodeConfig(raw)
	price, _ := ParseMoney("1.234567891")
	after.Prices[0].Input = &price
	detailed := DifferencesWithValues(before, after)
	found := false
	for _, d := range detailed {
		for _, v := range d.Values {
			if v.Field == "input_usd_per_million" {
				if v.Before == nil || *v.Before != `"1"` || v.After == nil || *v.After != `"1.234567891"` {
					t.Fatal(v)
				}
				found = true
			}
		}
	}
	if !found {
		t.Fatal("missing exact price diff")
	}
	after.Channels = nil
	for i := 0; i < 100; i++ {
		ch := before.Channels[0]
		ch.ID = fmt.Sprintf("channel_%d", i)
		ch.HeaderSet = map[string]string{"X-Large": strings.Repeat("中文", 4000)}
		after.Channels = append(after.Channels, ch)
	}
	total, truncated := 0, false
	for _, d := range DifferencesWithValues(before, after) {
		for _, v := range d.Values {
			for _, p := range []*string{v.Before, v.After} {
				if p != nil {
					total += len(*p)
					if !utf8.ValidString(*p) {
						t.Fatal("invalid UTF8 preview")
					}
				}
			}
			truncated = truncated || v.BeforeTruncated || v.AfterTruncated
		}
	}
	if total > 128<<10 || !truncated {
		t.Fatal("preview budget not bounded", total, truncated)
	}
}
