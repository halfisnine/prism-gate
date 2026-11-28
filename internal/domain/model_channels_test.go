package domain

import (
	"encoding/json"
	"testing"
)

func TestMultiChannelLegacyReadMigrationAndProtocolValidation(t *testing.T) {
	c := publishableConfig()
	c.SchemaVersion = 3
	raw, _ := json.Marshal(c)
	migrated, err := DecodeConfig(raw)
	if err != nil || migrated.SchemaVersion != 5 {
		t.Fatal(err, migrated.SchemaVersion)
	}
	a := migrated.Models[0].Bindings()[0]
	again, _ := DecodeConfig(raw)
	if a.ID == "" || a.ID != again.Models[0].Bindings()[0].ID || a.Routes[0].ID != "route_a" {
		t.Fatal(a)
	}
	b := c.Channels[0]
	b.ID = "ch_b"
	b.Protocols = []Protocol{Responses}
	b.RouteIdentityID = "identity_b"
	c.Channels = append(c.Channels, b)
	in := ModelInput{PublicName: "multi", Protocols: []Protocol{Chat, Responses}, ChannelStrategy: Weighted, ChannelBindings: []ModelChannel{{ChannelID: "ch_a", Enabled: true, Weight: 3, RoutingStrategy: RoundRobin, Routes: a.Routes}, {ChannelID: "ch_b", Enabled: true, Weight: 1, RoutingStrategy: RoundRobin, Routes: []TargetRoute{{DownstreamName: "target-a", Enabled: true, Weight: 1}}}}}
	if err = in.ValidateChannels(c.Channels); err != nil {
		t.Fatal(err)
	}
	in.ChannelBindings[1].Enabled = false
	if err = in.ValidateChannels(c.Channels); err == nil {
		t.Fatal("uncovered public protocol accepted")
	}
	in.ChannelBindings[1].Enabled = true
	in.ChannelBindings[1].ChannelID = "ch_a"
	if err = in.ValidateChannels(c.Channels); err == nil {
		t.Fatal("duplicate channel accepted")
	}
	// A future schema cannot silently lose multi-channel routing in an old reader.
	if _, err = DecodeConfig([]byte(`{"schema_version":6}`)); err == nil {
		t.Fatal("future schema accepted")
	}
}
