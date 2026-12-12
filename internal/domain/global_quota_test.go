package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestGlobalQuotaValidationModesAndLimits(t *testing.T) {
	rule := QuotaRule{ID: "shared", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "balance"}
	groups := map[Adapter][]QuotaRule{NewAPI: {rule}, Sub2API: {rule}, Compatible: {rule}}
	if _, err := CompileGlobalQuotaRules(groups); err != nil {
		t.Fatal(err)
	}
	groups[Adapter("unknown")] = nil
	if _, err := CompileGlobalQuotaRules(groups); err == nil {
		t.Fatal("unknown adapter accepted")
	}
	delete(groups, Adapter("unknown"))
	rules := []QuotaRule{}
	for i := 0; i < 32; i++ {
		r := rule
		r.ID = fmt.Sprintf("r_%d", i)
		rules = append(rules, r)
	}
	groups[NewAPI] = rules
	globals, err := CompileGlobalQuotaRules(groups)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := MergeQuotaRules(Channel{QuotaMode: "inherit", QuotaRules: rules}, globals[NewAPI])
	if err != nil || len(merged) != 64 {
		t.Fatal(len(merged), err)
	}
	if merged[0].Origin != "channel" || merged[32].Origin != "global" {
		t.Fatal("origin lost")
	}
	groups[NewAPI] = append(rules, rule)
	if _, err = CompileGlobalQuotaRules(groups); err == nil {
		t.Fatal("33 globals accepted")
	}
	for _, mode := range []string{"", "local", "inherit", "disabled", "invalid"} {
		got, err := MergeQuotaRules(Channel{QuotaMode: mode, QuotaRules: []QuotaRule{rule}}, globals[Sub2API])
		want := 1
		if mode == "inherit" {
			want = 2
		}
		if mode == "disabled" {
			want = 0
		}
		if mode == "invalid" {
			if err == nil {
				t.Fatal("invalid mode accepted")
			}
			continue
		}
		if err != nil || len(got) != want {
			t.Fatal(mode, len(got), err)
		}
	}
	in := ChannelInput{Name: "example", Adapter: NewAPI}
	ch := Channel{QuotaMode: "inherit"}
	in.Apply(&ch)
	if ch.QuotaMode != "inherit" {
		t.Fatal("omission overwrote mode")
	}
	disabled := "disabled"
	in.QuotaMode = &disabled
	in.Apply(&ch)
	if ch.QuotaMode != disabled {
		t.Fatal(ch)
	}
	fresh := Channel{}
	in.QuotaMode = nil
	in.Apply(&fresh)
	if fresh.QuotaMode != "" {
		t.Fatal("new default changed")
	}
}

func TestGlobalQuotaOldConfigRoundTripDoesNotOptIn(t *testing.T) {
	c := EmptyConfig()
	c.Channels = []Channel{{ID: "old", Adapter: NewAPI, QuotaRules: DefaultQuotaRules(NewAPI)}}
	raw, _ := json.Marshal(c)
	for i := 0; i < 2; i++ {
		got, err := DecodeConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got.SchemaVersion != 7 || got.Channels[0].QuotaMode != "" || len(got.Settings.GlobalQuotaRules) != 0 {
			t.Fatal("legacy behavior changed")
		}
		raw, _ = json.Marshal(got)
		if strings.Contains(string(raw), "quota_mode") || strings.Contains(string(raw), "global_quota_rules") {
			t.Fatal("injected defaults")
		}
	}
}

func TestGlobalQuotaValidationAllocationsDoNotMultiplyByChannels(t *testing.T) {
	build := func(n int, global bool) BusinessConfig {
		c := EmptyConfig()
		c.SchemaVersion = 7
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("ch_%d", i)
			c.Channels = append(c.Channels, Channel{ID: id, Name: id, RouteIdentityID: "identity_" + id, Adapter: NewAPI, Enabled: true, BaseURL: "https://example.test", Protocols: []Protocol{Chat}, IPRewrite: IPRewrite{Addresses: []string{}}})
		}
		if global {
			c.Settings.GlobalQuotaRules = map[Adapter][]QuotaRule{}
			for _, kind := range []Adapter{NewAPI, Sub2API, Compatible} {
				for i := 0; i < 32; i++ {
					c.Settings.GlobalQuotaRules[kind] = append(c.Settings.GlobalQuotaRules[kind], QuotaRule{ID: fmt.Sprintf("r_%d", i), Enabled: true, Message: "^Account funds exhausted: [0-9.]+$", Regex: true, Reason: "balance"})
				}
			}
		}
		return c
	}
	allocations := func(c BusinessConfig) float64 {
		t.Helper()
		if err := ValidateConfig(c, 3600); err != nil {
			t.Fatal(err)
		}
		return testing.AllocsPerRun(2, func() {
			if err := ValidateConfig(c, 3600); err != nil {
				panic(err)
			}
		})
	}
	one := allocations(build(1, true)) - allocations(build(1, false))
	many := allocations(build(200, true)) - allocations(build(200, false))
	t.Logf("extra allocations for 96 global patterns: 1 channel %.0f; 200 channels %.0f", one, many)
	if one <= 0 || many > one*2+1000 {
		t.Fatal("global compilation cost multiplied by channel count")
	}
	// Standalone settings/channel validators must still reject invalid global data.
	c := build(1, true)
	bad := c.Settings.GlobalQuotaRules[NewAPI][0]
	bad.Message = "^quota.*"
	c.Settings.GlobalQuotaRules[NewAPI][0] = bad
	if c.Settings.Validate(3600) == nil {
		t.Fatal("settings validation bypassed global rules")
	}
	in := ChannelInput{Name: "channel", Adapter: NewAPI, BaseURL: "https://example.test", Protocols: []Protocol{Chat}}
	if in.Validate(c.Settings, 3600) == nil {
		t.Fatal("standalone channel validation bypassed global rules")
	}
}
