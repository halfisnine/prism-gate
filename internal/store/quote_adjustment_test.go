package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func exerciseAmountStore(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	money := func(value string) *domain.Money {
		m, e := domain.ParseMoney(value)
		if e != nil {
			t.Fatal(e)
		}
		return &m
	}
	d, e := s.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "amount", Adapter: domain.NewAPI, BaseURL: "https://amount.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	ch := d.Config.Channels[0].ID
	d, e = s.WritePricingSource(ctx, ch, domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: *money("1"), DisplayMultiplier: *money("1")}})
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "amount-public", ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}})
	if e != nil {
		t.Fatal(e)
	}
	m := d.Config.Models[0]
	before := m.Bindings()
	b := before[0]
	snapshot, e := s.SavePricingSnapshot(ctx, ch, d.Revision, d.Config.Channels[0].PricingSource.Fingerprint(), domain.PricingResult{Items: []domain.SourcePrice{{ModelName: "native", BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: money("0.2")}}}, Groups: map[string]domain.Money{"default": *money("1")}, FetchedAt: "2026-12-17T00:00:00Z"})
	if e != nil {
		t.Fatal(e)
	}
	req := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: *money("2"), Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: *money("1"), Adjustment: &domain.QuoteAdjustment{Mode: "add", Amount: "-0.01", Fields: []string{"per_request"}}}}}, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: money("0.19")}}, Snapshots: map[string]string{ch: snapshot.Token}}
	d, e = s.WriteReference(ctx, m.ID, req)
	if e != nil {
		t.Fatal(e)
	}
	loaded, e := s.Draft(ctx)
	if e != nil || loaded.Config.Models[0].ReferencePricing.Targets[0].Adjustment.Amount != "-0.01" || !reflect.DeepEqual(before, loaded.Config.Models[0].Bindings()) || loaded.Config.Prices[0].PerRequest.String() != "0.19" || loaded.Config.Prices[0].ReferenceEvidence.Rule.Targets[0].Adjustment.Amount != "-0.01" {
		t.Fatal("amount persistence or mapping changed", e)
	}
	if _, e = s.WriteReference(ctx, m.ID, req); e != domain.ErrConflict {
		t.Fatal("stale write", e)
	}
	req.DraftRevision = d.Revision
	req.Reference.Targets[0].Adjustment.Fields = []string{"unknown"}
	if _, e = s.WriteReference(ctx, m.ID, req); e == nil {
		t.Fatal("invalid fields saved")
	}
	after, e := s.Draft(ctx)
	if e != nil || after.Revision != d.Revision {
		t.Fatal("invalid write changed state", e)
	}
}
func TestQuoteAdjustmentStoreSQLite(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseAmountStore(t, s)
}
func TestQuoteAdjustmentStorePostgres(t *testing.T) {
	p, m, i := postgresFixture(t)
	s := openTestPostgres(t, p, m, i)
	defer s.Close()
	exerciseAmountStore(t, s)
}
