package domain

import (
	"strings"
	"testing"
)

func TestSemanticChangesExplainRouteAndPrice(t *testing.T) {
	before := BusinessConfig{SchemaVersion: 6, Channels: []Channel{{ID: "channel_a", Name: "渠道A", RouteIdentityID: "route_identity_a"}}, Models: []Model{{ID: "model_a", PublicName: "公开模型", ChannelBindings: []ModelChannel{{ID: "assoc_a", ChannelID: "channel_a", Enabled: true, Weight: 1, RoutingStrategy: RoundRobin, Routes: []TargetRoute{{ID: "target_a", DownstreamName: "原目标", Enabled: true, Weight: 1}}}}}}}
	after := before
	after.Models = append([]Model{}, before.Models...)
	after.Models[0].ChannelBindings = append([]ModelChannel{}, before.Models[0].ChannelBindings...)
	after.Models[0].ChannelBindings[0].Routes = []TargetRoute{{ID: "target_a", DownstreamName: "新目标", Enabled: true, Weight: 2}}
	diff := SemanticChanges(before, after)
	if len(diff) != 1 || diff[0].Name != "公开模型" || len(diff[0].Values) != 2 {
		t.Fatal(diff)
	}
	if !strings.Contains(diff[0].Values[0].Field, "渠道A") || !strings.Contains(diff[0].Values[0].Field, "目标模型") {
		t.Fatal(diff[0].Values)
	}
	if !strings.Contains(ChangeSummary(before, after), "渠道与目标路由") {
		t.Fatal(ChangeSummary(before, after))
	}
	// Different internal route identity alone isn't a business field change.
	after = before
	after.Channels = append([]Channel{}, before.Channels...)
	after.Channels[0].RouteIdentityID = "route_identity_b"
	if len(SemanticChanges(before, after)) != 0 {
		t.Fatal("internal identity appeared as user edit")
	}
}
