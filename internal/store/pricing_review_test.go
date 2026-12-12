package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
)

func exercisePricingReview(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	one, _ := domain.ParseMoney("1")
	d, e := s.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "review", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: "review", ChannelID: d.Config.Channels[0].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "a", Enabled: true, Weight: 1}}}})
	if e != nil {
		t.Fatal(e)
	}
	m := d.Config.Models[0]
	b := m.Bindings()[0]
	rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: one, Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: one}}}
	d, e = s.WriteReference(ctx, m.ID, domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}})
	if e != nil {
		t.Fatal(e)
	}
	edit := d.Config.Models[0].Input()
	edit.Routes = append(edit.Routes, domain.TargetRoute{DownstreamName: "b", Enabled: true, Weight: 1})
	d, e = s.WriteModel(ctx, m.ID, domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: edit})
	if e != nil {
		t.Fatal(e)
	}
	fresh, e := s.Draft(ctx)
	if e != nil || !fresh.Config.Models[0].RepricingRequired || len(fresh.Config.Prices) != 1 {
		t.Fatal("durable review", e)
	}
	req := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, ReviewMode: "manual", ReviewedMapping: m.PricingMappingFingerprint, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}}
	if _, e = s.WriteReference(ctx, m.ID, req); e != domain.ErrConflict {
		t.Fatal("old mapping acknowledged", e)
	}
	req.ReviewedMapping = fresh.Config.Models[0].PricingMappingFingerprint
	d, e = s.WriteReference(ctx, m.ID, req)
	if e != nil || d.Config.Models[0].RepricingRequired {
		t.Fatal("current review failed", e)
	}
}
func TestPricingReviewSQLite(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exercisePricingReview(t, s)
}
func TestPricingReviewPostgres(t *testing.T) {
	path, master, id := postgresFixture(t)
	exercisePricingReview(t, openTestPostgres(t, path, master, id))
}
