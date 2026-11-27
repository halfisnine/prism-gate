package domain

import (
	"encoding/json"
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
		if found != 1 || c.SchemaVersion != 3 {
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
