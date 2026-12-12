package snapshot

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
)

func TestGlobalQuotaSnapshotSharingAndPinnedVersion(t *testing.T) {
	r := memorySetup()
	c := r.draft.Config
	c.SchemaVersion = 7
	rule := domain.QuotaRule{ID: "wallet", Enabled: true, Message: "^Account funds exhausted: [0-9.]+$", Regex: true, Reason: "balance"}
	c.Settings.GlobalQuotaRules = map[domain.Adapter][]domain.QuotaRule{domain.NewAPI: {rule}}
	for _, id := range []string{"a", "b"} {
		c.Channels = append(c.Channels, domain.Channel{ID: id, Name: id, Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, IPRewrite: domain.IPRewrite{Addresses: []string{}}, QuotaMode: "inherit", RouteIdentityID: "identity_" + id})
	}
	raw, _ := json.Marshal(c)
	r.versions[1] = string(raw)
	r.draft.Config = c
	m := New(r, 32<<20, 3600)
	h, err := m.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	a, b := h.Snapshot.quotaRules["a"], h.Snapshot.quotaRules["b"]
	if len(a) != 1 || len(b) != 1 || a[0].Pattern != b[0].Pattern {
		t.Fatal("global patterns not shared")
	}
	body := []byte(`{"error":{"message":"Account funds exhausted: 0"}}`)
	if h.Snapshot.Classify("a", 403, body).RuleID != "global.wallet" {
		t.Fatal("not effective")
	}
	// Public copies must not expose a mutable map into the snapshot.
	if h.Snapshot.Settings().GlobalQuotaRules != nil {
		t.Fatal("mutable map escaped")
	}
	copy, _ := h.Snapshot.ConfigCopy()
	copy.Settings.GlobalQuotaRules[domain.NewAPI][0].Enabled = false
	r.mu.Lock()
	r.draft.Config = copy
	r.mu.Unlock()
	if _, err := m.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: 1, ExpectedActiveVersion: 1}); err != nil {
		t.Fatal(err)
	}
	next, err := m.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Release()
	if next.Snapshot.Classify("a", 403, body).Category == "quota_insufficient" {
		t.Fatal("new version kept disabled rule")
	}
	if h.Snapshot.Classify("a", 403, body).RuleID != "global.wallet" {
		t.Fatal("inflight version mutated")
	}
}
