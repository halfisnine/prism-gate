package domain

import (
	"encoding/json"
	"testing"
)

func TestDecodeImmutableLegacyIdentityWithoutMigration(t *testing.T) {
	for _, stale := range []string{"", "assoc_stale"} {
		c := EmptyConfig()
		c.SchemaVersion = 7
		c.Models = []Model{{ID: "model_old", ChannelID: "ch_old", LegacyAssociationID: stale, RoutingPolicy: LegacyRoutingPolicy(), Routes: []TargetRoute{{ID: "target_old", DownstreamName: "native"}}}}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		m := decoded.Models[0]
		if m.LegacyAssociationID != m.Bindings()[0].ID || m.LegacyAssociationID != LegacyAssociationID(m.ID, m.ChannelID) || len(m.ChannelBindings) != 0 || m.Routes[0].ID != "target_old" {
			t.Fatal("legacy read failed to derive identity without changing routing")
		}
	}
}
