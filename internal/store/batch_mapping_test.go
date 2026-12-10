package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sync"
	"testing"
)

func exerciseMappingBatch(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	one, _ := domain.ParseMoney("1")
	d, e := a.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "batch", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, ErrorRules: []domain.ErrorRule{}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: d.Config.Channels[0].ID, FindText: "native", ReplaceText: "public", BillingType: domain.RequestBilling, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native-one", Action: "create", Protocols: []domain.Protocol{domain.Chat}, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}}, {DownstreamName: "native-two", Action: "create", Protocols: []domain.Protocol{domain.Chat}}}}
	preview, e := a.PreviewMappingBatch(ctx, req)
	if e != nil || !preview.CanApply {
		t.Fatal(preview, e)
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	broken := req
	broken.Rows = append([]domain.MappingRow{}, req.Rows...)
	broken.Rows[1].Price = &domain.FormalQuote{BillingType: domain.RequestBilling}
	if _, e = a.ApplyMappingBatch(ctx, broken); e == nil {
		t.Fatal("partial validation unexpectedly accepted")
	}
	fresh, _ := a.Draft(ctx)
	if fresh.Revision != d.Revision || len(fresh.Config.Models) != 0 {
		t.Fatal("partial batch committed")
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, s := range []*SQLStore{a, b} {
		wg.Add(1)
		go func(s *SQLStore) { defer wg.Done(); _, e := s.ApplyMappingBatch(ctx, req); results <- e }(s)
	}
	wg.Wait()
	close(results)
	ok, conflicts := 0, 0
	for e := range results {
		if e == nil {
			ok++
		} else if errors.Is(e, domain.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if ok != 1 || conflicts != 1 {
		t.Fatal(ok, conflicts)
	}
	fresh, _ = a.Draft(ctx)
	if len(fresh.Config.Models) != 2 || len(fresh.Config.Prices) != 1 {
		t.Fatal(fresh)
	}
}
func TestMappingBatchSQLiteRaceAndRollback(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseMappingBatch(t, s, s)
}
func TestMappingBatchPostgresRaceAndRollback(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "batch-second-node"
	b := openTestPostgres(t, path, master, id)
	exerciseMappingBatch(t, a, b)
}
