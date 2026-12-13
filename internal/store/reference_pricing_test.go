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

func exerciseAudioStore(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	d, e := s.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "audio", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	value := func(s string) *domain.Money {
		v, e := domain.ParseMoney(s)
		if e != nil {
			t.Fatal(e)
		}
		return &v
	}
	d, e = s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "audio", ChannelID: d.Config.Channels[0].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{Currency: "CNY", BillingType: domain.TokenBilling, Input: value("1"), Output: value("2"), AudioInput: value("3"), AudioOutput: value("0")}})
	if e != nil {
		t.Fatal(e)
	}
	id := d.Config.Models[0].ID
	revision := d.Revision
	d, e = s.Draft(ctx)
	if e != nil || d.Config.Prices[0].AudioInput.String() != "3" || d.Config.Prices[0].AudioOutput.String() != "0" {
		t.Fatal(d, e)
	}
	request := domain.BatchPriceRequest{DraftRevision: revision, ModelIDs: []string{id}, Fields: []string{"audio_input_usd_per_million"}, Operation: "multiply", Value: value("1.5")}
	if _, e = s.ApplyPrices(ctx, request); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ApplyPrices(ctx, request); e != domain.ErrConflict {
		t.Fatal("stale audio price update", e)
	}
	d, e = s.Draft(ctx)
	if e != nil || d.Config.Prices[0].AudioInput.String() != "4.5" {
		t.Fatal(d, e)
	}
	d, e = s.WritePrices(ctx, domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: id, Values: map[string]*domain.Money{"audio_input_usd_per_million": nil, "audio_output_usd_per_million": value("0")}}}})
	if e != nil {
		t.Fatal(e)
	}
	loaded, e := s.Draft(ctx)
	if e != nil || loaded.Config.Prices[0].AudioInput != nil || loaded.Config.Prices[0].AudioOutput.String() != "0" {
		t.Fatal(loaded, e)
	}
}
func TestAudioStoreSQLite(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseAudioStore(t, s)
}
func TestAudioStorePostgres(t *testing.T) {
	path, master, identity := postgresFixture(t)
	s := openTestPostgres(t, path, master, identity)
	defer s.Close()
	exerciseAudioStore(t, s)
}
