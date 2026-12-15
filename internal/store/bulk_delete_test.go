package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"sync"
	"testing"
)

func TestBulkDeleteSQLiteAtomicCAS(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bulkDeleteContract(t, s, s)
}
func TestBulkDeletePostgresAtomicCAS(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "bulk-node-b"
	b := openTestPostgres(t, path, master, id)
	bulkDeleteContract(t, a, b)
}
func bulkDeleteContract(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	d, err := a.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	channels := []string{}
	for _, name := range []string{"bulk-A", "bulk-B", "keep"} {
		d, err = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: name, Adapter: domain.NewAPI, BaseURL: "https://bulk.example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
		if err != nil {
			t.Fatal(err)
		}
		channels = append(channels, d.Config.Channels[len(d.Config.Channels)-1].ID)
	}
	for _, name := range []string{"first", "second"} {
		in := domain.ModelInput{PublicName: name, Protocols: []domain.Protocol{domain.Chat}, RoutingPolicy: domain.LegacyRoutingPolicy(), ChannelStrategy: domain.Weighted}
		for _, ch := range channels {
			in.ChannelBindings = append(in.ChannelBindings, domain.ModelChannel{ChannelID: ch, Enabled: true, Weight: 3, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: name, Enabled: true, Weight: 7}}})
		}
		one := domain.Money(domain.MoneyScale)
		d, err = a.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in, Price: &domain.PriceInput{BillingType: domain.RequestBilling, PerRequest: &one}})
		if err != nil {
			t.Fatal(err)
		}
	}
	before := d
	for _, req := range []domain.BatchDeleteRequest{{DraftRevision: d.Revision, IDs: nil}, {DraftRevision: d.Revision, IDs: []string{channels[0], channels[0]}}, {DraftRevision: d.Revision, IDs: []string{channels[0], "missing"}}, {DraftRevision: d.Revision - 1, IDs: channels[:2]}} {
		if _, err = a.DeleteEntities(ctx, "channel", req); err == nil {
			t.Fatal("invalid batch accepted")
		}
		got, _ := b.Draft(ctx)
		if !reflect.DeepEqual(got, before) {
			t.Fatal("invalid batch partially applied")
		}
	}
	d, err = a.DeleteEntities(ctx, "channel", domain.BatchDeleteRequest{DraftRevision: d.Revision, IDs: channels[:2]})
	if err != nil {
		t.Fatal(err)
	}
	if d.Revision != before.Revision+1 || len(d.Config.Channels) != 1 || len(d.Config.Models) != 2 || !reflect.DeepEqual(d.Config.Prices, before.Config.Prices) {
		t.Fatal("channel deletion changed model/price scope")
	}
	for i, m := range d.Config.Models {
		if !reflect.DeepEqual(m.Bindings(), before.Config.Models[i].Bindings()[2:]) {
			t.Fatal("surviving routing identity/weights changed")
		}
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i, s := range []*SQLStore{a, b} {
		wg.Add(1)
		go func(s *SQLStore, id string) {
			defer wg.Done()
			<-start
			_, e := s.DeleteEntities(ctx, "model", domain.BatchDeleteRequest{DraftRevision: d.Revision, IDs: []string{id}})
			errs <- e
		}(s, d.Config.Models[i].ID)
	}
	close(start)
	wg.Wait()
	close(errs)
	ok, conflict := 0, 0
	for err := range errs {
		if err == nil {
			ok++
		} else if errors.Is(err, domain.ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	after, _ := a.Draft(ctx)
	if ok != 1 || conflict != 1 || after.Revision != d.Revision+1 || len(after.Config.Models) != 1 || len(after.Config.Prices) != 1 || !reflect.DeepEqual(after.Config.Channels, d.Config.Channels) {
		t.Fatal("CAS failed", ok, conflict)
	}
}
