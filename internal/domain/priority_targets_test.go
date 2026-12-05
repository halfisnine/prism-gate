package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestTargetStatusDefaultEmptyCloneAndNormalization(t *testing.T) {
	b := ModelChannel{RoutingStrategy: RoundRobin}
	if !b.SwitchTargetOn(500) || b.SwitchTargetOn(418) {
		t.Fatal("defaults")
	}
	empty := []int{}
	b.TargetFailoverStatuses = &empty
	raw, _ := json.Marshal(b)
	var decoded ModelChannel
	json.Unmarshal(raw, &decoded)
	if decoded.TargetFailoverStatuses == nil || decoded.SwitchTargetOn(500) {
		t.Fatal("empty lost", string(raw))
	}
	statuses := []int{503, 429, 503}
	b.TargetFailoverStatuses = &statuses
	c := b.Clone()
	c.NormalizeTargetStatuses()
	(*c.TargetFailoverStatuses)[0] = 500
	if !reflect.DeepEqual(statuses, []int{503, 429, 503}) || !reflect.DeepEqual(*c.TargetFailoverStatuses, []int{500, 429}) {
		t.Fatal("shared or not deduplicated")
	}
}
func TestPriorityBindingValidationAndOrderHistory(t *testing.T) {
	ch := Channel{ID: "channel_a", Protocols: []Protocol{Chat}}
	b := ModelChannel{ID: "assoc_a", ChannelID: ch.ID, Enabled: true, Weight: 1, RoutingStrategy: Priority, Routes: []TargetRoute{{ID: "target_a", DownstreamName: "first", Enabled: true, Weight: 1}, {ID: "target_b", DownstreamName: "second", Enabled: true, Weight: 1}}}
	in := ModelInput{PublicName: "public", Protocols: []Protocol{Chat}, RoutingPolicy: DefaultRoutingPolicy(), ChannelBindings: []ModelChannel{b}}
	if e := in.ValidateChannels([]Channel{ch}); e != nil {
		t.Fatal(e)
	}
	for _, n := range []int{399, 600} {
		v := []int{n}
		in.ChannelBindings[0].TargetFailoverStatuses = &v
		if in.ValidateChannels([]Channel{ch}) == nil {
			t.Fatal("invalid accepted", n)
		}
	}
	in.ChannelBindings[0].TargetFailoverStatuses = nil
	in.RoutingPolicy = LegacyRoutingPolicy()
	if in.ValidateChannels([]Channel{ch}) == nil {
		t.Fatal("legacy priority accepted")
	}
	before := BusinessConfig{Models: []Model{{ID: "model_a", PublicName: "public", ChannelBindings: []ModelChannel{b}}}}
	after := before
	after.Models = append([]Model{}, before.Models...)
	after.Models[0].ChannelBindings = []ModelChannel{b.Clone()}
	routes := after.Models[0].ChannelBindings[0].Routes
	routes[0], routes[1] = routes[1], routes[0]
	changes := SemanticChanges(before, after)
	if len(changes) != 1 || len(changes[0].Values) != 2 {
		t.Fatal("priority reorder not visible", changes)
	}
}
func TestPriorityHistoricalSchemasDoNotEnableNewFeatures(t *testing.T) {
	for _, version := range []int{1, 2, 3, 4, 5, 6} {
		c := publishableConfig()
		c.SchemaVersion = version
		if version >= 5 {
			c.Models[0].RoutingPolicy = LegacyRoutingPolicy()
		}
		raw, _ := json.Marshal(c)
		out, e := DecodeConfig(raw)
		if e != nil || out.SchemaVersion != 7 {
			t.Fatal(version, e)
		}
		b := out.Models[0].Bindings()[0]
		if b.RoutingStrategy == Priority || b.RemoveOutputTokenLimit || b.TargetFailoverStatuses != nil || b.Routes[0].ID != "route_a" || out.Models[0].RoutingPolicy.Mode != "legacy" {
			t.Fatal("historical semantics changed", version, b)
		}
	}
}
