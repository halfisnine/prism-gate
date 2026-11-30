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
