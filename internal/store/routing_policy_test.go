package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestRoutingPolicySQLiteContract(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	routingPolicyContract(t, s, s)
}
func TestRoutingPolicyPostgresContract(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "routing-node-b"
	b := openTestPostgres(t, path, master, id)
	routingPolicyContract(t, a, b)
}
func routingPolicyContract(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	before, err := a.VersionConfig(ctx, 1)
	must(err)
	d, err := a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "routing", BaseURL: "https://example.test", Adapter: domain.NewAPI, Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	must(err)
	one := domain.Money(domain.MoneyScale)
	req := domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "routing-one", ChannelID: d.Config.Channels[0].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{BillingType: domain.RequestBilling, PerRequest: &one}}
	d, err = a.WriteModel(ctx, "", req)
	must(err)
	m := d.Config.Models[0]
	if !reflect.DeepEqual(m.RoutingPolicy, domain.DefaultRoutingPolicy()) || d.Config.SchemaVersion != 5 {
		t.Fatal("new default", m)
	}
	copyDraft, err := b.Draft(ctx)
	must(err)
	if !reflect.DeepEqual(d, copyDraft) {
		t.Fatal("not shared")
	}
	pubReq := domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1}
	if _, err = b.PublishConfig(ctx, pubReq, d.Config, 3600); !errors.Is(err, domain.ErrFailoverUnsupported) {
		t.Fatal("unimplemented policy activated", err)
	}
	active, err := a.ActiveVersion(ctx)
	must(err)
	if active != 1 {
		t.Fatal("active version changed")
	}
	policy := m.RoutingPolicy.Clone()
	policy.MaxCalls.Max = 11
	policy.TotalSeconds = 2400
	in := m.Input()
	in.RoutingPolicy = policy
	d, err = b.WriteModel(ctx, m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in})
	must(err)
	if _, err = a.WriteModel(ctx, m.ID, domain.ModelWrite{DraftRevision: d.Revision - 1, ModelInput: in}); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	in = d.Config.Models[0].Input()
	in.RoutingPolicy = nil
	in.PublicName = "renamed"
	d, err = a.WriteModel(ctx, m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in})
	must(err)
	if !reflect.DeepEqual(d.Config.Models[0].RoutingPolicy, policy) || d.Config.Models[0].Routes[0].ID != m.Routes[0].ID {
		t.Fatal("old client reset policy or target")
	}
	page, err := b.Models(ctx, "", "", 50, 0, 0)
	must(err)
	if !reflect.DeepEqual(page.Items[0].RoutingPolicy, policy) {
		t.Fatal("DTO lost policy")
	}
	// The resource record must use the model deadline, even before activation is enabled.
	tx, err := a.config.BeginTx(ctx, nil)
	must(err)
	must(recordVersion(ctx, tx, 999, d.Config))
	var seconds int64
	must(tx.QueryRowContext(ctx, "SELECT max_seconds FROM version_lifetimes WHERE version_id=?", 999).Scan(&seconds))
	if seconds != 2400 {
		t.Fatal("model deadline lost", seconds)
	}
	must(tx.Rollback())
	in = d.Config.Models[0].Input()
	in.RoutingPolicy = domain.LegacyRoutingPolicy()
	d, err = b.WriteModel(ctx, m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in})
	must(err)
	pubReq.ExpectedDraftRevision = d.Revision
	pub, err := a.PublishConfig(ctx, pubReq, d.Config, 3600)
	must(err)
	if pub.Draft.Config.Models[0].RoutingPolicy.Mode != "legacy" {
		t.Fatal("legacy publish")
	}
	// Rollback old history creates a new version without modifying original bytes.
	oldConfig, err := domain.DecodeConfig([]byte(before))
	must(err)
	rolled, err := b.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: pub.Draft.Revision, ExpectedActiveVersion: pub.VersionID, SourceVersion: 1}, oldConfig, 3600)
	must(err)
	if len(rolled.Draft.Config.Models) != 0 {
		t.Fatal("rollback failed")
	}
	after, err := a.VersionConfig(ctx, 1)
	must(err)
	if before != after {
		t.Fatal("historical bytes changed")
	}
	// schema5 wire policy is retained rather than silently decoded as the old policy.
	raw, err := json.Marshal(d.Config)
	must(err)
	decoded, err := domain.DecodeConfig(raw)
	must(err)
	if decoded.Models[0].RoutingPolicy.Mode != "legacy" {
		t.Fatal("schema5 roundtrip")
	}
}
