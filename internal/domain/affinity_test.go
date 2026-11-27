package domain

import "testing"

func TestRouteIdentityNormalizationAndGenerations(t *testing.T) {
	ch := Channel{ID: "ch", BaseURL: "https://EXAMPLE.com/v1/", Adapter: NewAPI, HeaderSet: map[string]string{"OpenAI-Project": "a"}}
	other := ch
	other.BaseURL = "https://example.com:443/v1"
	other.HeaderSet = map[string]string{"openai-project": "a", "User-Agent": "transport"}
	if RouteFingerprint(ch) != RouteFingerprint(other) {
		t.Fatal("equivalent identity changed")
	}
	active := EmptyConfig()
	active.Channels = []Channel{ch}
	next := EmptyConfig()
	next.Channels = []Channel{other}
	AssignRouteIdentities(&next, active, 2)
	first := next.Channels[0].RouteIdentityID
	if first != EffectiveRouteIdentity(ch, 2) {
		t.Fatal("legacy identity changed")
	}
	active = next
	changed := other
	changed.HeaderSet = map[string]string{"OpenAI-Project": "b"}
	next.Channels = []Channel{changed}
	AssignRouteIdentities(&next, active, 3)
	if next.Channels[0].RouteIdentityID == first {
		t.Fatal("account change reused identity")
	}
	active = next
	next.Channels = []Channel{ch}
	AssignRouteIdentities(&next, active, 4)
	if next.Channels[0].RouteIdentityID == first {
		t.Fatal("rollback reused identity")
	}
}
