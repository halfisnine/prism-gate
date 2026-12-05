package domain

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestLegacyQuotaMigrationAndRuleLimits(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		old := `{"schema_version":1,"settings":{"quota_error_response":{"enabled":ENABLED,"message":"legacy $0.12"}}}`
		value := "false"
		if enabled {
			value = "true"
		}
		old = strings.Replace(old, "ENABLED", value, 1)
		c, err := DecodeConfig([]byte(old))
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, r := range c.Settings.ErrorRules {
			if r.Builtin == "quota" {
				found++
				if r.Enabled != enabled || r.Response.Message != "legacy $0.12" {
					t.Fatal(r)
				}
			}
		}
		if found != 1 || c.SchemaVersion != 7 {
			t.Fatal(c)
		}
		raw, _ := json.Marshal(c)
		if strings.Contains(string(raw), "quota_error_response") {
			t.Fatal("two global editable sources", string(raw))
		}
		if _, err = DecodeConfig(raw); err != nil {
			t.Fatal(err)
		}
	}
	valid := DefaultErrorRules()
	if err := ValidateGlobalErrorRules(valid); err != nil {
		t.Fatal(err)
	}
	if ValidateGlobalErrorRules(valid[1:]) == nil || ValidateChannelErrorRules(valid) == nil {
		t.Fatal("builtin removable or channel accepted")
	}
	for _, mutate := range []func([]ErrorRule){func(r []ErrorRule) { r[0].Match.Statuses = []int{403} }, func(r []ErrorRule) { r[1].ID = r[0].ID }, func(r []ErrorRule) { r[1].Response.Message = strings.Repeat("中", 342) }, func(r []ErrorRule) { r[1].Match.Codes = make([]string, 17) }, func(r []ErrorRule) { r[1].Match.Contains = []string{strings.Repeat("x", 257)} }, func(r []ErrorRule) { r[1].Source = "inbound" }, func(r []ErrorRule) { r[1].Match = ErrorMatch{} }, func(r []ErrorRule) { r[1].Match.Statuses = []int{600} }, func(r []ErrorRule) { r[1].Source = "local"; r[1].Match = ErrorMatch{LocalReasons: []string{"wrong"}} }} {
		r := DefaultErrorRules()
		mutate(r)
		if ValidateGlobalErrorRules(r) == nil {
			t.Fatal("invalid rules accepted", r)
		}
	}
	r := make([]ErrorRule, 65)
	if ValidateErrorRules(r) == nil {
		t.Fatal("unbounded")
	}
}

func TestReorderedRulesDecodeWithoutDefaultBuiltinResidue(t *testing.T) {
	c := EmptyConfig()
	rules := c.Settings.ErrorRules
	c.Settings.ErrorRules = append([]ErrorRule{rules[len(rules)-1]}, rules[:len(rules)-2]...)
	raw, _ := json.Marshal(c)
	out, err := DecodeConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out.Settings.ErrorRules[0].Builtin != "" || out.Settings.ErrorRules[1].Builtin != "quota" {
		t.Fatal(out.Settings.ErrorRules)
	}
	if err = ValidateGlobalErrorRules(out.Settings.ErrorRules); err != nil {
		t.Fatal(err)
	}
}

func TestFullLegacyRulesAndReservedIDsMigrateLosslessly(t *testing.T) {
	old := EmptyConfig()
	old.SchemaVersion = 2
	old.Settings.ErrorRules = nil
	for i := 0; i < 64; i++ {
		r := DefaultErrorRules()[1]
		r.ID = fmt.Sprintf("custom_%d", i)
		r.Response.Message = fmt.Sprintf("original-%d", i)
		old.Settings.ErrorRules = append(old.Settings.ErrorRules, r)
	}
	old.Settings.ErrorRules[0].ID = "builtin_quota"
	old.Settings.ErrorRules[1].ID = "legacy_builtin_quota"
	raw, _ := json.Marshal(old)
	migrated, err := DecodeConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrated.Settings.ErrorRules) != 66 || !migrated.Settings.ErrorRules[64].LegacyExtraSlot {
		t.Fatal(migrated.Settings)
	}
	if err = ValidateConfig(migrated, 3600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 64; i++ {
		expected := old.Settings.ErrorRules[i]
		got := migrated.Settings.ErrorRules[i]
		if i == 0 {
			if got.ID != "legacy_builtin_quota_2" || got.LegacyID != "builtin_quota" {
				t.Fatal(got)
			}
			got.ID, got.LegacyID = expected.ID, ""
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatal(i, got, expected)
		}
	}
	saved, _ := json.Marshal(migrated)
	restored, err := DecodeConfig(saved)
	if err != nil || ValidateConfig(restored, 3600) != nil {
		t.Fatal(err, restored)
	}
	migrated.Settings.ErrorRules[64].LegacyExtraSlot = false
	if ValidateConfig(migrated, 3600) == nil {
		t.Fatal("ordinary 65-rule configuration accepted")
	}
}
