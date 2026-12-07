package httpapi

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
	"testing"
)

func TestChannelNetworkAllocationRebindAndAtomicAudit(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "network-key-one\nnetwork-key-two\nnetwork-key-three")
	before := f.draft()
	live, _ := json.Marshal(before.Config)
	f.exec(`UPDATE config_versions SET config_json=? WHERE id=1`, string(live))
	req := domain.ChannelWrite{DraftRevision: before.Revision, ChannelInput: channelInput()}
	req.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"x-real-ip", "X-Forwarded-For"}, Addresses: []string{"::ffff:192.0.2.1", "192.0.2.1", "2001:0db8::1"}}
	var d domain.Draft
	f.call("PATCH", "channels/"+ch, req, 200, &d)
	ip := d.Config.Channels[0].IPRewrite
	if len(ip.Addresses) != 2 || ip.Bindings[keys.Items[0].KeyID] != "192.0.2.1" || ip.Bindings[keys.Items[1].KeyID] != "2001:db8::1" || ip.Bindings[keys.Items[2].KeyID] != "" {
		t.Fatal(ip)
	}
	var page domain.KeyPage
	f.call("GET", "keys?channel_id="+ch, nil, 200, &page)
	if len(page.Items) != 3 || page.Items[0].BoundIP != "192.0.2.1" || !page.Items[2].Enabled || !page.Items[2].IPRewriteEnabled {
		t.Fatal(page)
	}
	f.call("GET", "keys?channel_id="+ch+"&status=unbound", nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != keys.Items[2].KeyID {
		t.Fatal("unbound filter", page)
	}
	f.call("GET", "keys?channel_id="+ch+"&query=2001:db8::1", nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != keys.Items[1].KeyID {
		t.Fatal("global IP search", page)
	}
	// Duplicate import preserves existing bindings, new address fills the first unbound key.
	req.DraftRevision = d.Revision
	req.IPRewrite.Addresses = append(ip.Addresses, "192.0.2.2")
	f.call("PATCH", "channels/"+ch, req, 200, &d)
	if d.Config.Channels[0].IPRewrite.Bindings[keys.Items[2].KeyID] != "192.0.2.2" {
		t.Fatal(d)
	}
	old := d.Config.Channels[0].IPRewrite.Bindings[keys.Items[0].KeyID]
	req.DraftRevision = d.Revision
	req.IPRewrite.Enabled = false
	f.call("PATCH", "channels/"+ch, req, 200, &d)
	if d.Config.Channels[0].IPRewrite.Bindings[keys.Items[0].KeyID] != old {
		t.Fatal("disable erased binding")
	}
	next := f.importKey(ch, "single", "new-key-while-ip-disabled")
	if f.draft().Config.Channels[0].IPRewrite.Bindings[next.Items[0].KeyID] != "" {
		t.Fatal("allocated while disabled")
	}
	req.DraftRevision = f.draft().Revision
	req.IPRewrite.Enabled = true
	req.IPRewrite.Addresses = append(req.IPRewrite.Addresses, "192.0.2.3", "192.0.2.4", "192.0.2.5")
	f.call("PATCH", "channels/"+ch, req, 200, &d)
	req.DraftRevision = d.Revision
	req.IPRewrite.RebindKeys = []string{keys.Items[0].KeyID, keys.Items[1].KeyID}
	f.call("PATCH", "channels/"+ch, req, 200, &d)
	bound := d.Config.Channels[0].IPRewrite.Bindings
	if bound[keys.Items[0].KeyID] != "192.0.2.4" || bound[keys.Items[1].KeyID] != "192.0.2.5" {
		t.Fatal(bound)
	}
	var audits domain.AuditPage
	f.call("GET", "audits?limit=100", nil, 200, &audits)
	found := false
	for _, a := range audits.Items {
		if a.Action == domain.AuditRebind && a.EntityID == keys.Items[0].KeyID && a.Details.BeforeIP == old && a.Details.AfterIP == "192.0.2.4" {
			found = true
		}
	}
	if !found {
		t.Fatal("rebind audit lacks old/new")
	}
	req.DraftRevision = d.Revision
	req.IPRewrite.RebindKeys = nil
	req.IPRewrite.Addresses = req.IPRewrite.Addresses[:1]
	f.call("PATCH", "channels/"+ch, req, 422, nil)
	var raw string
	f.db.QueryRow(`SELECT config_json FROM config_versions WHERE id=1`).Scan(&raw)
	if raw != string(live) {
		t.Fatal("network draft changed active")
	}
	// Failed channel network audit rolls back both bindings and claims.
	req.IPRewrite.Addresses = append(d.Config.Channels[0].IPRewrite.Addresses, "192.0.2.6")
	req.IPRewrite.RebindKeys = []string{keys.Items[0].KeyID}
	before = f.draft()
	claims := f.count("ip_claims")
	f.exec(`CREATE TRIGGER fail_network_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`)
	f.call("PATCH", "channels/"+ch, req, 503, nil)
	if f.draft().Revision != before.Revision || f.count("ip_claims") != claims {
		t.Fatal("network partial commit")
	}
}
func TestImmediateStateBatchCASAuditAndRestart(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "state-key-one\nstate-key-two")
	one, two := keys.Items[0].KeyID, keys.Items[1].KeyID
	before := f.draft()
	var result domain.StateResults
	f.call("POST", "keys/state", domain.StateWrite{Enabled: false, Items: []domain.StateItem{{KeyID: one, ExpectedRevision: 1}, {KeyID: two, ExpectedRevision: 1}}}, 200, &result)
	if !result.Healthy || result.Items[0].Status != "success" || result.Items[0].State.Revision != 2 || result.Items[0].State.Enabled {
		t.Fatal(result)
	}
	f.call("POST", "keys/state", domain.StateWrite{Enabled: true, Items: []domain.StateItem{{KeyID: one, ExpectedRevision: 1}, {KeyID: two, ExpectedRevision: 2}}}, 200, &result)
	if result.Items[0].Status != "conflict" || result.Items[1].Status != "success" || result.Items[1].State.Revision != 3 {
		t.Fatal(result)
	}
	if f.draft().Revision != before.Revision {
		t.Fatal("immediate state changed draft")
	}
	f.call("DELETE", "keys/"+two, domain.RevisionRequest{DraftRevision: before.Revision}, 200, nil)
	f.call("POST", "keys/state", domain.StateWrite{Enabled: true, Items: []domain.StateItem{{KeyID: two, ExpectedRevision: 3}}}, 200, &result)
	for _, k := range f.draft().Config.Keys {
		if k.ID == two {
			t.Fatal("enabling resurrected retired member")
		}
	}
	var page domain.KeyPage
	f.call("GET", "keys?status=disabled", nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != one || page.Items[0].DisabledReason != "管理员手动停用" {
		t.Fatal(page)
	}
	auditBefore := f.count("operation_audits")
	f.exec(`CREATE TRIGGER fail_state_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`)
	f.call("POST", "keys/state", domain.StateWrite{Enabled: true, Items: []domain.StateItem{{KeyID: one, ExpectedRevision: 2}}}, 200, &result)
	if result.Healthy || result.Items[0].Status != "unavailable" {
		t.Fatal("audit failure reported success", result)
	}
	stored, err := f.repo.ReadState(context.Background(), one)
	if err != nil || stored.Enabled || stored.Revision != 2 || f.count("operation_audits") != auditBefore {
		t.Fatal("state audit partial commit", stored, err)
	}
	f.exec(`DROP TRIGGER fail_state_audit`)
	f.call("POST", "keys/reconcile", nil, 200, nil)
	if !f.server.states.Healthy() {
		t.Fatal("state did not reconcile")
	}
	f.repo.Close()
	reopened, err := store.OpenSQLite(context.Background(), f.dir)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = reopened
	state, err := reopened.ReadState(context.Background(), one)
	if err != nil || state.Enabled || state.Revision != 2 {
		t.Fatal(state, err)
	}
}

func TestChannelLimitAndModelReference(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "capability-check")
	c := channelInput()
	c.Protocols = []domain.Protocol{domain.Gemini}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: c}, 422, nil)
	f.call("DELETE", "channels/"+ch, domain.RevisionRequest{DraftRevision: f.draft().Revision}, 200, nil)
	_ = m
	for len(f.draft().Config.Channels) < domain.MaxChannels {
		f.channel()
	}
	var page domain.ChannelPage
	cursor := ""
	total := 0
	for {
		path := "channels?limit=50"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		f.call("GET", path, nil, 200, &page)
		if len(page.Items) > 50 {
			t.Fatal("unbounded page")
		}
		total += len(page.Items)
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if total != 200 {
		t.Fatal("missing channel page", total)
	}
	f.call("POST", "channels", domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: channelInput()}, 422, nil)
}

func TestHistoricalIPClaimsAreReservedWithoutReassigning(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "historic-key-a\nhistoric-key-b")
	a, b := keys.Items[0].KeyID, keys.Items[1].KeyID
	old := f.draft().Config
	old.Channels[0].IPRewrite = domain.IPRewrite{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1"}, Bindings: map[string]string{a: "192.0.2.1"}}
	raw, _ := json.Marshal(old)
	f.exec(`UPDATE config_versions SET config_json=? WHERE id=1`, string(raw))
	// Keep the normalized PG-013 reference index consistent with this direct SQL fixture.
	f.exec(`INSERT INTO version_bindings VALUES(1,?,?,?)`, ch, "192.0.2.1", a)
	// The current draft has no binding; only persisted historical ownership protects this IP.
	req := domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: channelInput()}
	req.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.2"}}
	f.call("PATCH", "channels/"+ch, req, 422, nil)
	if f.count("ip_claims") != 0 {
		t.Fatal("rejected history removal left claims")
	}
	req.IPRewrite.Addresses = []string{"192.0.2.1"}
	var d domain.Draft
	f.call("PATCH", "channels/"+ch, req, 200, &d)
	if d.Config.Channels[0].IPRewrite.Bindings[a] != "192.0.2.1" || d.Config.Channels[0].IPRewrite.Bindings[b] != "" {
		t.Fatal("historical IP granted to another key", d.Config.Channels[0].IPRewrite)
	}
}
