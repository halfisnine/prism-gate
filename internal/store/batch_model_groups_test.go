package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"sync"
	"testing"
)

func exerciseModelGroupBatch(t *testing.T, a, b *SQLStore, perSource ...bool) {
	t.Helper()
	ctx := context.Background()
	one, _ := domain.ParseMoney("1")
	three, _ := domain.ParseMoney("3")
	two, _ := domain.ParseMoney("2")
	four, _ := domain.ParseMoney("4")
	d, e := a.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "group", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	ch := d.Config.Channels[0].ID
	source := domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}
	d, e = a.WritePricingSource(ctx, ch, domain.PricingSourceWrite{DraftRevision: d.Revision, Source: source})
	if e != nil {
		t.Fatal(e)
	}
	_, e = a.SavePricingSnapshot(ctx, ch, d.Revision, source.Fingerprint(), domain.PricingResult{Items: []domain.SourcePrice{{ModelName: "native-a", BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &two}}, {ModelName: "native-b", BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &four}}}})
	if e != nil {
		t.Fatal(e)
	}
	name := "model-group"
	enabled := true
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: domain.RequestBilling, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native-a", PublicName: &name, Action: "create", Protocols: []domain.Protocol{domain.Chat}, ReferenceEnabled: &enabled, ReferenceWeight: &one}, {DownstreamName: "native-b", PublicName: &name, Action: "create", Protocols: []domain.Protocol{domain.Chat}}}, Groups: []domain.MappingGroup{{PublicName: name, Multiplier: &two, ReferenceTargets: []domain.ReferenceTargetEdit{{ChannelID: ch, DownstreamName: "native-b", Enabled: true, Weight: three}}}}}
	expected := "7"
	if len(perSource) > 0 && perSource[0] {
		half, _ := domain.ParseMoney("0.5")
		req.Groups[0].ReferenceTargets[0].Multiplier = &three
		req.Groups[0].ReferenceTargets = append(req.Groups[0].ReferenceTargets, domain.ReferenceTargetEdit{ChannelID: ch, DownstreamName: "native-a", Enabled: true, Weight: one, Multiplier: &half})
		expected = "9.25"
	}
	preview, e := a.PreviewMappingBatch(ctx, req)
	if e != nil || !preview.CanApply || preview.Groups[0].Suggested.PerRequest.String() != expected {
		t.Fatal(preview, e)
	}
	req.Snapshots = preview.Snapshots
	req.PreviewToken = preview.PreviewToken
	req.Groups[0].Price = preview.Groups[0].Suggested
	req.Groups[0].QuoteBasis = preview.Groups[0].Basis
	// Force a later model group's validation to fail after the first quote write.
	broken := req
	broken.Rows = append(append([]domain.MappingRow{}, req.Rows...), domain.MappingRow{DownstreamName: "native-other", Action: "create", Protocols: []domain.Protocol{domain.Chat}})
	broken.Groups = append(append([]domain.MappingGroup{}, req.Groups...), domain.MappingGroup{PublicName: "public-other", Price: &domain.FormalQuote{BillingType: domain.RequestBilling}})
	invalid, e := a.PreviewMappingBatch(ctx, broken)
	if e != nil || invalid.CanApply {
		t.Fatal(invalid, e)
	}
	broken.Snapshots = invalid.Snapshots
	broken.PreviewToken = invalid.PreviewToken
	if _, e = a.ApplyMappingBatch(ctx, broken); e == nil {
		t.Fatal("invalid group saved")
	}
	fresh, _ := a.Draft(ctx)
	if !reflect.DeepEqual(fresh, d) {
		t.Fatal("late failure changed config")
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, s := range []*SQLStore{a, b} {
		wg.Add(1)
		go func(s *SQLStore) { defer wg.Done(); _, e := s.ApplyMappingBatch(ctx, req); results <- e }(s)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, domain.ErrConflict) {
			conflict++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
	fresh, e = a.Draft(ctx)
	if e != nil || len(fresh.Config.Models) != 1 || targetCount(fresh.Config.Models[0]) != 2 || len(fresh.Config.Prices) != 1 || fresh.Config.Prices[0].PerRequest.String() != expected || fresh.Config.Prices[0].ReferenceEvidence == nil {
		t.Fatal(fresh, e)
	}
	if len(perSource) > 0 && perSource[0] {
		m := fresh.Config.Models[0]
		r := *m.ReferencePricing
		if r.Targets[0].Multiplier == nil || r.Targets[1].Multiplier == nil || fresh.Config.Prices[0].ReferenceEvidence.Rule.Targets[0].Multiplier == nil {
			t.Fatal("multipliers lost during persistence/evidence")
		}
		old := *r.Targets[0].Multiplier
		binding, target, _ := m.ReferenceTarget(r.Targets[0])
		if e := editBatchReferenceTargets(m, &r, []domain.ReferenceTargetEdit{{ChannelID: binding.ChannelID, DownstreamName: target.DownstreamName, Enabled: true, Weight: one}}); e != nil || r.Targets[0].Multiplier == nil || *r.Targets[0].Multiplier != old {
			t.Fatal("legacy partial edit discarded source multiplier", e)
		}
	}
}
func TestModelGroupsSQLiteTransaction(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseModelGroupBatch(t, s, s)
}
func TestModelGroupsPostgresTransaction(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "model-group-second"
	b := openTestPostgres(t, path, master, id)
	exerciseModelGroupBatch(t, a, b)
}

func TestSourceMultipliersSQLitePersistenceCAS(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseModelGroupBatch(t, s, s, true)
}
func TestSourceMultipliersPostgresPersistenceCAS(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "source-factors-b"
	b := openTestPostgres(t, path, master, id)
	exerciseModelGroupBatch(t, a, b, true)
}
