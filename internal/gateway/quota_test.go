package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const walletError = `{"error":{"code":"insufficient_user_quota","message":"Insufficient user quota, remaining quota: $0.12"}}`
const preconsumeError = `{"error":{"code":"pre_consume_token_quota_failed","message":"token quota is not enough, token remain quota: $0.12, need quota: $1.00"}}`

func writeQuota(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(403)
	_, _ = io.WriteString(w, body)
}

func TestQuotaRetriesKeepTargetVersionAndRegenerateIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, body, reason string
		codeOnly           bool
	}{{"balance", walletError, "balance", false}, {"preconsume", preconsumeError, "preconsume", false}, {"code-only-message-missing", `{"error":{"code":"wallet_empty"}}`, "balance", true}, {"code-only-message-changed", `{"error":{"code":"wallet_empty","message":"New provider wording"}}`, "balance", true}} {
		t.Run(tc.name, func(t *testing.T) {
			type call struct{ auth, ip, model string }
			var mu sync.Mutex
			var calls []call
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b struct{ Model string }
				_ = json.NewDecoder(r.Body).Decode(&b)
				mu.Lock()
				calls = append(calls, call{r.Header.Get("Authorization"), r.Header.Get("X-Real-IP"), b.Model})
				n := len(calls)
				mu.Unlock()
				if n == 1 {
					writeQuota(w, tc.body)
				} else {
					_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
				}
			}))
			defer down.Close()
			f := setupEngine(t, down.URL, nil)
			in := f.channelInput()
			if tc.codeOnly {
				in.QuotaRules = []domain.QuotaRule{{ID: "trusted_billing", Enabled: true, Statuses: []int{403}, Codes: []string{"wallet_empty"}, Reason: "balance"}}
			}
			in.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1", "192.0.2.2"}}
			f.changeChannel(in)
			f.publish()
			attempts := make(chan Attempt, 4)
			f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
			status, raw, meta := f.call(`{"model":"public-a","messages":[{"role":"user","content":"private"}]}`, http.Header{"Authorization": {"Bearer original-secret"}})
			if status != 200 || !strings.Contains(string(raw), `"ok"`) || meta.Attempts != 2 || meta.Reason != "" {
				t.Fatal(status, string(raw), meta)
			}
			a, b := <-attempts, <-attempts
			if a.Classification.Reason != tc.reason || a.Classification.RuleID == "" || a.KeyID == b.KeyID || a.TargetID != b.TargetID || a.Version != b.Version || string(a.ResponseBody) != tc.body || a.RequestHeaders.Get("Authorization") != "Bearer original-secret" || !strings.Contains(string(a.RequestBody), "private") {
				t.Fatal(a, b)
			}
			if b.RequestBody != nil || b.ResponseBody != nil {
				t.Fatal("saved success body")
			}
			state, _ := f.e.states.Read(context.Background(), a.KeyID)
			if state.Enabled || !strings.HasPrefix(state.Reason, tc.reason+":") {
				t.Fatal(state)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(calls) != 2 || calls[0].auth == calls[1].auth || calls[0].ip == calls[1].ip || calls[0].ip == "" || calls[1].ip == "" || calls[0].model != calls[1].model {
				t.Fatal(calls)
			}
			assertReleased(t, f)
		})
	}
}
func TestQuotaOrdinaryFailuresNeverRetryOrDisable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{{"auth", 401, `{"error":{"code":"invalid_api_key","message":"Invalid token"}}`}, {"forbidden", 403, `{"error":{"message":"Access denied"}}`}, {"rate", 429, `{"error":{"code":"rate_limit_exceeded","message":"quota resource exhausted"}}`}, {"model", 500, `{"error":{"code":"model_not_found","message":"model channel failed"}}`}, {"preconsume-internal", 403, `{"error":{"code":"pre_consume_token_quota_failed","message":"database is locked"}}`}, {"subscription-missing", 403, `{"error":{"code":"insufficient_user_quota","message":"订阅额度不足或未配置订阅: no active subscription"}}`}} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer down.Close()
			f := setupEngine(t, down.URL, nil)
			status, raw, meta := f.call(`{"model":"public-a"}`, nil)
			if status != tc.status || withoutRequestID(t, string(raw), meta.RequestID) != tc.body || meta.Attempts != 1 || calls.Load() != 1 {
				t.Fatal(status, string(raw), meta, calls.Load())
			}
			for _, id := range f.keys {
				s, _ := f.e.states.Read(context.Background(), id)
				if !s.Enabled {
					t.Fatal("false disable", s)
				}
			}
			assertReleased(t, f)
		})
	}
}
func (f *engineFixture) eightKeys(policy domain.AttemptPolicy) {
	f.t.Helper()
	d, _ := f.repo.Draft(context.Background())
	r, err := f.repo.ImportKeys(context.Background(), domain.KeyImport{DraftRevision: d.Revision, ChannelID: f.channel, Format: "lines", Content: "c\nd\ne\nf\ng\nh"})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, i := range r.Items {
		f.keys = append(f.keys, i.KeyID)
	}
	in := f.channelInput()
	in.AttemptPolicy = &policy
	f.changeChannel(in)
	f.publish()
}
func TestQuotaLimitedAndAllUseEachInitialCandidateAtMostOnce(t *testing.T) {
	for _, tc := range []struct {
		mode domain.AttemptMode
		n    int
	}{{domain.Limited, 3}, {domain.All, 8}} {
		t.Run(string(tc.mode), func(t *testing.T) {
			var mu sync.Mutex
			seen := map[string]int{}
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seen[r.Header.Get("Authorization")]++
				mu.Unlock()
				writeQuota(w, walletError)
			}))
			defer down.Close()
			f := setupEngine(t, down.URL, nil)
			p := domain.AttemptPolicy{Mode: tc.mode}
			if tc.mode == domain.Limited {
				p.MaxAttempts = 3
			}
			f.eightKeys(p)
			status, raw, m := f.call(`{"model":"public-a"}`, nil)
			if status != 403 || withoutRequestID(t, string(raw), m.RequestID) != walletError || m.Attempts != tc.n || m.Reason != "quota_insufficient" {
				t.Fatal(status, string(raw), m)
			}
			mu.Lock()
			if len(seen) != tc.n {
				t.Fatal(seen)
			}
			for _, n := range seen {
				if n != 1 {
					t.Fatal("repeated", seen)
				}
			}
			mu.Unlock()
			// A second HTTP request receives a new budget and uses still-enabled members.
			if tc.mode == domain.Limited {
				_, _, next := f.call(`{"model":"public-a"}`, nil)
				if next.Attempts != 3 {
					t.Fatal("budget carried to next HTTP", next)
				}
			}
			assertReleased(t, f)
		})
	}
}
func TestQuotaFixedCandidatesExcludeLaterRestoresImportsAndSkippedDisabled(t *testing.T) {
	var first atomic.Bool
	entered, proceed := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if first.CompareAndSwap(false, true) {
			close(entered)
			<-proceed
		}
		writeQuota(w, walletError)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	f.eightKeys(domain.AttemptPolicy{Mode: domain.All})
	// Exclude h at the initial candidate snapshot.
	disabled, _ := f.e.states.Read(context.Background(), f.keys[7])
	disabled, _ = f.e.states.Change(context.Background(), disabled.KeyID, disabled.Revision, false, "manual", false)
	done := make(chan Metadata, 1)
	go func() { _, _, m := f.call(`{"model":"public-a"}`, nil); done <- m }()
	<-entered
	// Restore h and publish an additional member while A is already in flight.
	_, err := f.e.states.Change(context.Background(), disabled.KeyID, disabled.Revision, true, "restored", false)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := f.repo.Draft(context.Background())
	_, err = f.repo.ImportKeys(context.Background(), domain.KeyImport{DraftRevision: d.Revision, ChannelID: f.channel, Format: "single", Content: "later"})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	// Disable B after S is fixed: its skip consumes no actual attempt.
	b, _ := f.e.states.Read(context.Background(), f.keys[1])
	_, err = f.e.states.Change(context.Background(), b.KeyID, b.Revision, false, "manual", false)
	if err != nil {
		t.Fatal(err)
	}
	close(proceed)
	m := <-done
	if m.Attempts != 6 || calls.Load() != 6 {
		t.Fatal(m, calls.Load())
	}
	assertReleased(t, f)
}
func TestQuotaLateFailureCannotOverwriteManualRestore(t *testing.T) {
	entered, proceed := make(chan struct{}), make(chan struct{})
	var once atomic.Bool
	var restored atomic.Bool
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer downstream-a" && !restored.Load() && once.CompareAndSwap(false, true) {
			close(entered)
			<-proceed
			writeQuota(w, walletError)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	done := make(chan Metadata, 1)
	go func() { _, _, m := f.call(`{"model":"public-a"}`, nil); done <- m }()
	<-entered
	a, _ := f.e.states.Read(context.Background(), f.keys[0])
	a, _ = f.e.states.Change(context.Background(), a.KeyID, a.Revision, false, "other quota", true)
	a, _ = f.e.states.Change(context.Background(), a.KeyID, a.Revision, true, "recharged", false)
	restored.Store(true)
	close(proceed)
	m := <-done
	latest, _ := f.e.states.Read(context.Background(), a.KeyID)
	if !latest.Enabled || latest.Revision != a.Revision || m.Attempts != 2 {
		t.Fatal(latest, a, m)
	}
	// The next RR start is B, then A: recovery is selectable and new requests have fresh budgets.
	_, _, _ = f.call(`{"model":"public-a"}`, nil)
	_, _, fresh := f.call(`{"model":"public-a"}`, nil)
	if fresh.KeyID != a.KeyID || fresh.Attempts != 1 {
		t.Fatal(fresh)
	}
	assertReleased(t, f)
}

type quotaOutboundContext struct {
	context.Context
	observedAt time.Time
}

// quotaDeadlineTransport observes the real outbound contexts without replacing HTTP I/O.
type quotaDeadlineTransport struct {
	base     http.RoundTripper
	contexts chan quotaOutboundContext
}

func (o quotaDeadlineTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	o.contexts <- quotaOutboundContext{Context: r.Context(), observedAt: time.Now()}
	return o.base.RoundTrip(r)
}

func TestQuotaWholeRequestDeadlineAndCancellationStopFurtherCalls(t *testing.T) {
	for _, cancelClient := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelClient), func(t *testing.T) {
			// The budget allows real SQLite/HTTP work under -race. Comparing the
			// actual deadlines below proves retries do not restart that budget.
			const budget = 2 * time.Second
			const watchdog = 10 * time.Second
			var calls atomic.Int32
			startedB, canceledB := make(chan struct{}), make(chan struct{})
			release := make(chan struct{})
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if calls.Add(1) == 1 {
					writeQuota(w, walletError)
					return
				}
				close(startedB)
				select {
				case <-r.Context().Done():
					close(canceledB)
				case <-release:
				}
			}))
			defer down.Close()
			// Even a broken cancellation path must not hang httptest cleanup.
			defer close(release)
			f := setupEngine(t, down.URL, func(c *bootstrap.Config) { c.Limits.MaxRequestDuration = budget })
			contexts := make(chan quotaOutboundContext, 4)
			f.e.client.Transport = quotaDeadlineTransport{base: f.e.transport, contexts: contexts}
			reqCtx, cancel := context.WithTimeout(context.Background(), watchdog)
			defer cancel()
			req, _ := http.NewRequestWithContext(reqCtx, "POST", f.server.URL, strings.NewReader(`{"model":"public-a"}`))
			done := make(chan struct{})
			go func() {
				response, err := f.server.Client().Do(req)
				if err == nil {
					_, _ = io.Copy(io.Discard, response.Body)
					response.Body.Close()
				}
				close(done)
			}()
			wait := func(name string, signal <-chan struct{}) {
				t.Helper()
				select {
				case <-signal:
				case <-time.After(watchdog):
					t.Fatalf("timed out waiting for %s (calls=%d)", name, calls.Load())
				}
			}
			select {
			case <-startedB:
			case <-done:
				t.Fatalf("request ended before second downstream call (calls=%d)", calls.Load())
			case <-time.After(watchdog):
				t.Fatal("second downstream call did not start")
			}
			if cancelClient {
				cancel()
			}
			wait("client completion", done)
			wait("downstream cancellation", canceledB)
			var m Metadata
			select {
			case m = <-f.events:
			case <-time.After(watchdog):
				t.Fatal("gateway did not finish request observation")
			}
			if calls.Load() != 2 || m.Attempts != 2 || len(contexts) != 2 {
				t.Fatal(calls.Load(), m, len(contexts))
			}
			first, second := <-contexts, <-contexts
			firstDeadline, firstOK := first.Deadline()
			secondDeadline, secondOK := second.Deadline()
			if !firstOK || !secondOK || !firstDeadline.Equal(secondDeadline) {
				t.Fatal("retry must share the original whole-request deadline", firstDeadline, secondDeadline)
			}
			if cancelClient {
				if m.Reason != "client_canceled" || second.Err() != context.Canceled {
					t.Fatal("client cancellation did not propagate", m, second.Err())
				}
			} else if m.Reason != "total_timeout" || second.Err() != context.DeadlineExceeded || firstDeadline.Sub(first.observedAt) > budget {
				t.Fatal("whole-request budget did not expire", m, second.Err(), firstDeadline)
			}
			b, _ := f.e.states.Read(context.Background(), f.keys[1])
			if !b.Enabled {
				t.Fatal("timed out B disabled", b)
			}
			assertReleased(t, f)
		})
	}
}

func TestQuotaHTTPOKErrorRetriesAndFailureEvidenceIsBounded(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, walletError)
			return
		}
		w.WriteHeader(500)
		_, _ = io.WriteString(w, strings.Repeat("E", 128<<10))
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	events := make(chan Attempt, 2)
	f.e.ObserveAttempt = func(a Attempt) { events <- a }
	body := `{"model":"public-a","payload":"` + strings.Repeat("x", 128<<10) + `"}`
	status, raw, m := f.call(body, http.Header{"Authorization": {"Bearer raw-upstream"}})
	a, b := <-events, <-events
	if status != 500 || !json.Valid(raw) || !strings.Contains(string(raw), strings.Repeat("E", 1024)) || m.Attempts != 2 || m.Reason != "downstream_error" || calls.Load() != 2 {
		t.Fatal(status, len(raw), m)
	}
	if a.Classification.Category != "quota_insufficient" || a.Status != 200 || !a.RequestTruncated || len(a.RequestBody) != snapshotBodyLimit || a.RequestHeaders.Get("Authorization") != "Bearer raw-upstream" || !b.ResponseTruncated || len(b.ResponseBody) != snapshotBodyLimit {
		t.Fatal(a.Classification, a.Status, a.RequestTruncated, len(a.RequestBody), b.ResponseTruncated, len(b.ResponseBody))
	}
	assertReleased(t, f)
}

func TestConfiguredQuotaDisableAndDeletePublish(t *testing.T) {
	for _, mode := range []string{"disabled", "deleted"} {
		t.Run(mode, func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeQuota(w, `{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`)
			}))
			defer down.Close()
			f := setupEngine(t, down.URL, nil)
			in := f.channelInput()
			in.QuotaRules = domain.DefaultQuotaRules(domain.NewAPI)
			if mode == "disabled" {
				for i := range in.QuotaRules {
					in.QuotaRules[i].Enabled = false
				}
			} else {
				in.QuotaRules = []domain.QuotaRule{}
			}
			f.changeChannel(in)
			f.publish()
			for n := 0; n < 2; n++ {
				status, _, meta := f.call(`{"model":"public-a"}`, nil)
				if status != 403 || meta.Attempts != 1 {
					t.Fatal("hidden classification/retry", status, meta)
				}
				for _, id := range f.keys {
					s, err := f.e.states.Read(context.Background(), id)
					if err != nil || !s.Enabled {
						t.Fatal("disabled key", err, s)
					}
				}
				if n == 0 {
					unchanged := f.channelInput()
					f.changeChannel(unchanged)
					f.publish()
				}
			}
		})
	}
}
