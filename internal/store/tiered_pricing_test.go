package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
)

func exerciseTieredStore(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	d, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d, err = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "tier-store", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	one, _ := domain.ParseMoney("1")
	two, _ := domain.ParseMoney("2")
	upper := int64(100000)
	input := domain.PriceInput{Currency: "CNY", BillingType: domain.TokenBilling, Tiered: &domain.TieredQuote{Basis: "context_length", Tiers: []domain.QuoteTier{{UpTo: &upper, QuoteAmounts: domain.QuoteAmounts{Input: &one, Output: &two}}, {QuoteAmounts: domain.QuoteAmounts{Input: &two, Output: &two}}}}}
	d, err = s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "tier-store", ChannelID: d.Config.Channels[0].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}, Price: &input})
	if err != nil {
		t.Fatal(err)
	}
	id := d.Config.Models[0].ID
	rev := d.Revision
	d, err = s.Draft(ctx)
	if err != nil || d.Config.Prices[0].Tiered.At(100001).Input.String() != "2" {
		t.Fatal(d, err)
	}
	_, err = s.WritePrices(ctx, domain.PricesWrite{DraftRevision: rev, Items: []domain.PricePatch{{ModelID: id, Values: map[string]*domain.Money{domain.TokenPriceFields[0]: &one}}}})
	if err == nil {
		t.Fatal("fixed patch overwrote tiers")
	}
	after, err := s.Draft(ctx)
	if err != nil || after.Revision != rev || !equalJSON(after.Config.Prices, d.Config.Prices) {
		t.Fatal("failed patch changed tiers", err)
	}
}

func TestTieredStoreSQLite(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	exerciseTieredStore(t, s)
}
func TestTieredStorePostgres(t *testing.T) {
	path, master, identity := postgresFixture(t)
	s := openTestPostgres(t, path, master, identity)
	exerciseTieredStore(t, s)
}
