package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestMultiChannelSQLiteLifecycle(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	multiChannelContract(t, s, s)
}
func TestMultiChannelPostgresLifecycle(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "multi-node-b"
	b := openTestPostgres(t, path, master, id)
	multiChannelContract(t, a, b)
}
func multiChannelContract(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	d, _ := a.Draft(ctx)
	for _, name := range []string{"A", "B"} {
		var err error
		d, err = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: name, BaseURL: "https://example.test", Adapter: domain.NewAPI, Enabled: true, Protocols: []domain.Protocol{domain.Chat, domain.Responses}}}, 3600)
		if err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{d.Config.Channels[0].ID, d.Config.Channels[1].ID}
	one := domain.Money(domain.MoneyScale)
	for _, name := range []string{"multi-one", "multi-two"} {
		in := domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: name, Protocols: []domain.Protocol{domain.Chat, domain.Responses}, ChannelStrategy: domain.Weighted}
		for _, id := range ids {
			in.ChannelBindings = append(in.ChannelBindings, domain.ModelChannel{ChannelID: id, Enabled: true, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "same-native-name", Enabled: true, Weight: 1}}})
		}
		var err error
		d, err = a.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in, Price: &domain.PriceInput{BillingType: domain.RequestBilling, PerRequest: &one}})
		if err != nil {
			t.Fatal(err)
		}
	}
	original := d.Config.Models[0]
	binding := original.ChannelBindings[1]
	if original.ChannelBindings[0].Routes[0].ID == binding.Routes[0].ID {
		t.Fatal("targets across channels share ID")
	}
	page, err := b.Models(ctx, ids[1], "", 50, 0, 0, "")
	if err != nil || page.Total != 2 {
		t.Fatal(page, err)
	}
	page, err = b.Models(ctx, "", "B", 50, 0, 0, "")
	if err != nil || page.Total != 2 {
		t.Fatal("channel name search", page, err)
	}
	deleted, err := a.DeleteChannel(ctx, ids[1], d.Revision)
	if err != nil || len(deleted.Config.Channels) != 1 || len(deleted.Config.Models[0].Bindings()) != 1 {
		t.Fatal("secondary channel not detached", err)
	}
	// Restore the fixture to continue the original lifecycle/identity checks.
	d, err = a.MutateDraft(ctx, deleted.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		*c = d.Config
		return []domain.AuditEvent{{Action: domain.AuditModel, EntityID: original.ID}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	legacy := domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: original.PublicName, ChannelID: ids[0], Protocols: original.Protocols, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "x", Enabled: true, Weight: 1}}}
	if _, err = a.WriteModel(ctx, original.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: legacy}); err == nil {
		t.Fatal("legacy update silently lost associations")
	}
	pub, err := b.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1}, d.Config, 3600)
	if err != nil {
		t.Fatal(err)
	}
	oldRaw, err := a.VersionConfig(ctx, pub.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	d, _ = a.Draft(ctx)
	in := d.Config.Models[0].Input()
	in.ChannelBindings = in.ChannelBindings[:1]
	d, err = a.WriteModel(ctx, original.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.WriteModel(ctx, original.ID, domain.ModelWrite{DraftRevision: d.Revision - 1, ModelInput: in}); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	in.ChannelBindings = append(in.ChannelBindings, binding)
	if _, err = a.WriteModel(ctx, original.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in}); err == nil {
		t.Fatal("removed association identity resurrected by ordinary edit")
	}
	// An old client may edit a new-format single association without changing its identity.
	single := d.Config.Models[0].ChannelBindings[0]
	legacySingle := domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: original.PublicName, ChannelID: single.ChannelID, Protocols: original.Protocols, RoutingStrategy: single.RoutingStrategy, Routes: single.Routes}
	d, err = a.WriteModel(ctx, original.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: legacySingle})
	if err != nil || d.Config.Models[0].Bindings()[0].ID != single.ID {
		t.Fatal("legacy edit changed canonical identity", err)
	}
	current, err := a.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: pub.VersionID}, d.Config, 3600)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := domain.DecodeConfig([]byte(oldRaw))
	if err != nil {
		t.Fatal(err)
	}
	rollback, err := b.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: current.Draft.Revision, ExpectedActiveVersion: current.VersionID, SourceVersion: pub.VersionID}, restored, 3600)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := a.VersionConfig(ctx, rollback.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	c, err := domain.DecodeConfig([]byte(raw))
	if err != nil || len(c.Models[0].Bindings()) != 2 || c.Models[0].Bindings()[1].ID != binding.ID {
		t.Fatal(c, err)
	}
	afterRaw, _ := b.VersionConfig(ctx, pub.VersionID)
	if afterRaw != oldRaw {
		t.Fatal("immutable version changed")
	}
	now := time.Now().UTC()
	aff := domain.ResponseAffinity{AssociationID: binding.ID, Protocol: domain.Responses, UpstreamSlot: "upstream-a", ResponseHash: domain.ResponseHash("multi-response"), ChannelID: ids[1], PublicModel: original.PublicName, DownstreamModel: "same-native-name", TargetID: binding.Routes[0].ID, RouteIdentityID: c.Channels[1].RouteIdentityID, KeyID: "retained-test-key", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err = a.SaveResponseAffinity(ctx, aff, 100); err != nil {
		t.Fatal(err)
	}
	if got, err := b.ResponseAffinity(ctx, aff.Protocol, aff.UpstreamSlot, aff.ResponseHash, now); err != nil || got != aff {
		t.Fatal(got, err)
	}
}
