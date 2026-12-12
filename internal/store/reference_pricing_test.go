package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
)

func exerciseReferenceStore(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	one, _ := domain.ParseMoney("1")
	d, e := s.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "price-source", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, ErrorRules: []domain.ErrorRule{}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	ch := d.Config.Channels[0].ID
	d, e = s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "reference", ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}})
	if e != nil {
		t.Fatal(e)
	}
	m := d.Config.Models[0]
	value := "fake-session"
	d, e = s.WritePricingSource(ctx, ch, domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}, Headers: map[string]*string{"Cookie": &value}})
	if e != nil {
		t.Fatal(e)
	}
	src := d.Config.Channels[0].PricingSource
	h, e := s.ResolvePricingHeaders(ctx, ch, src.SecretRef)
	if e != nil || h["Cookie"] != value {
		t.Fatal(h, e)
	}
	snapshot, e := s.SavePricingSnapshot(ctx, ch, d.Revision, src.Fingerprint(), domain.PricingResult{Items: []domain.SourcePrice{{ModelName: "native", BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}, {ModelName: "unknown", BillingKind: "unknown", Error: "未知计费类型"}}, Groups: map[string]domain.Money{"default": one}, FetchedAt: "2026-12-10T00:00:00Z"})
	if e != nil {
		t.Fatal(e)
	}
	loaded, e := s.PricingSnapshot(ctx, ch, src.Fingerprint())
	if e != nil || len(loaded.Items) != 2 || loaded.Items[1].BillingKind != "unknown" || loaded.Items[0].PerRequest == nil {
		t.Fatalf("unknown source item must not prevent reading other prices: %+v, %v", loaded, e)
	}
	b := m.Bindings()[0]
	req := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: one, Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: one}}}, Snapshots: map[string]string{ch: snapshot.Token}, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}}
	d, e = s.WriteReference(ctx, m.ID, req)
	if e != nil {
		t.Fatal(e)
	}
	if d.Config.Prices[0].Currency != "CNY" || d.Config.Models[0].ReferencePricing == nil {
		t.Fatal(d)
	}
	if _, e = s.WriteReference(ctx, m.ID, req); e != domain.ErrConflict {
		t.Fatal("stale revision", e)
	}
	req.DraftRevision = d.Revision
	_, e = s.SavePricingSnapshot(ctx, ch, d.Revision, src.Fingerprint(), snapshot)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.WriteReference(ctx, m.ID, req); e != domain.ErrConflict {
		t.Fatal("stale source snapshot", e)
	}
	d2, e := s.Draft(ctx)
	if e != nil || d2.Revision != d.Revision {
		t.Fatal("failed write changed configuration", e)
	}
}
func TestReferenceStoreSQLite(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseReferenceStore(t, s)
}
func TestReferenceStorePostgres(t *testing.T) {
	path, master, identity := postgresFixture(t)
	s := openTestPostgres(t, path, master, identity)
	exerciseReferenceStore(t, s)
}
