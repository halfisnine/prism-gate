package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestGlobalQuotaPreviewOriginsModesAndPurity(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "single", "global-preview-key")
	f.publish()
	before := f.live()
	audits := f.count("operation_audits")
	local := domain.QuotaRule{ID: "same", Name: "local", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "key_quota"}
	global := local
	global.Name = "global"
	global.Reason = "balance"
	req := domain.QuotaPreviewRequest{Adapter: domain.NewAPI, Status: 403, Body: `{"error":{"code":"wallet_empty"}}`, QuotaMode: "inherit", Rules: []domain.QuotaRule{local}, GlobalRules: []domain.QuotaRule{global}}
	check := func(scope, name string) {
		t.Helper()
		var r domain.QuotaPreviewResult
		f.call("POST", "live/quota-rules/preview", req, 200, &r)
		if r.Matched != (scope != "") || r.RuleScope != scope || r.RuleName != name {
			t.Fatal(r)
		}
	}
	check("channel", "local")
	req.Rules[0].Enabled = false
	check("global", "global")
	req.QuotaMode = "local"
	check("", "")
	req.QuotaMode = "disabled"
	req.Rules[0].Enabled = true
	check("", "")
	req.Scope = "global"
	req.Rules = []domain.QuotaRule{global}
	check("global", "global")
	req.Incomplete = true
	check("", "")
	req.Incomplete = false
	req.Scope = "invalid"
	f.call("POST", "live/quota-rules/preview", req, 422, nil)
	req.Scope = ""
	req.QuotaMode = "invalid"
	f.call("POST", "live/quota-rules/preview", req, 422, nil)
	state, _ := f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if !reflect.DeepEqual(f.live(), before) || f.count("operation_audits") != audits || !state.Enabled || state.Revision != 1 {
		t.Fatal("preview mutated")
	}
}

func TestGlobalQuotaLiveSaveCASRestoreAndChannelProbe(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(403)
		io.WriteString(w, `{"error":{"code":"wallet_empty"}}`)
	}))
	defer down.Close()
	f := entitySetup(t)
	ch, keys := f.toolChannel(down.URL)
	f.model(ch, "global-quota")
	f.publish()
	before := f.live()
	settings := before.Config.Settings
	settings.GlobalQuotaRules = map[domain.Adapter][]domain.QuotaRule{domain.NewAPI: {{ID: "wallet", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "balance"}}}
	patch := map[string]any{"draft_revision": before.Revision, "settings": settings}
	f.call("PATCH", "live/draft", patch, 200, nil)
	f.call("PATCH", "live/draft", patch, 409, nil)
	saved := f.live()
	if !reflect.DeepEqual(saved.Config.Channels, before.Config.Channels) || !reflect.DeepEqual(saved.Config.Models, before.Config.Models) || !reflect.DeepEqual(saved.Config.Prices, before.Config.Prices) {
		t.Fatal("global save changed unrelated config")
	}
	// Existing channels do not inherit automatically.
	probe := func(want string) {
		t.Helper()
		var r domain.ProbeResult
		f.call("POST", "live/keys/"+keys[0]+"/probe", domain.ProbeRequest{DraftRevision: f.live().Revision, Protocol: domain.Chat, Model: "native"}, 200, &r)
		if r.Category != want {
			t.Fatal(r)
		}
		log := waitManagementLog(t, f, r.RequestID)
		if want == "quota_insufficient" && log.Attempts[0].ClassificationRule != "global.wallet" {
			t.Fatal("origin not logged", log)
		}
	}
	probe("auth_error")
	mode := "inherit"
	in := channelInput()
	in.BaseURL = down.URL
	in.Protocols = saved.Config.Channels[0].Protocols
	in.QuotaMode = &mode
	in.QuotaRules = []domain.QuotaRule{}
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: saved.Revision, ChannelInput: in}, 200, nil)
	inherited := f.live()
	probe("quota_insufficient")
	in.QuotaMode = nil
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: f.live().Revision, ChannelInput: in}, 200, nil)
	if f.live().Config.Channels[0].QuotaMode != "inherit" {
		t.Fatal("omitted mode lost")
	}
	mode = "disabled"
	in.QuotaMode = &mode
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: f.live().Revision, ChannelInput: in}, 200, nil)
	probe("auth_error")
	mode = "invalid"
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: f.live().Revision, ChannelInput: in}, 422, nil)
	settings.GlobalQuotaRules[domain.Adapter("unknown")] = nil
	f.call("PATCH", "live/draft", map[string]any{"draft_revision": f.live().Revision, "settings": settings}, 422, nil)
	current := f.live()
	f.call("POST", "live/history/restore", map[string]any{"expected_version": current.Revision, "source_version": inherited.BaseVersionID}, 200, nil)
	if f.live().Config.Channels[0].QuotaMode != "inherit" || len(f.live().Config.Settings.GlobalQuotaRules[domain.NewAPI]) != 1 {
		t.Fatal("restore lost scope")
	}
	for _, key := range keys {
		state, _ := f.repo.ReadState(context.Background(), key)
		if !state.Enabled {
			t.Fatal("probe disabled key")
		}
	}
}
