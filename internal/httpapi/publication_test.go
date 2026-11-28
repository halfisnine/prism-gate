package httpapi

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
	"testing"
)

func (f *entityFixture) publish() domain.PublicationResult {
	f.t.Helper()
	d := f.draft()
	active, _ := f.repo.ActiveVersion(context.Background())
	var result domain.PublicationResult
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: domain.VersionID(active), Note: "发布测试"}, 200, &result)
	return result
}
func TestRealPublicationRollbackValidationAndAudit(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "publish-key-a\npublish-key-b")
	id := keys.Items[0].KeyID
	m := f.model(ch, "publish-model")
	req := domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: channelInput()}
	set := map[string]string{"User-Agent": "publish-agent"}
	req.HeaderSet = &set
	req.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1"}}
	f.call("PATCH", "channels/"+ch, req, 200, nil)
	old, err := f.server.snapshots.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer old.Release()
	if old.Snapshot.HasKey(id) {
		t.Fatal("draft member in active snapshot")
	}
	var diff domain.DraftDifference
	f.call("GET", "draft/diff", nil, 200, &diff)
	if len(diff.Changes) < 4 || diff.ActiveVersion != 1 {
		t.Fatal(diff)
	}
	var valued domain.DraftDifference
	f.call("GET", "draft/diff?values=1", nil, 200, &valued)
	if valued.DraftRevision != diff.DraftRevision || valued.ActiveVersion != diff.ActiveVersion {
		t.Fatal("mixed diff revision")
	}
	fields := 0
	for _, change := range valued.Changes {
		fields += len(change.Values)
	}
	if fields == 0 {
		t.Fatal("missing actual diff values")
	}
	published := f.publish()
	if published.VersionID != 2 {
		t.Fatal(published)
	}
	h, err := f.server.snapshots.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !h.Snapshot.HasKey(id) || h.Snapshot.Version() != 2 {
		t.Fatal("missing published snapshot member")
	}
	config, _ := h.Snapshot.ConfigCopy()
	h.Release()
	if config.Channels[0].IPRewrite.Bindings[id] != "192.0.2.1" || config.Channels[0].HeaderSet["User-Agent"] != "publish-agent" || config.Models[0].Routes[0].ID != m.Routes[0].ID || len(config.Prices) != 1 {
		t.Fatal("published references lost", config)
	}
	if config.Channels[0].IPRewrite.Bindings[keys.Items[1].KeyID] != "" {
		t.Fatal("IP shortage invented address")
	}
	var result domain.StateResults
	f.call("POST", "keys/state", domain.StateWrite{Enabled: false, Items: []domain.StateItem{{KeyID: id, ExpectedRevision: 1}}}, 200, &result)
	// New price draft and publication must not mutate a held old snapshot.
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: f.draft().Revision, Items: []domain.PricePatch{{ModelID: m.ID, Values: map[string]*domain.Money{"input_usd_per_million": priceMoney(t, "3")}}}}, 200, nil)
	third := f.publish()
	if third.VersionID != 3 {
		t.Fatal(third)
	}
	var rolled domain.PublicationResult
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: 3, SourceVersion: 2, Note: "恢复报价"}, 200, &rolled)
	if rolled.VersionID != 4 || rolled.SourceVersion != 2 {
		t.Fatal(rolled)
	}
	state, err := f.repo.ReadState(context.Background(), id)
	if err != nil || state.Enabled || state.Revision != 2 {
		t.Fatal("rollback reenabled key", state, err)
	}
	if rolled.Draft.Config.Channels[0].IPRewrite.Bindings[id] != "192.0.2.1" {
		t.Fatal("rollback changed original binding")
	}
	var audit domain.AuditPage
	f.call("GET", "audits?limit=100", nil, 200, &audit)
	found := false
	for _, a := range audit.Items {
		if a.Action == domain.AuditRollback && a.VersionID == 4 && a.Details.SourceVersion == 2 && a.Details.PreviousVersion == 3 {
			found = true
		}
	}
	if !found {
		t.Fatal("missing real rollback producer audit")
	}
	before := f.draft()
	versions := f.count("config_versions")
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: before.Revision - 1, ExpectedActiveVersion: 4}, 409, nil)
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: before.Revision, ExpectedActiveVersion: 3}, 409, nil)
	if f.count("config_versions") != versions {
		t.Fatal("stale publication wrote")
	}
	f.exec(`CREATE TRIGGER fail_publish_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`)
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: before.Revision, ExpectedActiveVersion: 4}, 503, nil)
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: before.Revision, ExpectedActiveVersion: 4, SourceVersion: 2}, 503, nil)
	active, _ := f.repo.ActiveVersion(context.Background())
	if active != 4 || f.count("config_versions") != versions || f.draft().Revision != before.Revision {
		t.Fatal("publication audit failure partially committed")
	}
	f.exec(`DROP TRIGGER fail_publish_audit`)
	reloaded, err := f.server.snapshots.AcquireActive(context.Background())
	if err != nil || reloaded.Snapshot.Version() != 4 {
		t.Fatal("failed commit reload", err)
	}
	reloaded.Release()
	f.repo.Close()
	reopened, err := store.OpenSQLite(context.Background(), f.dir)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = reopened
	active, err = reopened.ActiveVersion(context.Background())
	if err != nil || active != 4 {
		t.Fatal("restart pointer", active, err)
	}
	raw, err := reopened.VersionConfig(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := domain.DecodeConfig([]byte(raw))
	if err != nil || restored.Prices[0].Input.String() != "2" {
		t.Fatal("restart config incomplete", err)
	}
	state, _ = reopened.ReadState(context.Background(), id)
	if state.Enabled {
		t.Fatal("restart changed disabled state")
	}
}
func TestPublicationInvalidPricesReferencesAndDiscard(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	key := f.importKey(ch, "single", "validation-key-a").Items[0].KeyID
	m := f.model(ch, "validation-model")
	d := f.draft()
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: m.ID, Values: map[string]*domain.Money{"cache_write_usd_per_million": nil}}}}, 200, nil)
	before := f.draft()
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: before.Revision, ExpectedActiveVersion: 1}, 422, nil)
	if f.count("config_versions") != 1 {
		t.Fatal("missing price published")
	}
	values := map[string]*domain.Money{}
	for _, field := range domain.TokenPriceFields {
		values[field] = priceMoney(t, "0")
	}
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: f.draft().Revision, Items: []domain.PricePatch{{ModelID: m.ID, Values: values}}}, 200, nil)
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: 1}, 422, nil)
	confirmed := true
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: f.draft().Revision, Items: []domain.PricePatch{{ModelID: m.ID, FreeConfirmed: &confirmed}}}, 200, nil)
	f.publish()
	f.call("PATCH", "keys/"+key, domain.KeyEdit{DraftRevision: f.draft().Revision, Name: "discarded name"}, 200, nil)
	var discarded domain.Draft
	f.call("POST", "draft/discard", domain.DiscardRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: 2}, 200, &discarded)
	if discarded.BaseVersionID != 2 || discarded.Config.Keys[0].Name == "discarded name" {
		t.Fatal(discarded)
	}
	// Corrupt a retained credential reference via a controlled fixture, then use the real publication gate.
	bad := f.draft()
	bad.Config.Keys[0].SecretRef = "secret_missing"
	raw, _ := json.Marshal(bad.Config)
	f.exec(`UPDATE config_drafts SET config_json=? WHERE id=1`, string(raw))
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: bad.Revision, ExpectedActiveVersion: 2}, 422, nil)
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: bad.Revision, ExpectedActiveVersion: 1}, 409, nil)
}

func TestRollbackRevalidatesRetainedReferences(t *testing.T) {
	for _, kind := range []string{"secret", "ip"} {
		t.Run(kind, func(t *testing.T) {
			f := entitySetup(t)
			ch := f.channel()
			f.importKey(ch, "single", "rollback-validation-key")
			f.model(ch, "rollback-validation-model")
			f.publish()
			bad := f.draft().Config
			if kind == "secret" {
				bad.Keys[0].SecretRef = "missing_secret"
			} else {
				bad.Channels[0].IPRewrite.Addresses = []string{"192.0.2.1"}
				bad.Channels[0].IPRewrite.Bindings = map[string]string{"unknown_key": "192.0.2.1"}
			}
			raw, _ := json.Marshal(bad)
			// Controlled corruption fixture; production rollback must revalidate, not trust stored JSON.
			f.exec(`UPDATE config_versions SET config_json=? WHERE id=1`, string(raw))
			before := f.draft()
			f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: before.Revision, ExpectedActiveVersion: 2, SourceVersion: 1}, 422, nil)
			active, _ := f.repo.ActiveVersion(context.Background())
			if active != 2 || f.count("config_versions") != 2 || f.draft().Revision != before.Revision {
				t.Fatal("invalid rollback partially wrote")
			}
		})
	}
}
