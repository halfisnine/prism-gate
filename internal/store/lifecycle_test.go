package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestSQLiteResourceLifecycles(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	resourceContract(t, s, s)
}
func TestPostgresResourceLifecycles(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "resource-node-b"
	b := openTestPostgres(t, path, master, id)
	resourceContract(t, a, b)
}
func resourceContract(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%#v", err)
		}
	}
	d, err := a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "resources", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, IPRewrite: &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}}}}, 3600)
	must(err)
	ch := d.Config.Channels[0].ID
	imp, err := b.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "single", Content: "resource-key-one"})
	must(err)
	key := imp.Items[0].KeyID
	publish := func(source domain.VersionID) domain.PublicationResult {
		t.Helper()
		draft, e := a.Draft(ctx)
		must(e)
		active, e := b.ActiveVersion(ctx)
		must(e)
		candidate := draft.Config
		if source != 0 {
			raw, e := a.VersionConfig(ctx, source)
			must(e)
			candidate, e = domain.DecodeConfig([]byte(raw))
			must(e)
		}
		p, e := b.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: draft.Revision, ExpectedActiveVersion: domain.VersionID(active), SourceVersion: source}, candidate, 3600)
		must(e)
		return p
	}
	first := publish(0)
	d, err = a.Draft(ctx)
	must(err)
	old := d.Config.Channels[0]
	d, err = b.WriteChannel(ctx, ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: old.Name, Adapter: old.Adapter, BaseURL: old.BaseURL, Enabled: true, Protocols: old.Protocols, IPRewrite: &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: old.IPRewrite.Addresses, RebindKeys: []string{key}}}}, 3600)
	must(err)
	if d.Config.Channels[0].IPRewrite.Bindings[key] != "192.0.2.2" {
		t.Fatal("rebind did not change address")
	}
	d, err = a.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.Timeouts.Total = 10
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	must(err)
	second := publish(0)
	lifetimes, err := a.VersionLifetimes(ctx, 0)
	must(err)
	for _, v := range lifetimes {
		if v.VersionID == first.VersionID {
			if v.MaxSeconds != 900 || v.RetainUntil.Sub(*v.RetiredAt) != 960*time.Second {
				t.Fatal("new timeout shortened old retention", v)
			}
		}
	}
	_, remaining, err := b.AuthorizeAttempt(ctx, first.VersionID, key, ch)
	must(err)
	if remaining < 950*time.Second {
		t.Fatal("old authorization unexpectedly shortened", remaining)
	}
	// A different draft key cannot take the old IP while the old version owns it.
	imp, err = a.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision + 1, ChannelID: ch, Format: "single", Content: "resource-key-two"})
	must(err)
	d, err = a.Draft(ctx)
	must(err)
	if d.Config.Channels[0].IPRewrite.Bindings[imp.Items[0].KeyID] != "192.0.2.3" {
		t.Fatal("old IP reused early")
	}
	// Expire only the persisted deadline to test boundaries without a 16 minute sleep.
	_, err = a.config.ExecContext(ctx, `UPDATE version_lifetimes SET retain_until=? WHERE retired_ns>0`, time.Now().Add(-time.Second).UnixNano())
	must(err)
	if _, _, err = b.AuthorizeAttempt(ctx, first.VersionID, key, ch); !errors.Is(err, ErrVersionExpired) {
		t.Fatal("expired authorization granted", err)
	}
	result, err := b.CollectResources(ctx, 0, []domain.VersionID{first.VersionID})
	must(err)
	var owner string
	must(a.config.QueryRowContext(ctx, `SELECT key_id FROM ip_claims WHERE channel_id=? AND address=?`, ch, "192.0.2.1").Scan(&owner))
	if owner != key {
		t.Fatal("local in-flight pin lost")
	}
	result, err = b.CollectResources(ctx, 0, nil)
	must(err)
	if result.IPsReleased != 1 {
		t.Fatal("historical metadata still owns old IP", result)
	}
	// Released versions remain inspectable but may not regain their credentials/IPs through rollback.
	raw, err := a.VersionConfig(ctx, first.VersionID)
	must(err)
	candidate, err := domain.DecodeConfig([]byte(raw))
	must(err)
	d, err = a.Draft(ctx)
	must(err)
	if _, err = b.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: second.VersionID, SourceVersion: first.VersionID}, candidate, 3600); err == nil {
		t.Fatal("rollback resurrected released resources")
	}
	// An unexpired Responses association keeps the retired secret and version alive.
	now := time.Now().UTC()
	affinity := domain.ResponseAffinity{Protocol: domain.Responses, UpstreamSlot: "upstream-a", ResponseHash: domain.ResponseHash("resource-response"), PublicModel: "public", DownstreamModel: "native", ChannelID: ch, TargetID: "target", RouteIdentityID: "identity", KeyID: key, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	must(a.SaveResponseAffinity(ctx, affinity, 10))
	_, err = b.RetireKey(ctx, key, d.Revision)
	must(err)
	publish(0)
	_, err = a.config.ExecContext(ctx, `UPDATE version_lifetimes SET retain_until=? WHERE retired_ns>0`, now.Add(-time.Second).UnixNano())
	must(err)
	_, err = b.CollectResources(ctx, 0, nil)
	must(err)
	if _, err = a.ResolveSecret(ctx, key, ch); err != nil {
		t.Fatal("live affinity lost secret", err)
	}
	// Both collectors serialize; only one may count the same released secret.
	_, err = a.config.ExecContext(ctx, `UPDATE response_affinities SET expires_at=?`, now.Add(-time.Second).UnixNano())
	must(err)
	type outcome struct {
		r domain.ResourceCollection
		e error
	}
	out := make(chan outcome, 2)
	for _, store := range []*SQLStore{a, b} {
		go func(s *SQLStore) { r, e := s.CollectResources(ctx, 0, nil); out <- outcome{r, e} }(store)
	}
	x, y := <-out, <-out
	must(x.e)
	must(y.e)
	if x.r.SecretsReleased+y.r.SecretsReleased != 1 {
		t.Fatal("collectors released duplicate or no secret", x, y)
	}
	if _, err = a.ResolveSecret(ctx, key, ch); err == nil {
		t.Fatal("unreferenced secret retained")
	}
	audits, err := b.Audits(ctx, domain.PageQuery{Limit: 100})
	must(err)
	found := false
	for _, audit := range audits.Items {
		if audit.Action == domain.AuditCollect {
			found = true
		}
	}
	if !found {
		t.Fatal("collection audit missing")
	}
	// History is bounded independently from resource ownership.
	for i := 0; i < 32; i++ {
		publish(0)
	}
	_, err = a.config.ExecContext(ctx, `UPDATE version_lifetimes SET retain_until=? WHERE retired_ns>0`, now.Add(-time.Second).UnixNano())
	must(err)
	_, err = b.CollectResources(ctx, 0, nil)
	must(err)
	var count int
	must(a.config.QueryRowContext(ctx, `SELECT count(*) FROM config_versions`).Scan(&count))
	if count != 30 {
		t.Fatal("historical metadata retention", count)
	}
}

func TestSQLiteDraftOnlyToolRetention(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	toolRetentionContract(t, s, s)
}
func TestPostgresDraftOnlyToolRetention(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "tool-node-b"
	b := openTestPostgres(t, path, master, id)
	toolRetentionContract(t, a, b)
}
func toolRetentionContract(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	d, err := a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "draft-tools", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Messages}, IPRewrite: &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.90"}}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	ch := d.Config.Channels[0].ID
	imp, err := b.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "single", Content: "draft-tool-secret"})
	if err != nil {
		t.Fatal(err)
	}
	key := imp.Items[0].KeyID
	toolCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if a.Shared() {
		if err = a.SetMaintenance(ctx, 1, true); err != nil {
			t.Fatal(err)
		}
		if err = b.AuthorizeTool(toolCtx, imp.DraftRevision, key, ch); !errors.Is(err, ErrMaintenance) {
			t.Fatal("maintenance allowed tools", err)
		}
		if _, err = b.AuthorizeDraftAttempt(toolCtx, imp.DraftRevision, key, ch); !errors.Is(err, ErrMaintenance) {
			t.Fatal("maintenance allowed draft model test", err)
		}
		if err = a.SetMaintenance(ctx, 1, false); err != nil {
			t.Fatal(err)
		}
	}
	// Explicit probes of disabled Keys remain allowed.
	if _, err = a.ChangeState(ctx, key, 1, false, "manual", false); err != nil {
		t.Fatal(err)
	}
	if err = a.AuthorizeTool(toolCtx, imp.DraftRevision, key, ch); err != nil {
		t.Fatal(err)
	}
	state, err := b.AuthorizeDraftAttempt(toolCtx, imp.DraftRevision, key, ch)
	if err != nil || state.Enabled || state.Revision != 2 {
		t.Fatal("draft authorization lost current state", state, err)
	}
	retired, err := b.RetireKey(ctx, key, imp.DraftRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.AuthorizeDraftAttempt(toolCtx, imp.DraftRevision, key, ch); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale draft authorized", err)
	}
	result, err := b.CollectResources(ctx, retired.DraftRevision, nil)
	if err != nil || result.SecretsReleased != 0 || result.IPsReleased != 0 {
		t.Fatal(result, err)
	}
	if _, err = a.ResolveSecret(ctx, key, ch); err != nil {
		t.Fatal("tool secret lost", err)
	}
	reservations, err := b.IPReservations(ctx, key)
	if err != nil || len(reservations) != 1 {
		t.Fatal(reservations, err)
	}
	if reservations[0].ReleaseAfter == nil && reservations[0].Reason != "草稿引用" {
		t.Fatal("no visible retention boundary", reservations)
	}
	if err = a.AuthorizeTool(toolCtx, imp.DraftRevision, key, ch); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("retired draft reused authorization", err)
	}
	if _, err = a.config.ExecContext(ctx, `UPDATE tool_retention SET retain_until=?`, time.Now().Add(-time.Second).UnixNano()); err != nil {
		t.Fatal(err)
	}
	result, err = b.CollectResources(ctx, 0, nil)
	if err != nil || result.SecretsReleased != 1 || result.IPsReleased != 1 {
		t.Fatal("expired tool resources not released", result, err)
	}
}
