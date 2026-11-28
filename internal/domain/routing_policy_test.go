package domain

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func TestRoutingPolicyDefaultsStrictWireAndCopies(t *testing.T) {
	p := DefaultRoutingPolicy()
	if p.Validate(3600) != nil || p.MaxChannels.Max != 3 || p.MaxKeysPerChannel.Max != 2 || p.MaxCalls.Max != 6 || p.TotalSeconds != 900 || !p.Triggers.Quota || p.Triggers.AmbiguousTransport {
		t.Fatal(p)
	}
	q := p.Clone()
	q.MaxCalls.Max = 9
	q.Triggers.Quota = false
	if p.MaxCalls.Max != 6 || !p.Triggers.Quota {
		t.Fatal("shared mutable policy")
	}
	raw, _ := json.Marshal(p)
	var out RoutingPolicy
	if DecodeStrict(raw, &out) != nil || !reflect.DeepEqual(p, &out) {
		t.Fatal(string(raw))
	}
	for _, raw := range []string{
		`null`, `{}`, `{"mode":"other"}`, `{"mode":"legacy","total_seconds":0}`,
		`{"mode":"failover"}`, `{"mode":"legacy","max_calls":null}`,
	} {
		if DecodeStrict([]byte(raw), &out) == nil {
			t.Fatal("invalid accepted", raw)
		}
	}
	for _, field := range []string{"mode", "max_channels", "max_keys_per_channel", "max_calls", "total_seconds", "triggers"} {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		delete(fields, field)
		b, _ := json.Marshal(fields)
		if DecodeStrict(b, &out) == nil {
			t.Fatal("missing field accepted", field)
		}
	}
	for _, bad := range []string{`{"mode":"all","max":0}`, `{"mode":"all","max":null}`, `{"mode":"limited"}`, `{"mode":"limited","max":0}`, `{"mode":"limited","max":-1}`, `{"mode":"limited","max":1.5}`, `{"mode":"limited","max":201}`, `{"mode":"all","extra":true}`} {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		fields["max_channels"] = json.RawMessage(bad)
		b, _ := json.Marshal(fields)
		if DecodeStrict(b, &out) == nil {
			t.Fatal("invalid limit", bad)
		}
	}
	for _, bad := range []string{`null`, `{}`, `{"quota":true}`, `{"quota":null,"rate_limit":true,"temporary_unavailable":true,"model_unavailable":true,"connect_before_send":true,"ambiguous_transport":false}`} {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		fields["triggers"] = json.RawMessage(bad)
		b, _ := json.Marshal(fields)
		if DecodeStrict(b, &out) == nil {
			t.Fatal("invalid triggers", bad)
		}
	}
	p.MaxChannels = &RoutingLimit{Mode: All}
	p.MaxCalls = &RoutingLimit{Mode: All}
	p.MaxKeysPerChannel = &RoutingLimit{Mode: All}
	b, _ := json.Marshal(p)
	if DecodeStrict(b, &out) != nil || out.Validate(3600) != nil {
		t.Fatal("all rejected")
	}
	p.TotalSeconds = 3601
	if p.Validate(3600) == nil || p.Validate(7200) != nil {
		t.Fatal("startup protection not respected")
	}
}

func TestRoutingPolicyHistoricalDecodeDoesNotEnableFailover(t *testing.T) {
	for _, schema := range []int{1, 2, 3, 4} {
		c := publishableConfig()
		c.SchemaVersion = schema
		raw, _ := json.Marshal(c)
		out, err := DecodeConfig(raw)
		if err != nil || out.SchemaVersion != 5 || out.HasFailover() || out.Models[0].RoutingPolicy.Mode != "legacy" || out.Models[0].Bindings()[0].Routes[0].ID != "route_a" {
			t.Fatal(schema, err)
		}
		if string(raw) == "" || c.Models[0].RoutingPolicy != nil {
			t.Fatal("input mutated")
		}
		out.Models[0].RoutingPolicy = DefaultRoutingPolicy()
		b, _ := json.Marshal(out)
		if err = ValidateConfig(out, 3600); err != nil {
			t.Fatal(err)
		}
		if _, err = DecodeConfig(b); err != nil {
			t.Fatal(err)
		}
		out.Models[0].RoutingPolicy = nil
		b, _ = json.Marshal(out)
		if _, err = DecodeConfig(b); err == nil {
			t.Fatal("schema5 missing policy accepted")
		}
	}
	var write ModelWrite
	if DecodeStrict([]byte(`{"routing_policy":null}`), &write) == nil {
		t.Fatal("null write accepted")
	}
}

func TestRoutingErrorRuleCollisionAndCompatibilitySlot(t *testing.T) {
	rules := []ErrorRule{}
	for i := 0; i < 64; i++ {
		r := DefaultErrorRules()[1]
		r.ID = fmt.Sprintf("custom_%d", i)
		rules = append(rules, r)
	}
	rules[0].ID = "routing_exhausted"
	migrated := MigrateRoutingErrorRule(rules)
	if len(migrated) != 65 || migrated[0].ID != "routing_exhausted" || migrated[64].ID != "routing_exhausted_2" || !migrated[64].LegacyExtraSlot || ValidateErrorRules(migrated) != nil {
		t.Fatal("collision/full migration")
	}
	if ValidateLegacyRuleTransition(rules, migrated) == nil {
		t.Fatal("client forged migration allowance")
	}
	if ValidateLegacyRuleTransition(migrated, migrated) != nil {
		t.Fatal("legitimate allowance rejected")
	}
}
