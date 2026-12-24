package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestHeartbeatFailoverFourProtocols(t *testing.T) {
	for _, tc := range failoverProtocols() {
		for _, failure := range []struct {
			name   string
			status int
			body   string
		}{
			{"rate_bare", 200, heartbeatRateError},
			{"rate_sse", 429, "data: " + heartbeatRateError + "\n\n"},
			{"overload_503", 503, `{"error":{"type":"overloaded_error","message":"fixture overloaded"}}`},
			{"model", 200, misplacedJSONError},
		} {
			t.Run(fmt.Sprintf("%s/%s", tc.p, failure.name), func(t *testing.T) {
				var calls atomic.Int32
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					io.Copy(io.Discard, r.Body)
					w.Header().Set("Content-Type", "text/event-stream")
					if strings.Contains(r.Header.Get(tc.auth), "downstream") {
						w.WriteHeader(failure.status)
						io.WriteString(w, ": PING\n\n"+failure.body)
						return
					}
					io.WriteString(w, ": keepalive\n\n"+tc.start+tc.end)
				}))
				defer down.Close()
				f := nativeFailover(t, down.URL, tc)
				attempts := make(chan Attempt, 4)
				f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
				path, body := recoveryRequest(tc, true)
				status, raw, m := f.native(path, body, nil)
				if status != 200 || calls.Load() != 2 || m.Attempts != 2 || m.ChannelsTried != 2 || !m.Committed || !m.BusinessStarted || m.Reason != "" || m.Final != nil {
					t.Fatal(status, raw, m, calls.Load())
				}
				if !strings.HasPrefix(raw, ": PING\n\n: keepalive\n\n") || strings.Contains(raw, "fixture overloaded") || strings.Contains(raw, "rate_limit_exceeded") || strings.Contains(raw, "No available channel") {
					t.Fatal(raw)
				}
				a, b := <-attempts, <-attempts
				if a.Status != failure.status || a.RoutingAction != "next_channel" || !a.Committed || a.BusinessStarted || b.Channel == a.Channel || !b.BusinessStarted {
					t.Fatal(a, b)
				}
				if tc.p != domain.Gemini && (m.Diagnostic == nil || m.Diagnostic.EndReason != "success") {
					t.Fatal(m.Diagnostic)
				}
				assertKeyEnabled(t, f, 0, true)
				assertKeyEnabled(t, f, 1, true)
				assertReleased(t, f)
			})
		}
	}
}

func TestHeartbeatQuotaKeyAndChannelChain(t *testing.T) {
	for _, legacy := range []bool{true, false} {
		t.Run(fmt.Sprintf("legacy=%t", legacy), func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				auth := r.Header.Get("Authorization")
				if auth == "Bearer downstream-a" || !legacy && auth == "Bearer downstream-b" {
					io.WriteString(w, ": PING\n\n"+quotaError)
					return
				}
				io.WriteString(w, ": PING\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"chain-success\"}}]}\n\ndata: [DONE]\n\n")
			}))
			defer down.Close()
			var f *engineFixture
			if legacy {
				f = protocolEngine(t, down.URL, nil)
			} else {
				f = nativeFailover(t, down.URL, failoverProtocols()[0])
				setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.MaxKeysPerChannel.Max = 2 })
			}
			attempts := make(chan Attempt, 4)
			f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
			status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
			want := 2
			if !legacy {
				want = 3
			}
			if status != 200 || m.Reason != "" || m.Attempts != want || calls.Load() != int32(want) || !m.BusinessStarted || !strings.Contains(raw, "chain-success") || strings.Contains(raw, "wallet quota") {
				t.Fatal(status, raw, m, calls.Load())
			}
			a, b := <-attempts, <-attempts
			if a.Channel != b.Channel || a.TargetID != b.TargetID || a.KeyID == b.KeyID || a.BusinessStarted || !a.Committed {
				t.Fatal(a, b)
			}
			if !legacy {
				c := <-attempts
				if a.RoutingAction != "next_key" || b.RoutingAction != "next_channel" || c.Channel == b.Channel {
					t.Fatal(a, b, c)
				}
			}
			assertKeyEnabled(t, f, 0, false)
			assertKeyEnabled(t, f, 1, legacy)
			assertReleased(t, f)
		})
	}
}

func TestHeartbeatPriorityIndependentOfCrossChannelTrigger(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Model string }
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		if body.Model != "target-c" {
			w.WriteHeader(429)
			io.WriteString(w, ": PING\n\n"+heartbeatRateError)
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"priority-success\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	priorityFixture(t, f, nil, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.RateLimit = false })
	attempts := make(chan Attempt, 4)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || m.Reason != "" || m.Attempts != 3 || m.ChannelsTried != 1 || calls.Load() != 3 || !strings.Contains(raw, "priority-success") || strings.Contains(raw, "rate_limit_exceeded") {
		t.Fatal(status, raw, m)
	}
	a, b, c := <-attempts, <-attempts, <-attempts
	if a.RoutingAction != "next_target" || b.RoutingAction != "next_target" || a.KeyID != b.KeyID || b.KeyID != c.KeyID {
		t.Fatal(a, b, c)
	}
	assertKeyEnabled(t, f, 0, true)
	assertKeyEnabled(t, f, 1, true)
	assertReleased(t, f)
}

func TestHeartbeatFinalFailureBoundaries(t *testing.T) {
	for _, mode := range []string{"quota_off", "rate_off", "call_limit", "channel_limit", "priority_exhausted", "json_error", "dispatch_eof", "all_candidates"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				io.Copy(io.Discard, r.Body)
				if n > 1 && mode == "dispatch_eof" {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err == nil {
						conn.Close()
					}
					return
				}
				if n > 1 && mode == "json_error" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(401)
					io.WriteString(w, `{"error":{"code":"invalid_api_key","message":"fixture auth failed"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(429)
				body := heartbeatRateError
				if mode == "quota_off" || mode == "call_limit" {
					body = quotaError
				}
				io.WriteString(w, ": PING\n\n"+body)
			}))
			defer down.Close()
			f := nativeFailover(t, down.URL, failoverProtocols()[0])
			setFailover(t, f, func(c *domain.BusinessConfig) {
				p := c.Models[0].RoutingPolicy
				if mode == "quota_off" {
					p.Triggers.Quota = false
				}
				if mode == "rate_off" {
					p.Triggers.RateLimit = false
				}
				if mode == "call_limit" {
					p.MaxCalls.Max = 1
				}
				if mode == "channel_limit" {
					p.MaxChannels.Max = 1
				}
			})
			if mode == "priority_exhausted" {
				priorityFixture(t, f, nil, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.RateLimit = false })
			}
			status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
			want := 1
			if mode == "json_error" || mode == "dispatch_eof" || mode == "all_candidates" {
				want = 2
			}
			if mode == "priority_exhausted" {
				want = 3
			}
			if status != 200 || !m.Committed || m.BusinessStarted || m.Reason == "" || m.Final == nil || m.Final.Response.Status != 200 || m.Attempts != want || calls.Load() != int32(want) || strings.Contains(raw, "[DONE]") || strings.Count(raw, "data: ") != 1 {
				t.Fatal(status, raw, m, calls.Load())
			}
			if mode == "call_limit" || mode == "channel_limit" || mode == "all_candidates" {
				if m.Final.Error.LocalReason != "routing_exhausted" {
					t.Fatal(m.Final)
				}
			}
			if mode == "json_error" && (m.Final.Error.Status != 401 || !strings.Contains(raw, "fixture auth failed")) {
				t.Fatal(raw, m.Final)
			}
			assertKeyEnabled(t, f, 0, mode != "quota_off" && mode != "call_limit")
			assertKeyEnabled(t, f, 1, true)
			assertReleased(t, f)
		})
	}
}

func TestHeartbeatAmbiguousTransportRequiresOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, ": PING\n\n")
				if !strings.Contains(r.Header.Get("Authorization"), "downstream") {
					io.WriteString(w, "data: {\"choices\":[]}\n\ndata: [DONE]\n\n")
				}
			}))
			defer down.Close()
			f := nativeFailover(t, down.URL, failoverProtocols()[0])
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = enabled })
			status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
			want := 1
			if enabled {
				want = 2
			}
			if status != 200 || m.Attempts != want || calls.Load() != int32(want) || m.BusinessStarted != enabled || (m.Reason == "") != enabled || strings.Contains(raw, "[DONE]") != enabled {
				t.Fatal(status, raw, m)
			}
			assertKeyEnabled(t, f, 0, true)
			assertReleased(t, f)
		})
	}
}

func TestHeartbeatBusinessEventsForbidReplay(t *testing.T) {
	for _, tc := range failoverProtocols() {
		for _, prefix := range []struct{ name, frame string }{
			{"native_start", tc.start},
			{"usage", "data: {\"usage\":{\"prompt_tokens\":1}}\n\n"},
			{"ping_usage", "event: ping\ndata: {\"type\":\"ping\",\"usage\":{\"prompt_tokens\":1}}\n\n"},
			{"comment_id", ": PING\nid: fixture-id\n\n"},
			{"comment_retry", ": PING\nretry: 1000\n\n"},
		} {
			t.Run(string(tc.p)+"/"+prefix.name, func(t *testing.T) {
				var calls atomic.Int32
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, ": PING\n\n"+prefix.frame+"data: "+heartbeatRateError+"\n\n")
				}))
				defer down.Close()
				f := nativeFailover(t, down.URL, tc)
				path, body := recoveryRequest(tc, true)
				status, raw, m := f.native(path, body, nil)
				if status != 200 || !m.BusinessStarted || m.Attempts != 1 || calls.Load() != 1 || m.Final == nil || m.Final.Error.Source != "downstream" {
					t.Fatal(status, raw, m)
				}
				assertReleased(t, f)
			})
		}
	}
}

func TestHeartbeatResponsesContinuationStaysPinned(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"resp_heartbeat_pinned","output":[]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\n"+quotaError)
	}))
	defer down.Close()
	f := nativeFailover(t, down.URL, failoverProtocols()[1])
	_, _, seed := f.native("/v1/responses", `{"model":"public-a","input":"seed"}`, nil)
	status, raw, m := f.native("/v1/responses", `{"model":"public-a","input":"next","stream":true,"previous_response_id":"resp_heartbeat_pinned"}`, nil)
	if status != 200 || calls.Load() != 2 || m.Attempts != 1 || m.BusinessStarted || m.KeyID != seed.KeyID || m.TargetID != seed.TargetID || m.Channel != seed.Channel || m.Final == nil || m.Final.Error.Category != "quota" {
		t.Fatal(status, raw, seed, m)
	}
	state, err := f.repo.ReadState(context.Background(), seed.KeyID)
	if err != nil || state.Enabled {
		t.Fatal(state, err)
	}
	assertReleased(t, f)
}

func TestHeartbeatAttemptTimeoutsAndTotalDeadline(t *testing.T) {
	for _, mode := range []string{"first", "idle", "total"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, ": PING\n\n")
				w.(http.Flusher).Flush()
				if strings.Contains(r.Header.Get("Authorization"), "downstream") {
					<-r.Context().Done()
					return
				}
				io.WriteString(w, "data: {\"choices\":[]}\n\ndata: [DONE]\n\n")
			}))
			defer down.Close()
			f := protocolEngine(t, down.URL, func(c *bootstrap.Config) {
				if mode == "total" {
					c.Limits.MaxRequestDuration = 200 * time.Millisecond
				}
			})
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = true })
			in := f.channelInput()
			one, two := 1, 2
			in.Timeouts.First, in.Timeouts.Idle = &one, &two
			if mode == "idle" {
				in.Timeouts.First, in.Timeouts.Idle = &two, &one
			}
			f.changeChannel(in)
			f.publish()
			var status int
			var raw string
			var m Metadata
			if mode == "total" {
				resp, err := f.server.Client().Post(f.server.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"public-a","stream":true}`))
				if err != nil {
					t.Fatal(err)
				}
				body, readErr := io.ReadAll(resp.Body)
				resp.Body.Close()
				// A hard total deadline interrupts the actual socket, including
				// the final HTTP chunk. It must never be mistaken for success.
				if readErr != nil && readErr != io.ErrUnexpectedEOF {
					t.Fatal(readErr)
				}
				status, raw, m = resp.StatusCode, string(body), <-f.events
			} else {
				status, raw, m = f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
			}
			if status != 200 || !m.Committed {
				t.Fatal(status, raw, m)
			}
			if mode == "total" {
				if calls.Load() != 1 || m.Attempts != 1 || m.Reason != "total_timeout" || m.BusinessStarted || strings.Contains(raw, "[DONE]") {
					t.Fatal(raw, m, calls.Load())
				}
			} else if calls.Load() != 2 || m.Attempts != 2 || m.Reason != "" || !m.BusinessStarted || m.FirstResponseMS == nil || *m.FirstResponseMS < 800 {
				t.Fatal(raw, m, calls.Load())
			}
			assertReleased(t, f)
		})
	}
}
