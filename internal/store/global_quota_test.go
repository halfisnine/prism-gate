package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"reflect"
	"testing"
)

func TestGlobalQuotaSQLitePersistence(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	globalQuotaContract(t, s, s)
}
func TestGlobalQuotaPostgresTwoNodePersistence(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "quota-node-b"
	b := openTestPostgres(t, path, master, id)
	globalQuotaContract(t, a, b)
}
func globalQuotaContract(t *testing.T, a, b *SQLStore) {
	ctx := context.Background()
	m := snapshot.New(a, 64<<20, 3600)
	edit := func(rev domain.DraftRevision, fn func(context.Context) (domain.Draft, error)) (domain.Draft, error) {
		prepare, release, err := m.BeginEdit(ctx)
		if err != nil {
			return domain.Draft{}, err
		}
		defer release()
		return fn(WithImmediate(ctx, 3600, prepare))
	}
	d, err := edit(1, func(ctx context.Context) (domain.Draft, error) {
		return a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "global-quota", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, QuotaRules: []domain.QuotaRule{}}}, 3600)
	})
	if err != nil {
		t.Fatal(err)
	}
	baseline := d
	r := domain.QuotaRule{ID: "billing", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "balance"}
	mutate := func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.GlobalQuotaRules = map[domain.Adapter][]domain.QuotaRule{domain.NewAPI: {r}}
		c.Channels[0].QuotaMode = "inherit"
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	}
	d, err = edit(d.Revision, func(ctx context.Context) (domain.Draft, error) { return a.MutateDraft(ctx, d.Revision, mutate) })
	if err != nil {
		t.Fatal(err)
	}
	read, err := b.Draft(WithImmediate(ctx, 3600, nil))
	if err != nil || !reflect.DeepEqual(read, d) {
		t.Fatal("other node cannot read global config", err)
	}
	mb := snapshot.New(b, 64<<20, 3600)
	h, err := mb.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	body := []byte(`{"error":{"code":"wallet_empty"}}`)
	if h.Snapshot.Classify(d.Config.Channels[0].ID, 403, body).RuleID != "global.billing" {
		t.Fatal("other node did not compile global rules")
	}
	_, err = edit(baseline.Revision, func(ctx context.Context) (domain.Draft, error) { return a.MutateDraft(ctx, baseline.Revision, mutate) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale global write accepted", err)
	}
	restored, err := edit(d.Revision, func(ctx context.Context) (domain.Draft, error) {
		return a.RestoreImmediate(ctx, d.Revision, baseline.BaseVersionID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if restored.Config.Channels[0].QuotaMode != "" || len(restored.Config.Settings.GlobalQuotaRules) != 0 {
		t.Fatal("old config opted in on restore")
	}
	if h.Snapshot.Classify(d.Config.Channels[0].ID, 403, body).RuleID != "global.billing" {
		t.Fatal("restore mutated pinned global rules")
	}
}
