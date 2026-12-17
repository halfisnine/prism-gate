package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"sync"
	"testing"
)

func TestBatchRenameSQLite(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseRename(t, s, s)
}
func TestBatchRenamePostgres(t *testing.T) {
	p, m, id := postgresFixture(t)
	a := openTestPostgres(t, p, m, id)
	defer a.Close()
	id.InstanceID = "rename-node-b"
	b := openTestPostgres(t, p, m, id)
	defer b.Close()
	exerciseRename(t, a, b)
}
func exerciseRename(t *testing.T, a, b *SQLStore) {
	ctx := context.Background()
	d, e := a.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "rename", Adapter: domain.NewAPI, BaseURL: "https://rename.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"first", "second"} {
		d, e = a.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: name, Protocols: []domain.Protocol{domain.Chat}, ChannelID: d.Config.Channels[0].ID, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: name, Enabled: true, Weight: 2}}}})
		if e != nil {
			t.Fatal(e)
		}
	}
	// Preserve the full reference rule independently of mutable public names.
	for _, m := range d.Config.Models {
		binding := m.Bindings()[0]
		d, e = a.WriteReference(ctx, m.ID, domain.ReferenceWrite{DraftRevision: d.Revision, Reference: domain.ReferencePricing{BillingType: domain.TokenBilling, Multiplier: domain.Money(domain.MoneyScale), Targets: []domain.ReferenceTarget{{AssociationID: binding.ID, TargetID: binding.Routes[0].ID, Weight: domain.Money(domain.MoneyScale), Enabled: false, Adjustment: &domain.QuoteAdjustment{Mode: "add", Amount: "+0.1", Fields: []string{"input"}}}}}})
		if e != nil {
			t.Fatal(e)
		}
	}
	before := d
	d, e = a.RenameModels(ctx, domain.BatchRenameRequest{DraftRevision: d.Revision, Items: []domain.ModelRename{{ModelID: d.Config.Models[0].ID, PublicName: "second"}, {ModelID: d.Config.Models[1].ID, PublicName: "first"}}})
	if e != nil {
		t.Fatal(e)
	}
	for i, m := range d.Config.Models {
		m.PublicName = before.Config.Models[i].PublicName
		if !reflect.DeepEqual(m, before.Config.Models[i]) {
			t.Fatal("mapping or reference changed")
		}
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i, s := range []*SQLStore{a, b} {
		wg.Add(1)
		go func(i int, s *SQLStore) {
			defer wg.Done()
			<-start
			_, err := s.RenameModels(ctx, domain.BatchRenameRequest{DraftRevision: d.Revision, Items: []domain.ModelRename{{ModelID: d.Config.Models[i].ID, PublicName: []string{"winner-A", "winner-B"}[i]}}})
			errs <- err
		}(i, s)
	}
	close(start)
	wg.Wait()
	close(errs)
	ok, conflict := 0, 0
	for err := range errs {
		if err == nil {
			ok++
		} else if err == domain.ErrConflict {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	last, e := a.Draft(ctx)
	if e != nil || ok != 1 || conflict != 1 || last.Revision != d.Revision+1 {
		t.Fatal("CAS failed", ok, conflict, e)
	}
}
