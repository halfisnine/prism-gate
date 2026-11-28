package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRulePreviewUsesStagedConfigAndHasNoPersistentSideEffects(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "single", "preview-secret")
	f.model(ch, "preview-model")
	f.publish()
	before := f.draft()
	active, _ := f.repo.ActiveVersion(context.Background())
	var audits domain.AuditPage
	f.call("GET", "audits?limit=100", nil, 200, &audits)
	count := len(audits.Items)
	global := domain.DefaultErrorRules()
	global[0].Response.Message = "暂存而未保存的消息"
	p := finalerror.PreviewRequest{Protocol: domain.Chat, Global: global, Channel: []domain.ErrorRule{}, Error: finalerror.Error{Source: "downstream", Category: "quota", Status: 403, Body: `{"error":{"message":"余额不足"}}`}}
	var result finalerror.Result
	f.call("POST", "error-rules/preview", p, 200, &result)
	if result.RuleID != "builtin_quota" || !strings.Contains(result.Body, "暂存而未保存的消息") {
		t.Fatal(result)
	}
	var id struct{ ID string }
	f.call("POST", "error-rules/new-id", map[string]any{}, 200, &id)
	if !domain.ValidID(id.ID) || !strings.HasPrefix(id.ID, "rule_") {
		t.Fatal(id)
	}
	after := f.draft()
	newActive, _ := f.repo.ActiveVersion(context.Background())
	f.call("GET", "audits?limit=100", nil, 200, &audits)
	state, _ := f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if before.Revision != after.Revision || active != newActive || count != len(audits.Items) || !state.Enabled || state.Revision != 1 {
		t.Fatal("preview side effect", after.Revision, newActive, len(audits.Items), state)
	}
	for _, cred := range []string{"", f.server.config.Auth.UpstreamKeys[0].Value} {
		req, _ := http.NewRequest("POST", f.http.URL+"/api/admin/error-rules/preview", strings.NewReader(`{}`))
		if cred != "" {
			req.Header.Set("Authorization", "Bearer "+cred)
		}
		res, err := f.http.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Fatal("preview auth", res.StatusCode)
		}
	}
	p.Error.Source = "inbound"
	f.call("POST", "error-rules/preview", p, 422, nil)
	settings := after.Config.Settings
	settings.ErrorRules = settings.ErrorRules[1:]
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: after.Revision, Settings: settings}, 422, nil)
}
func TestRuleSaveSortToggleDeletePublishRollbackAuditAndKeyState(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"error":{"message":"original auth $0.12","code":"invalid_api_key"}}`)
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "a\nb")
	f.model(ch, "rules-model")
	first := domain.ErrorRule{ID: "channel401", Name: "渠道401", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Statuses: []int{401}}, Response: domain.RuleResponse{Message: "channel one"}}
	off := first
	off.ID = "off"
	off.Name = "关闭规则"
	off.Enabled = false
	off.Response.Message = "must never match"
	in := channelInput()
	in.BaseURL = down.URL
	in.ErrorRules = []domain.ErrorRule{off, first}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	old := f.publish()
	var states domain.StateResults
	f.call("POST", "keys/state", domain.StateWrite{Enabled: false, Items: []domain.StateItem{{KeyID: keys.Items[1].KeyID, ExpectedRevision: 1}}}, 200, &states)
	call := func(want string) {
		t.Helper()
		req, _ := http.NewRequest("POST", f.http.URL+"/v1/chat/completions", strings.NewReader(`{"model":"rules-model"}`))
		req.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
		res, err := f.http.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 503 || !strings.Contains(string(raw), want) {
			t.Fatal(res.StatusCode, string(raw), want)
		}
	}
	call("channel one")
	first.Response.Message = "channel two"
	in.ErrorRules = []domain.ErrorRule{first}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	// Global rules also save ordering, disabled state and a deleted default via real API.
	settings := f.draft().Config.Settings
	settings.ErrorRules[1].Enabled = false
	last := settings.ErrorRules[len(settings.ErrorRules)-1]
	settings.ErrorRules = append([]domain.ErrorRule{last}, settings.ErrorRules[:len(settings.ErrorRules)-2]...)
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: f.draft().Revision, Settings: settings}, 200, nil)
	call("channel one")
	current := f.publish()
	call("channel two")
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: current.VersionID, SourceVersion: old.VersionID}, 200, nil)
	call("channel one")
	state, _ := f.repo.ReadState(context.Background(), keys.Items[1].KeyID)
	if state.Enabled || state.Revision != 2 {
		t.Fatal("rollback changed runtime", state)
	}
	var audits domain.AuditPage
	f.call("GET", "audits?limit=100", nil, 200, &audits)
	channelChanges, globalChanges := 0, 0
	for _, a := range audits.Items {
		if a.Action == domain.AuditChannelUpdate {
			channelChanges++
		}
		if a.Action == domain.AuditSettings {
			globalChanges++
		}
	}
	if channelChanges < 2 || globalChanges != 1 {
		t.Fatal("missing automatic save audit", channelChanges, globalChanges)
	}
}

func TestFullLegacyRulesLoadPublishAndRollbackWithoutLoss(t *testing.T) {
	f := entitySetup(t)
	old := domain.EmptyConfig()
	old.SchemaVersion = 2
	old.Settings.ErrorRules = nil
	for i := 0; i < 64; i++ {
		rule := domain.DefaultErrorRules()[1]
		rule.ID = fmt.Sprintf("legacy_%d", i)
		rule.Response.Message = fmt.Sprintf("preserved-%d", i)
		old.Settings.ErrorRules = append(old.Settings.ErrorRules, rule)
	}
	old.Settings.ErrorRules[0].ID = "builtin_quota"
	raw, _ := json.Marshal(old)
	for _, query := range []string{"UPDATE config_versions SET config_json=? WHERE id=1", "UPDATE config_drafts SET config_json=? WHERE id=1"} {
		if _, err := f.db.Exec(query, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if !f.server.engine.Ready(context.Background()) {
		t.Fatal("legacy active snapshot cannot load")
	}
	d := f.draft()
	if len(d.Config.Settings.ErrorRules) != 66 {
		t.Fatal(d.Config.Settings)
	}
	published := f.publish()
	var rolled domain.PublicationResult
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: published.VersionID, SourceVersion: 1}, 200, &rolled)
	if len(rolled.Draft.Config.Settings.ErrorRules) != 66 || rolled.Draft.Config.Settings.ErrorRules[0].LegacyID != "builtin_quota" {
		t.Fatal(rolled)
	}
	for i := 0; i < 64; i++ {
		if rolled.Draft.Config.Settings.ErrorRules[i].Response.Message != fmt.Sprintf("preserved-%d", i) {
			t.Fatal(i)
		}
	}
	preserved, err := f.repo.VersionConfig(context.Background(), 1)
	if err != nil || preserved != string(raw) {
		t.Fatal("historical bytes modified", err)
	}
}

func TestSettingsCannotForgeOrRestoreLegacyExtraSlot(t *testing.T) {
	f := entitySetup(t)
	d := f.draft()
	settings := d.Config.Settings
	settings.ErrorRules = nil
	for i := 0; i < 64; i++ {
		rule := domain.DefaultErrorRules()[1]
		rule.ID = fmt.Sprintf("ordinary_%d", i)
		settings.ErrorRules = append(settings.ErrorRules, rule)
	}
	builtin := domain.DefaultErrorRules()[0]
	builtin.LegacyExtraSlot = true
	settings.ErrorRules = append(settings.ErrorRules, builtin)
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: d.Revision, Settings: settings}, 422, nil)
	if f.draft().Revision != d.Revision {
		t.Fatal("rejected flag wrote draft")
	}
	// Legitimate old migration may voluntarily remove its compatibility allowance.
	old := d.Config
	old.SchemaVersion = 2
	old.Settings.ErrorRules = settings.ErrorRules[:64]
	raw, _ := json.Marshal(old)
	if _, err := f.db.Exec("UPDATE config_drafts SET config_json=? WHERE id=1", string(raw)); err != nil {
		t.Fatal(err)
	}
	migrated := f.draft()
	kept := migrated.Config.Settings
	kept.Timeouts.Total = 800
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: migrated.Revision, Settings: kept}, 200, nil)
	kept.ErrorRules = append([]domain.ErrorRule(nil), kept.ErrorRules[2:]...)
	for i := range kept.ErrorRules {
		kept.ErrorRules[i].LegacyExtraSlot = false
	}
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: f.draft().Revision, Settings: kept}, 200, nil)
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: f.draft().Revision, Settings: settings}, 422, nil)
}
