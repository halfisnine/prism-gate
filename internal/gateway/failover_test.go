package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func setFailover(t *testing.T, f *engineFixture, change func(*domain.BusinessConfig)) {
	t.Helper()
	ctx := context.Background()
	d, err := f.repo.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.repo.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Models[0].RoutingPolicy = domain.DefaultRoutingPolicy()
		if change != nil {
			change(c)
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
}

const quotaError = `{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`

func TestFailoverQuotaBudgetsIdentityAndRestoration(t *testing.T) {
	calls := make(chan struct{ auth, target, ip, mark string }, 8)
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		json.NewDecoder(r.Body).Decode(&body)
		calls <- struct{ auth, target, ip, mark string }{r.Header.Get("Authorization"), string(body["model"]), r.Header.Get("X-Real-IP"), r.Header.Get("X-Marker")}
		if string(body["future"]) != `1234567890123456789` {
			t.Error("extension lost")
		}
		if strings.Contains(r.Header.Get("Authorization"), "downstream") {
			w.WriteHeader(403)
			io.WriteString(w, quotaError)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":7,"completion_tokens":2}}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	b := multiChannelFixture(t, f, domain.RoundRobin)
	d, _ := f.repo.Draft(context.Background())
	added, err := f.repo.ImportKeys(context.Background(), domain.KeyImport{DraftRevision: d.Revision, ChannelID: f.channel, Format: "lines", Content: "downstream-c"})
	if err != nil {
		t.Fatal(err)
	}
	setFailover(t, f, func(c *domain.BusinessConfig) {
		for i := range c.Channels {
			ch := &c.Channels[i]
			ch.HeaderSet = map[string]string{"X-Marker": ch.ID}
			ch.IPRewrite.Enabled = true
			ch.IPRewrite.Headers = []string{"X-Real-IP"}
			if ch.ID == f.channel {
				ch.IPRewrite.Addresses = []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}
			} else {
				ch.IPRewrite.Addresses = []string{"198.51.100.1"}
				c.Models[0].ChannelBindings[1].Routes[0].DownstreamName = "target-c"
			}
		}
	})
	// Exercise actual IP allocation through the same channel write used by management.
	draft, _ := f.repo.Draft(context.Background())
	for _, ch := range draft.Config.Channels {
		ip := domain.IPInput{Enabled: ch.IPRewrite.Enabled, Headers: ch.IPRewrite.Headers, Addresses: ch.IPRewrite.Addresses}
		current, _ := f.repo.Draft(context.Background())
		_, err := f.repo.WriteChannel(context.Background(), ch.ID, domain.ChannelWrite{DraftRevision: current.Revision, ChannelInput: domain.ChannelInput{Name: ch.Name, BaseURL: ch.BaseURL, Adapter: ch.Adapter, Enabled: true, Protocols: ch.Protocols, IPRewrite: &ip, HeaderSet: &ch.HeaderSet}}, 3600)
		if err != nil {
			t.Fatal(err)
		}
	}
	f.publish()
	attempts := []Attempt{}
	f.e.ObserveAttempt = func(a Attempt) { attempts = append(attempts, a) }
	status, raw, m := f.call(`{"model":"public-a","future":1234567890123456789}`, http.Header{"Authorization": {"Bearer inbound-private"}, "Idempotency-Key": {"inbound-id"}})
	if status != 200 || m.Attempts != 3 || m.ChannelsTried != 2 || m.Channel != b || m.TargetName != "target-c" || m.StopReason != "success" || m.Usage.Input == nil || *m.Usage.Input != 7 {
		t.Fatal(status, string(raw), m)
	}
	for i := 0; i < 3; i++ {
		got := <-calls
		wantTarget := `"target-a"`
		if i == 2 {
			wantTarget = `"target-c"`
		}
		if got.target != wantTarget || got.ip == "" || got.mark != attempts[i].Channel {
			t.Fatal(i, got)
		}
	}
	for i, a := range attempts {
		if a.Attempts != i+1 || a.AssociationID == "" || a.StateRevision == 0 {
			t.Fatal(a)
		}
	}
	if attempts[0].RoutingAction != "next_key" || attempts[1].RoutingAction != "next_channel" || attempts[2].RoutingAction != "success" {
		t.Fatal(attempts)
	}
	for _, id := range f.keys {
		s, _ := f.repo.ReadState(context.Background(), id)
		if s.Enabled {
			t.Fatal("quota still enabled")
		}
	}
	s, _ := f.repo.ReadState(context.Background(), added.Items[0].KeyID)
	if !s.Enabled {
		t.Fatal("untried Key disabled")
	}
	assertReleased(t, f)
}
func TestFailoverClassificationTriggersAndExhaustion(t *testing.T) {
	cases := []struct {
		name              string
		status            int
		body              string
		switches, disable bool
		off               string
	}{
		{"rate", 429, `{"error":{"message":"slow"}}`, true, false, ""},
		{"502", 502, `bad gateway`, true, false, ""}, {"503", 503, `unavailable`, true, false, ""}, {"504", 504, `timeout`, true, false, ""},
		{"model200", 200, `{"error":{"code":"model_not_found","message":"missing"}}`, true, false, ""},
		{"overload200", 200, `{"error":{"type":"overloaded_error","message":"busy"}}`, true, false, ""},
		{"auth", 401, `{"error":{"message":"auth"}}`, false, false, ""}, {"forbidden", 403, `{"error":{"message":"forbidden"}}`, false, false, ""},
		{"badrequest", 400, `{"error":{"message":"bad"}}`, false, false, ""}, {"unknown500", 500, `{"error":{"message":"oops"}}`, false, false, ""},
		{"unknown404", 404, `{"error":{"message":"missing"}}`, false, false, ""},
		{"semantic_auth503", 503, `{"error":{"type":"authentication_error","message":"auth"}}`, false, false, ""},
		{"context503", 503, `{"error":{"code":"context_length_exceeded","message":"long"}}`, false, false, ""},
		{"quota_off", 403, quotaError, false, true, "quota"}, {"rate_off", 429, `{"error":{"message":"slow"}}`, false, false, "rate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				if strings.Contains(r.Header.Get("Authorization"), "second-key") {
					io.WriteString(w, `{"ok":true}`)
					return
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			b := multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) {
				if tc.off == "quota" {
					c.Models[0].RoutingPolicy.Triggers.Quota = false
				}
				if tc.off == "rate" {
					c.Models[0].RoutingPolicy.Triggers.RateLimit = false
				}
			})
			status, raw, m := f.call(`{"model":"public-a"}`, nil)
			if tc.switches {
				if status != 200 || m.Attempts != 2 || m.Channel != b {
					t.Fatal(status, string(raw), m)
				}
			} else if m.Attempts != 1 || m.Channel != f.channel {
				t.Fatal(m)
			}
			if int(n.Load()) != m.Attempts {
				t.Fatal("uncounted replay")
			}
			assertKeyEnabled(t, f, 0, !tc.disable)
			assertKeyEnabled(t, f, 1, true)
			assertReleased(t, f)
		})
	}
}
func TestFailoverBudgetMatrix(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		channels, keys, calls   int
		all                     bool
		wantCalls, wantChannels int
		stop                    string
	}{
		{"default", 3, 2, 6, false, 3, 2, "candidates_exhausted"},
		{"one-channel", 1, 2, 6, false, 2, 1, "channel_limit"},
		{"one-call", 3, 2, 1, false, 1, 1, "call_limit"},
		{"one-key", 3, 1, 6, false, 2, 2, "candidates_exhausted"},
		{"all", 0, 0, 0, true, 3, 2, "candidates_exhausted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				w.WriteHeader(403)
				io.WriteString(w, quotaError)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) {
				p := c.Models[0].RoutingPolicy
				p.MaxChannels.Max = tc.channels
				p.MaxKeysPerChannel.Max = tc.keys
				p.MaxCalls.Max = tc.calls
				if tc.all {
					p.MaxChannels.Mode = domain.All
					p.MaxKeysPerChannel.Mode = domain.All
					p.MaxCalls.Mode = domain.All
				}
			})
			status, raw, m := f.call(`{"model":"public-a"}`, nil)
			if status != 503 || !strings.Contains(string(raw), `model_unavailable`) || m.Attempts != tc.wantCalls || m.ChannelsTried != tc.wantChannels || m.StopReason != tc.stop || int(n.Load()) != tc.wantCalls {
				t.Fatal(status, string(raw), m, n.Load())
			}
			if m.LastAttempt == nil || *m.LastAttempt != tc.wantCalls {
				t.Fatal(m)
			}
			assertReleased(t, f)
		})
	}
}
func TestFailoverEmptyPoolsAndInitialSet(t *testing.T) {
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"ok":true}`) }))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	b := multiChannelFixture(t, f, domain.RoundRobin)
	setFailover(t, f, nil)
	for _, k := range f.keys {
		s, _ := f.repo.ReadState(context.Background(), k)
		if _, err := f.e.states.Change(context.Background(), k, s.Revision, false, "manual", false); err != nil {
			t.Fatal(err)
		}
	}
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 200 || m.Channel != b || m.Attempts != 1 || m.ChannelsTried != 1 {
		t.Fatal(m)
	}
	d, _ := f.repo.Draft(context.Background())
	for _, k := range d.Config.Keys {
		s, _ := f.repo.ReadState(context.Background(), k.ID)
		if s.Enabled {
			f.e.states.Change(context.Background(), k.ID, s.Revision, false, "manual", false)
		}
	}
	status, raw, m := f.call(`{"model":"public-a"}`, nil)
	if status != 503 || m.Attempts != 0 || m.Channel != "" || m.KeyID != "" || m.LastAttempt != nil || m.StopReason != "no_eligible_channel" || !strings.Contains(string(raw), "model_unavailable") {
		t.Fatal(status, string(raw), m)
	}
	assertReleased(t, f)
}
func TestFailoverNetworkEvidenceAndNoImplicitReplay(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(fmt.Sprint(advanced), func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				if r.Header.Get("Authorization") == "Bearer second-key" {
					io.WriteString(w, `{"ok":true}`)
					return
				}
				conn, _, _ := w.(http.Hijacker).Hijack()
				conn.Close()
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = advanced })
			status, _, m := f.call(`{"model":"public-a"}`, http.Header{"Idempotency-Key": {"x"}, "X-Idempotency-Key": {"y"}})
			want := 1
			if advanced {
				want = 2
			}
			if m.Attempts != want || int(n.Load()) != want || advanced && status != 200 {
				t.Fatal(status, m, n.Load())
			}
			assertReleased(t, f)
		})
	}
	// A refused dial is positive unsent evidence and still consumes a call.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"ok":true}`) }))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	b := multiChannelFixture(t, f, domain.RoundRobin)
	setFailover(t, f, func(c *domain.BusinessConfig) { c.Channels[0].BaseURL = "http://" + address })
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 200 || m.Attempts != 2 || m.Channel != b {
		t.Fatal(status, m)
	}
	assertReleased(t, f)
}
func TestFailoverDeadlineAndTerminalErrorPrecedence(t *testing.T) {
	var bCalls atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer second-key" {
			bCalls.Add(1)
			io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
			return
		}
		time.Sleep(600 * time.Millisecond)
		w.WriteHeader(403)
		io.WriteString(w, quotaError)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	multiChannelFixture(t, f, domain.RoundRobin)
	setFailover(t, f, func(c *domain.BusinessConfig) {
		p := c.Models[0].RoutingPolicy
		p.MaxKeysPerChannel.Max = 1
		p.TotalSeconds = 1
	})
	start := time.Now()
	_, _, m := f.call(`{"model":"public-a"}`, nil)
	if m.Reason != "total_timeout" || m.Attempts != 2 || bCalls.Load() != 1 || time.Since(start) > 2*time.Second {
		t.Fatal(m, time.Since(start))
	}
	assertReleased(t, f)
}

func TestFailoverThreeChannelsAndGlobalCallCeiling(t *testing.T) {
	for _, perKey := range []int{2, 5} {
		t.Run(fmt.Sprint(perKey), func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				w.WriteHeader(403)
				io.WriteString(w, quotaError)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			ctx := context.Background()
			d, _ := f.repo.Draft(ctx)
			d, err := f.repo.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "third", BaseURL: ds.URL, Adapter: domain.NewAPI, Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
			if err != nil {
				t.Fatal(err)
			}
			third := d.Config.Channels[2].ID
			for _, ch := range d.Config.Channels {
				current, _ := f.repo.Draft(ctx)
				content := fmt.Sprintf("extra-%s-1\nextra-%s-2\nextra-%s-3\nextra-%s-4\nextra-%s-5", ch.ID, ch.ID, ch.ID, ch.ID, ch.ID)
				if _, err := f.repo.ImportKeys(ctx, domain.KeyImport{DraftRevision: current.Revision, ChannelID: ch.ID, Format: "lines", Content: content}); err != nil {
					t.Fatal(err)
				}
			}
			setFailover(t, f, func(c *domain.BusinessConfig) {
				m := &c.Models[0]
				m.ChannelBindings = append(m.ChannelBindings, domain.ModelChannel{ID: "assoc_third", ChannelID: third, Enabled: true, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{ID: "route_third", DownstreamName: "third-native", Enabled: true, Weight: 1}}})
				m.RoutingPolicy.MaxKeysPerChannel.Max = perKey
			})
			status, _, m := f.call(`{"model":"public-a"}`, nil)
			wantChannels := 3
			if perKey == 5 {
				wantChannels = 2
			}
			if status != 503 || m.Attempts != 6 || n.Load() != 6 || m.ChannelsTried != wantChannels || m.StopReason != "call_limit" {
				t.Fatal(status, m, n.Load())
			}
			assertReleased(t, f)
		})
	}
}

func TestFailoverSelectorRemainingAndBudgetEditsPreserveCursor(t *testing.T) {
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"ok":true}`) }))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	b := multiChannelFixture(t, f, domain.RoundRobin)
	setFailover(t, f, nil)
	_, _, first := f.call(`{"model":"public-a"}`, nil)
	setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.MaxCalls.Max = 5 })
	_, _, next := f.call(`{"model":"public-a"}`, nil)
	if first.Channel != f.channel || next.Channel != b {
		t.Fatal("policy edit reset RR", first, next)
	}
	s := newSelector(domain.Model{RoutingStrategy: domain.Weighted, Routes: []domain.TargetRoute{{ID: "a", Enabled: true, Weight: 3}, {ID: "b", Enabled: true, Weight: 1}}})
	counts := map[string]int{}
	for i := 0; i < 40; i++ {
		v, ok := s.nextAllowed(map[string]bool{"a": true, "b": true})
		if !ok {
			t.Fatal("empty")
		}
		counts[v.ID]++
	}
	if counts["a"] != 30 || counts["b"] != 10 {
		t.Fatal(counts)
	}
	for i := 0; i < 5; i++ {
		v, ok := s.nextAllowed(map[string]bool{"b": true})
		if !ok || v.ID != "b" {
			t.Fatal(v)
		}
	}
	if _, ok := s.nextAllowed(map[string]bool{}); ok {
		t.Fatal("visited returned")
	}
}

func TestFailoverModelTotalOverridesLegacyTotal(t *testing.T) {
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1100 * time.Millisecond)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	setFailover(t, f, func(c *domain.BusinessConfig) {
		c.Settings.Timeouts.Total = 1
		one := 1
		c.Channels[0].Timeouts.Total = &one
		c.Models[0].RoutingPolicy.TotalSeconds = 3
	})
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 200 || m.Attempts != 1 {
		t.Fatal(status, m)
	}
	assertReleased(t, f)
}

func TestFailoverTerminalRulesAreIndependentOfScheduling(t *testing.T) {
	for _, mode := range []string{"aggregate", "closed", "B-parameter"} {
		t.Run(mode, func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				if mode == "B-parameter" && r.Header.Get("Authorization") == "Bearer second-key" {
					w.WriteHeader(400)
					io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"parameter-invalid"}}`)
					return
				}
				w.WriteHeader(403)
				io.WriteString(w, quotaError)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			b := multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) {
				p := c.Models[0].RoutingPolicy
				p.MaxKeysPerChannel.Max = 1
				global := domain.RoutingExhaustedRule("global_exhaust")
				global.Response.Message = "global model unavailable"
				global.Enabled = mode != "closed"
				c.Settings.ErrorRules = append(c.Settings.ErrorRules, global)
				for i := range c.Channels {
					c.Channels[i].ErrorRules = []domain.ErrorRule{{ID: "broad_channel", Name: "channel catchall", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Statuses: []int{400, 403}}, Response: domain.RuleResponse{Message: "channel-specific"}}}
				}
			})
			status, raw, m := f.call(`{"model":"public-a"}`, nil)
			if status != 503 || n.Load() != 2 || m.Attempts != 2 || m.Channel != b {
				t.Fatal(status, string(raw), m, n.Load())
			}
			if mode == "B-parameter" {
				if m.Final == nil || m.Final.Error.Source != "downstream" || !strings.Contains(string(raw), "channel-specific") || m.Reason == "routing_exhausted" {
					t.Fatal(string(raw), m)
				}
			} else {
				if m.Reason != "routing_exhausted" || strings.Contains(string(raw), "channel-specific") || mode == "aggregate" && !strings.Contains(string(raw), "global model unavailable") || mode == "closed" && !strings.Contains(string(raw), "当前模型暂时不可用") {
					t.Fatal(string(raw), m)
				}
			}
			assertReleased(t, f)
		})
	}
}
