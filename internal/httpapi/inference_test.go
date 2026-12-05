package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/gateway"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAuthenticatedChatEntryUsesPublishedConfiguration(t *testing.T) {
	observed := make(chan string, 4)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0" {
			t.Errorf("unexpected downstream User-Agent: %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		observed <- r.URL.Path + " " + r.Header.Get("Authorization") + " " + string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"real socket"}}]}`)
	}))
	defer downstream.Close()
	f := entitySetup(t)
	ch := f.channel()
	f.importKey(ch, "single", "real-downstream-key")
	f.model(ch, "real-public")
	input := channelInput()
	input.BaseURL = downstream.URL
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: input}, 200, nil)
	f.publish()
	meta := make(chan gateway.Metadata, 4)
	f.server.engine.Observe = func(m gateway.Metadata) { meta <- m }
	call := func(credential string, want int) {
		t.Helper()
		req, _ := http.NewRequest("POST", f.http.URL+"/v1/chat/completions", bytes.NewBufferString(`{"model":"real-public","future":1234567890123456789}`))
		req.Header.Set("Authorization", "Bearer "+credential)
		res, err := f.http.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want || !json.Valid(raw) {
			t.Fatal(res.StatusCode, string(raw))
		}
	}
	call(f.admin, 401)
	call(f.server.config.Auth.UpstreamKeys[1].Value, 200)
	if got := <-observed; !strings.Contains(got, "/v1/chat/completions Bearer real-downstream-key") || !strings.Contains(got, `"future":1234567890123456789`) {
		t.Fatal(got)
	}
	actual := <-meta
	if actual.UpstreamSlot != "upstream-b" || actual.Version != 2 || actual.KeyID == "" || actual.TargetID == "" {
		t.Fatal(actual)
	}
	input.Enabled = false
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: input}, 200, nil)
	call(f.server.config.Auth.UpstreamKeys[0].Value, 200)
	<-observed
	<-meta
	f.publish()
	call(f.server.config.Auth.UpstreamKeys[0].Value, 503)
	if m := <-meta; m.Attempts != 0 {
		t.Fatal("disabled channel forwarded", m)
	}
	f.server.Drain()
	res, err := f.http.Client().Get(f.http.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 503 {
		t.Fatal("draining remains ready")
	}
}

func TestEntryURLAndHeaderLimits(t *testing.T) {
	s, c := fixture(t)
	for _, tc := range []struct {
		path    string
		headers map[string]string
		status  int
	}{
		{"/v1/chat/completions?padding=" + strings.Repeat("x", 8192), nil, 414},
		{"/v1/chat/completions", map[string]string{"Authorization": "Bearer " + c.Auth.UpstreamKeys[0].Value, "X-Padding": strings.Repeat("x", 33<<10)}, 431},
	} {
		status, _ := request(t, s, "POST", tc.path, tc.headers)
		if status != tc.status {
			t.Fatal(status, tc.status)
		}
	}
}

func TestAuthenticatedChatQuotaRetryUsesRealStateAndPublishedSupplement(t *testing.T) {
	var calls atomic.Int32
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			w.WriteHeader(402)
			_, _ = io.WriteString(w, `{"error":{"code":"key_budget_empty","message":"Key allowance depleted permanently"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer downstream.Close()
	f := entitySetup(t)
	ch := f.channel()
	f.importKey(ch, "lines", "quota-a\nquota-b")
	f.model(ch, "quota-public")
	input := channelInput()
	input.Adapter = domain.Sub2API
	input.BaseURL = downstream.URL
	input.QuotaRules = []domain.QuotaRule{{ID: "key_empty", Enabled: true, Statuses: []int{402}, Codes: []string{"key_budget_empty"}, Message: "Key allowance depleted permanently", Reason: "key_quota"}}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: input}, 200, nil)
	f.publish()
	events := make(chan gateway.Attempt, 2)
	f.server.engine.ObserveAttempt = func(a gateway.Attempt) { events <- a }
	req, _ := http.NewRequest("POST", f.http.URL+"/v1/chat/completions", strings.NewReader(`{"model":"quota-public"}`))
	req.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
	res, err := f.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	a, b := <-events, <-events
	if res.StatusCode != 200 || string(raw) != `{"ok":true}` || calls.Load() != 2 || a.Classification.Reason != "key_quota" || a.Classification.RuleID != "channel.key_empty" || a.KeyID == b.KeyID {
		t.Fatal(res.StatusCode, string(raw), calls.Load(), a, b)
	}
	state, err := f.server.states.Read(context.Background(), a.KeyID)
	if err != nil || state.Enabled {
		t.Fatal(state, err)
	}
}
