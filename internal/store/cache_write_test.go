package store

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func cacheDurationMoney(s string) *domain.Money {
	v, e := domain.ParseMoney(s)
	if e != nil {
		panic(e)
	}
	return &v
}
func TestCacheWriteDurationSQLiteRoundTrip(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	cacheDurationContract(t, s, s)
}
func TestCacheWriteDurationPostgresRoundTrip(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "cache-node-b"
	b := openTestPostgres(t, path, master, id)
	cacheDurationContract(t, a, b)
}
func cacheDurationContract(t *testing.T, a, b *SQLStore) {
	ctx := context.Background()
	d, e := a.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "cache", BaseURL: "https://example.test", Adapter: domain.NewAPI, Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	req := domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "cache", ChannelID: d.Config.Channels[0].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{Currency: "CNY", BillingType: domain.TokenBilling, Input: cacheDurationMoney("1"), Output: cacheDurationMoney("2"), CacheWrite: cacheDurationMoney("3")}}
	d, e = a.WriteModel(ctx, "", req)
	if e != nil {
		t.Fatal(e)
	}
	id := d.Config.Models[0].ID
	// Editing only the ordinary duration must preserve the old effective long durations.
	d, e = a.WritePrices(ctx, domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: id, CacheWriteMode: "duration", Values: map[string]*domain.Money{"cache_write_usd_per_million": cacheDurationMoney("4")}}}})
	if e != nil {
		t.Fatal(e)
	}
	if p := d.Config.Prices[0]; p.CacheWrite.String() != "4" || p.CacheWrite1h.String() != "3" || p.CacheWrite12h.String() != "3" || p.CacheWriteMode != "duration" {
		t.Fatal(p)
	}
	before := d
	d, e = a.WritePrices(ctx, domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: id, Values: map[string]*domain.Money{"cache_write_1h_usd_per_million": cacheDurationMoney("0"), "cache_write_12h_usd_per_million": nil}}}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.WritePrices(ctx, domain.PricesWrite{DraftRevision: before.Revision, Items: []domain.PricePatch{{ModelID: id, Values: map[string]*domain.Money{"cache_write_1h_usd_per_million": cacheDurationMoney("9")}}}}); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("stale save", e)
	}
	read, e := b.Draft(ctx)
	if e != nil || !reflect.DeepEqual(read.Config.Prices, d.Config.Prices) {
		t.Fatal(read, e)
	}
	if p := read.Config.Prices[0]; p.CacheWrite1h.String() != "0" || p.CacheWrite12h != nil {
		t.Fatal(p)
	}
	published, e := a.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1}, d.Config, 3600)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := b.VersionConfig(ctx, published.VersionID)
	if e != nil {
		t.Fatal(e)
	}
	var config domain.BusinessConfig
	if e = json.Unmarshal([]byte(raw), &config); e != nil || !reflect.DeepEqual(config.Prices, d.Config.Prices) {
		t.Fatal(config, e)
	}
	// Fixed-price batch operations must include duration fields and preserve absence.
	val := cacheDurationMoney("2")
	_, prices, e := previewPrices(d.Config, domain.BatchPriceRequest{DraftRevision: d.Revision, ModelIDs: []string{id}, Fields: []string{"cache_write_1h_usd_per_million", "cache_write_12h_usd_per_million"}, Operation: "multiply", Value: val})
	if e != nil {
		t.Fatal(e)
	}
	if len(prices) != 0 {
		t.Fatal("zero/absent multiply changed quote", prices)
	}
}
