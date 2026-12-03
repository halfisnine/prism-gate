package snapshot

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestRoutingPolicyCompileCopiesAndRollbackGuard(t *testing.T) {
	r := memorySetup()
	c := domain.EmptyConfig()
	c.SchemaVersion = 5
	c.Channels = []domain.Channel{{ID: "channel_a", Name: "channel", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, IPRewrite: domain.IPRewrite{Headers: []string{}, Addresses: []string{}, Bindings: map[string]string{}}, RouteIdentityID: "identity_a"}}
	c.Models = []domain.Model{{ID: "model_a", PublicName: "public-a", ChannelID: "channel_a", Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{ID: "target_a", DownstreamName: "native", Enabled: true, Weight: 1}}, RoutingPolicy: domain.DefaultRoutingPolicy()}}
	one := domain.Money(domain.MoneyScale)
	c.Prices = []domain.Price{{ModelID: "model_a", BillingType: domain.RequestBilling, PerRequest: &one}}
	raw, _ := json.Marshal(c)
	m := New(r, 16<<20, 3600)
	s, err := m.prepare(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	first, _ := s.Model("public-a")
	first.RoutingPolicy.MaxCalls.Max = 99
	first.RoutingPolicy.Triggers.Quota = false
	second, _ := s.Model("public-a")
	if second.RoutingPolicy.MaxCalls.Max != 6 || !second.RoutingPolicy.Triggers.Quota {
		t.Fatal("snapshot policy mutable")
	}
	// Supported failover history is loadable and rollback may activate it.
	r.versions[2] = string(raw)
	handle, err := m.AcquireVersion(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	handle.Release()
	_, err = m.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1, SourceVersion: 2})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPrioritySnapshotStatusListsAreIsolated(t *testing.T) {
	r := memorySetup()
	c := domain.EmptyConfig()
	c.SchemaVersion = 7
	c.Channels = []domain.Channel{{ID: "channel_a", Name: "channel", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, RouteIdentityID: "identity_a", IPRewrite: domain.IPRewrite{Addresses: []string{}}}}
	statuses := []int{418, 500}
	c.Models = []domain.Model{{ID: "model_a", PublicName: "public-a", Protocols: []domain.Protocol{domain.Chat}, RoutingPolicy: domain.DefaultRoutingPolicy(), ChannelStrategy: domain.RoundRobin, ChannelBindings: []domain.ModelChannel{{ID: "assoc_a", ChannelID: "channel_a", Enabled: true, Weight: 1, RoutingStrategy: domain.Priority, TargetFailoverStatuses: &statuses, Routes: []domain.TargetRoute{{ID: "target_a", DownstreamName: "native", Enabled: true, Weight: 1}}}}}}
	one := domain.Money(domain.MoneyScale)
	c.Prices = []domain.Price{{ModelID: "model_a", BillingType: domain.RequestBilling, PerRequest: &one}}
	raw, _ := json.Marshal(c)
	manager := New(r, 16<<20, 3600)
	s, err := manager.prepare(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Model("public-a")
	(*a.ChannelBindings[0].TargetFailoverStatuses)[0] = 599
	a.ChannelBindings[0].Routes[0].DownstreamName = "changed"
	b, _ := s.Model("public-a")
	if (*b.ChannelBindings[0].TargetFailoverStatuses)[0] != 418 || b.ChannelBindings[0].Routes[0].DownstreamName != "native" {
		t.Fatal("snapshot mutated")
	}
}
