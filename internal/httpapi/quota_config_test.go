package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQuotaConfigSavePublishRollbackAndState(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(403)
		io.WriteString(w, `{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`)
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "single", "quota-config-key")
	f.model(ch, "quota-config")
	in := channelInput()
	in.BaseURL = down.URL
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	withDefaults := f.publish()
	if len(f.draft().Config.Channels[0].QuotaRules) != 7 {
		t.Fatal("defaults not exposed")
	}
	in.QuotaRules = []domain.QuotaRule{}
	rev := f.draft().Revision
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: rev, ChannelInput: in}, 200, nil)
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: rev, ChannelInput: in}, 409, nil)
	if len(f.draft().Config.Channels[0].QuotaRules) != 0 {
		t.Fatal("empty lost")
	}
	withoutDefaults := f.publish()
	call := func() {
		t.Helper()
		req, _ := http.NewRequest("POST", f.http.URL+"/v1/chat/completions", strings.NewReader(`{"model":"quota-config"}`))
		req.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
		res, err := f.http.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	call()
	state, _ := f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if !state.Enabled {
		t.Fatal("empty config still classified")
	}
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: withoutDefaults.VersionID, SourceVersion: withDefaults.VersionID}, 200, nil)
	call()
	state, _ = f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if state.Enabled {
		t.Fatal("rollback did not restore configured recognition")
	}
	active, _ := f.repo.ActiveVersion(context.Background())
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: domain.VersionID(active), SourceVersion: withoutDefaults.VersionID}, 200, nil)
	state, _ = f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if state.Enabled {
		t.Fatal("rollback reset runtime state")
	}
	if len(f.draft().Config.Channels[0].QuotaRules) != 0 {
		t.Fatal("rollback resurrected defaults")
	}
}

func TestQuotaPreviewIsPureAndRejectsIncompleteEvidence(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "single", "preview-quota-key")
	before := f.draft()
	var audits domain.AuditPage
	f.call("GET", "audits?limit=100", nil, 200, &audits)
	count := len(audits.Items)
	var defaults []domain.QuotaRule
	f.call("POST", "quota-rules/defaults", domain.QuotaDefaultsRequest{Adapter: domain.NewAPI}, 200, &defaults)
	req := domain.QuotaPreviewRequest{Adapter: domain.NewAPI, Status: 403, Body: `{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`, Rules: defaults}
	var result domain.QuotaPreviewResult
	f.call("POST", "quota-rules/preview", req, 200, &result)
	if !result.Matched || result.RuleName != "账户余额不足" || result.RuleID != "preset_wallet" || result.Evidence["error.code"] != "insufficient_user_quota" {
		t.Fatal(result)
	}
	req.Incomplete = true
	f.call("POST", "quota-rules/preview", req, 200, &result)
	if result.Matched {
		t.Fatal("truncated confirmed")
	}
	req.Incomplete = false
	for i := range req.Rules {
		req.Rules[i].Enabled = false
	}
	f.call("POST", "quota-rules/preview", req, 200, &result)
	if result.Matched {
		t.Fatal("disabled still matched")
	}
	req.Status = 0
	f.call("POST", "quota-rules/preview", req, 422, nil)
	req.Status = 403
	req.Rules[0].Message = "^quota.*"
	f.call("POST", "quota-rules/preview", req, 422, nil)
	f.call("GET", "audits?limit=100", nil, 200, &audits)
	state, _ := f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if f.draft().Revision != before.Revision || len(audits.Items) != count || !state.Enabled || state.Revision != 1 {
		t.Fatal("preview mutated state")
	}
	for _, path := range []string{"quota-rules/defaults", "quota-rules/preview"} {
		res, err := http.Post(f.http.URL+"/api/admin/"+path, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Fatal("no auth", res.StatusCode)
		}
	}
}

func TestQuotaCodeOnlyPreviewAndLivePersistence(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	before := f.live()
	rule := domain.QuotaRule{ID: "trusted_billing", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "balance"}
	req := domain.QuotaPreviewRequest{Adapter: domain.NewAPI, Status: 403, Body: `{"error":{"code":"wallet_empty"}}`, Rules: []domain.QuotaRule{rule}}
	var result domain.QuotaPreviewResult
	f.call("POST", "live/quota-rules/preview", req, 200, &result)
	if !result.Matched || result.RuleID != rule.ID {
		t.Fatal(result)
	}
	req.Incomplete = true
	f.call("POST", "live/quota-rules/preview", req, 200, &result)
	if result.Matched {
		t.Fatal("incomplete evidence classified")
	}
	req.Incomplete = false
	req.Rules[0].Codes = nil
	raw := f.call("POST", "live/quota-rules/preview", req, 422, nil)
	if !strings.Contains(raw, "missing_evidence") {
		t.Fatal(raw)
	}
	if f.live().Revision != before.Revision {
		t.Fatal("preview changed config")
	}
	in := channelInput()
	in.QuotaRules = []domain.QuotaRule{rule}
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: before.Revision, ChannelInput: in}, 200, nil)
	saved := f.live().Config.Channels[0].QuotaRules
	if len(saved) != 1 || len(saved[0].Codes) != 1 || saved[0].Codes[0] != "wallet_empty" || saved[0].Message != "" {
		t.Fatal(saved)
	}
	in.QuotaRules[0].Codes = nil
	in.QuotaRules[0].Statuses = []int{403}
	rev := f.live().Revision
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: rev, ChannelInput: in}, 422, nil)
	if f.live().Revision != rev {
		t.Fatal("invalid write changed config")
	}
}
