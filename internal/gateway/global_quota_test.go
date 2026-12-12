package gateway

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func (f *engineFixture) globalQuota(mode string, local bool) {
	f.t.Helper()
	d, _ := f.repo.Draft(context.Background())
	_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		r := domain.QuotaRule{ID: "wallet", Enabled: true, Codes: []string{"wallet_empty"}, Reason: "balance"}
		c.Settings.GlobalQuotaRules = map[domain.Adapter][]domain.QuotaRule{domain.NewAPI: {r}}
		c.Channels[0].QuotaMode = mode
		c.Channels[0].QuotaRules = []domain.QuotaRule{}
		if local {
			r.Reason = "key_quota"
			c.Channels[0].QuotaRules = []domain.QuotaRule{r}
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.publish()
}

func TestGlobalQuotaJSONAndSSEModesKeepCurrentKeyBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, mode, origin       string
		stream, committed, local bool
	}{
		{name: "json-global", mode: "inherit", origin: "global"},
		{name: "json-channel-first", mode: "inherit", origin: "channel", local: true},
		{name: "json-legacy"},
		{name: "json-local", mode: "local"},
		{name: "json-disabled", mode: "disabled", local: true},
		{name: "sse-precommit", mode: "inherit", origin: "global", stream: true},
		{name: "sse-committed", mode: "inherit", origin: "global", stream: true, committed: true},
		{name: "sse-disabled", mode: "disabled", stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					if n == 1 {
						if tc.committed {
							io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"started\"}}]}\n\n")
							w.(http.Flusher).Flush()
						}
						io.WriteString(w, "data: {\"error\":{\"code\":\"wallet_empty\"}}\n\n")
						return
					}
					io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
					return
				}
				if n == 1 {
					writeQuota(w, `{"error":{"code":"wallet_empty"}}`)
					return
				}
				io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
			}))
			defer down.Close()
			f := protocolEngine(t, down.URL, nil)
			f.globalQuota(tc.mode, tc.local)
			events := make(chan Attempt, 4)
			f.e.ObserveAttempt = func(a Attempt) { events <- a }
			body := `{"model":"public-a"}`
			if tc.stream {
				body = `{"model":"public-a","stream":true}`
			}
			_, raw, m := f.native("/v1/chat/completions", body, nil)
			a := <-events
			want := 1
			if tc.origin != "" && !tc.committed {
				want = 2
			}
			if m.Attempts != want || int(calls.Load()) != want {
				t.Fatal(m, calls.Load(), raw)
			}
			if tc.origin != "" {
				if a.Classification.RuleID != tc.origin+".wallet" {
					t.Fatal(a.Classification)
				}
				assertKeyEnabled(t, f, 0, false)
				assertKeyEnabled(t, f, 1, true)
				if want == 2 {
					b := <-events
					if a.KeyID == b.KeyID || a.TargetID != b.TargetID || a.Channel != b.Channel || a.Version != b.Version {
						t.Fatal("quota changed target/channel/version")
					}
				}
			} else {
				assertKeyEnabled(t, f, 0, true)
				assertKeyEnabled(t, f, 1, true)
			}
			if tc.committed && (!m.Committed || strings.Contains(raw, "[DONE]")) {
				t.Fatal("committed failure replayed or succeeded", raw, m)
			}
			assertReleased(t, f)
		})
	}
}

func TestGlobalQuotaInflightKeepsRulesAfterNewVersion(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			writeQuota(w, `{"error":{"code":"wallet_empty"}}`)
			return
		}
		io.WriteString(w, `{"choices":[]}`)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	f.globalQuota("inherit", false)
	events := make(chan Attempt, 4)
	f.e.ObserveAttempt = func(a Attempt) { events <- a }
	done := make(chan Metadata, 1)
	go func() { _, _, m := f.call(`{"model":"public-a"}`, nil); done <- m }()
	<-entered
	f.globalQuota("disabled", false)
	close(release)
	m := <-done
	a := <-events
	<-events
	if m.Attempts != 2 || a.Classification.RuleID != "global.wallet" {
		t.Fatal("inflight rules changed", m, a.Classification)
	}
	assertReleased(t, f)
}
