package snapshot

import (
	"context"
	"encoding/json"
	"errors"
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
	// A rollback candidate from another/newer deployment cannot bypass activation guard.
	r.versions[2] = string(raw)
	if _, err = m.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1, SourceVersion: 2}); !errors.Is(err, domain.ErrFailoverUnsupported) {
		t.Fatal("rollback activated unsupported execution", err)
	}
	if r.active != 1 || r.draft.Revision != 1 {
		t.Fatal("guard changed state")
	}
	if _, err = m.AcquireVersion(context.Background(), 2); !errors.Is(err, domain.ErrFailoverUnsupported) {
		t.Fatal("unsupported stored version served", err)
	}
}
