package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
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

func TestPricingReviewRestoreSQLite(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	exercisePricingReviewRestore(t, s)
}

func TestPricingReviewRestorePostgres(t *testing.T) {
	path, master, id := postgresFixture(t)
	exercisePricingReviewRestore(t, openTestPostgres(t, path, master, id))
}

func exercisePricingReviewRestore(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	manager := snapshot.New(s, 64<<20, 3600)
	edit := func(fn func(context.Context) (domain.Draft, error)) domain.Draft {
		prepare, release, err := manager.BeginEdit(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		d, err := fn(WithImmediate(ctx, 3600, prepare))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	one, _ := domain.ParseMoney("1")
	d := edit(func(ctx context.Context) (domain.Draft, error) {
		return s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "restore-review", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	})
	d = edit(func(ctx context.Context) (domain.Draft, error) {
		return s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "restore-review", ChannelID: d.Config.Channels[0].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "original", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{Currency: "CNY", BillingType: domain.RequestBilling, PerRequest: &one}})
	})
	source := d
	input := d.Config.Models[0].Input()
	input.Routes = append([]domain.TargetRoute(nil), input.Routes...)
	input.Routes[0].DownstreamName = "changed"
	d = edit(func(ctx context.Context) (domain.Draft, error) {
		return s.WriteModel(ctx, source.Config.Models[0].ID, domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: input})
	})
	m := d.Config.Models[0]
	b := m.Bindings()[0]
	rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: one, Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: false, Weight: one}}}
	d = edit(func(ctx context.Context) (domain.Draft, error) {
		return s.WriteReference(ctx, m.ID, domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}})
	})
	prepare, release, err := manager.BeginEdit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.RestoreImmediate(WithImmediate(ctx, 3600, prepare), source.Revision, source.BaseVersionID)
	release()
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale restore accepted: %v", err)
	}
	before, err := s.Draft(WithImmediate(ctx, 3600, nil))
	if err != nil || !reflect.DeepEqual(before, d) {
		t.Fatal("failed restore changed config", err)
	}
	d = edit(func(ctx context.Context) (domain.Draft, error) {
		return s.RestoreImmediate(ctx, d.Revision, source.BaseVersionID)
	})
	restored := d.Config.Models[0]
	if restored.Bindings()[0].Routes[0].DownstreamName != "original" || !restored.RepricingRequired || restored.ReferencePricing != nil || !reflect.DeepEqual(d.Config.Prices, source.Config.Prices) {
		t.Fatal("restore lost mapping, original quote or pricing review")
	}
	history, err := s.VersionConfig(ctx, source.BaseVersionID)
	if err != nil {
		t.Fatal(err)
	}
	original, err := domain.DecodeConfig([]byte(history))
	if err != nil || original.Models[0].RepricingRequired || original.Models[0].ReferencePricing != nil || original.Models[0].Bindings()[0].Routes[0].DownstreamName != "original" {
		t.Fatal("historical source changed", err)
	}
	b = restored.Bindings()[0]
	rule.Targets = []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: false, Weight: one}}
	d = edit(func(ctx context.Context) (domain.Draft, error) {
		return s.WriteReference(ctx, restored.ID, domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, ReviewMode: "manual", ReviewedMapping: restored.PricingMappingFingerprint, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}})
	})
	if d.Config.Models[0].RepricingRequired {
		t.Fatal("manual pricing review was reapplied")
	}
}
