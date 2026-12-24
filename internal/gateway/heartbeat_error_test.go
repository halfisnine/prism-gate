package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
)

const heartbeatRateError = `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"fixture overloaded"}}`

func TestSSEHeartbeatFlushesBeforeProviderBusinessData(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"public-a","stream":true}`))
	resp, err := f.server.Client().Do(req)
	if err != nil {
		unblock()
		t.Fatal("heartbeat was not flushed while provider waited", err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	if err != nil || line != ": PING\n" {
		unblock()
		t.Fatal(line, err)
	}
	blank, err := reader.ReadString('\n')
	if err != nil || blank != "\n" {
		unblock()
		t.Fatal(blank, err)
	}
	unblock()
	rest, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(rest), "answer") || !strings.Contains(string(rest), "[DONE]") {
		t.Fatal(string(rest), err)
	}
	m := <-f.events
	if !m.Committed || m.FirstResponseMS == nil || m.Attempts != 1 {
		t.Fatal(m)
	}
	assertReleased(t, f)
}

func TestSSEHeartbeatBareErrorRulesAcrossProtocols(t *testing.T) {
	for _, tc := range failoverProtocols() {
		for _, ending := range []string{"eof", "lf", "pretty_crlf", "unfinished_http"} {
			t.Run(fmt.Sprintf("%s/%s", tc.p, ending), func(t *testing.T) {
				var calls atomic.Int32
				rawError := heartbeatRateError
				if ending == "pretty_crlf" {
					rawError = "{\r\n  \"error\": {\r\n    \"type\": \"rate_limit_error\",\r\n    \"code\": \"rate_limit_exceeded\",\r\n    \"message\": \"fixture overloaded\"\r\n  }\r\n}\r\n"
				}
				if ending == "lf" {
					rawError += "\n\n"
				}
				wire := ": PING\n\n" + rawError
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					if ending == "unfinished_http" {
						unfinishedErrorResponse(t, w, 200, "text/event-stream", wire)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					for _, b := range []byte(wire) {
						w.Write([]byte{b})
						w.(http.Flusher).Flush()
					}
				}))
				defer down.Close()
				f := nativeFailover(t, down.URL, tc)
				setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.RateLimit = false })
				attempts := make(chan Attempt, 4)
				f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
				d, _ := f.repo.Draft(context.Background())
				_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
					c.Channels[0].ErrorRules = []domain.ErrorRule{{ID: "heartbeat_rate", Name: "busy", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Codes: []string{"rate_limit_exceeded"}}, Response: domain.RuleResponse{Message: "服务繁忙，请稍后重试。"}}}
					return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				f.publish()
				path, body := recoveryRequest(tc, true)
				status, raw, m := f.native(path, body, nil)
				if status != 200 || calls.Load() != 1 || m.Attempts != 1 || !m.Committed || m.Final == nil || m.Final.Response.RuleID != "heartbeat_rate" || m.Final.Error.Code != "rate_limit_exceeded" || m.Final.Error.Source != "downstream" {
					t.Fatal(status, raw, m, calls.Load())
				}
				if !strings.HasPrefix(raw, ": PING\n\n") || !strings.Contains(raw, "服务繁忙，请稍后重试。") || strings.Contains(raw, "gateway_internal_error") || strings.Contains(raw, "fixture overloaded") || strings.Contains(raw, "[DONE]") {
					t.Fatal(raw)
				}
				a := <-attempts
				if strings.TrimSpace(string(a.ResponseBody)) != strings.TrimSpace(wire) || a.Classification.Category != "rate_limited" || !a.Committed {
					t.Fatal(a)
				}
				assertKeyEnabled(t, f, 0, true)
				assertKeyEnabled(t, f, 1, true)
				assertReleased(t, f)
			})
		}
	}
}

func TestSSEHeartbeatBusinessQuotaNeverReplays(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\ndata: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"+quotaError)
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || calls.Load() != 1 || m.Attempts != 1 || !m.Committed || m.Final == nil || m.Final.Error.Category != "quota" || strings.Contains(raw, "[DONE]") {
		t.Fatal(status, raw, m, calls.Load())
	}
	assertKeyEnabled(t, f, 0, false)
	assertKeyEnabled(t, f, 1, true)
	assertReleased(t, f)
}

func TestSSEBareErrorRejectsPartialNonErrorOversizedAndInvalidUTF8(t *testing.T) {
	for name, raw := range map[string]string{
		"partial":            `{"error":{"message":"overloaded","code":"rate_limit_exceeded"}`,
		"success":            `{"choices":[{"delta":{"content":"not an SSE frame"}}]}`,
		"empty_error":        `{"error":{}}`,
		"oversized":          `{"error":{"message":"` + strings.Repeat("x", adapter.MaxErrorBytes) + `"}}`,
		"invalid_utf8":       strings.Replace(heartbeatRateError, "fixture", "\xff", 1),
		"multiple_documents": heartbeatRateError + `{}`,
		"multiple_lines":     heartbeatRateError + "\n{}\n",
	} {
		t.Run(name, func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, ": PING\n\n"+raw)
			}))
			defer down.Close()
			f := protocolEngine(t, down.URL, nil)
			status, text, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
			if status != 200 || !m.Committed || m.Final == nil || m.Final.Error.Source != "local" || m.Attempts != 1 || strings.Contains(text, "[DONE]") {
				t.Fatal(status, text, m)
			}
			assertKeyEnabled(t, f, 0, true)
			assertKeyEnabled(t, f, 1, true)
			assertReleased(t, f)
		})
	}
}

func TestSSEBareErrorWithoutRuleUsesProtocolErrorFrame(t *testing.T) {
	for _, tc := range failoverProtocols() {
		t.Run(string(tc.p), func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, ": PING\n\n{\n\"error\":{\"code\":\"rate_limit_exceeded\",\"type\":\"rate_limit_error\",\"message\":\"fixture overloaded\"}\n}\n")
			}))
			defer down.Close()
			f := nativeFailover(t, down.URL, tc)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.RateLimit = false })
			path, body := recoveryRequest(tc, true)
			_, raw, m := f.native(path, body, nil)
			if m.Final == nil || m.Final.Error.Source != "downstream" || m.Attempts != 1 || !strings.Contains(raw, "fixture overloaded") || !strings.Contains(raw, "data: ") || strings.Contains(raw, "[DONE]") {
				t.Fatal(raw, m)
			}
			b := budget{limit: 1 << 20}
			reader, err := newSSEReader(strings.NewReader(raw), 64<<10, 1<<20, &b)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.close()
			if ping, err := reader.next(64 << 10); err != nil || !ping.heartbeat {
				t.Fatal(ping, err)
			}
			frame, err := reader.next(64 << 10)
			if err != nil || frame.heartbeat || frame.done || !strings.Contains(string(frame.data), "fixture overloaded") {
				t.Fatal(frame, err)
			}
			if tc.p == domain.Responses {
				assertResponsesBareErrorFrame(t, frame, 1)
			}
			assertReleased(t, f)
		})
	}
}

func assertResponsesBareErrorFrame(t *testing.T, frame sseFrame, sequence int64) {
	t.Helper()
	var event struct {
		Type      string `json:"type"`
		Code      string `json:"code"`
		Sequence  int64  `json:"sequence_number"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(frame.data, &event); err != nil || frame.event != "error" || event.Type != "error" || event.Code != "rate_limit_exceeded" || event.Sequence != sequence || event.RequestID == "" {
		t.Fatal(string(frame.data), err, event)
	}
}

func TestSSEResponsesBareErrorContinuesSequenceWithoutRule(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\nevent: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":3,\"response\":{\"id\":\"resp_heartbeat_sequence\"}}\n\n"+heartbeatRateError)
	}))
	defer down.Close()
	var tc protocolCase
	for _, candidate := range failoverProtocols() {
		if candidate.p == domain.Responses {
			tc = candidate
		}
	}
	f := nativeFailover(t, down.URL, tc)
	path, body := recoveryRequest(tc, true)
	_, raw, m := f.native(path, body, nil)
	b := budget{limit: 1 << 20}
	reader, err := newSSEReader(strings.NewReader(raw), 64<<10, 1<<20, &b)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.close()
	for i := 0; i < 2; i++ {
		if _, err := reader.next(64 << 10); err != nil {
			t.Fatal(raw, err)
		}
	}
	frame, err := reader.next(64 << 10)
	if err != nil {
		t.Fatal(raw, err)
	}
	assertResponsesBareErrorFrame(t, frame, 4)
	if m.Attempts != 1 || m.Final == nil || m.Final.Error.Source != "downstream" {
		t.Fatal(m)
	}
	assertReleased(t, f)
}

func TestSSEBareErrorBeforeAnyOutputKeepsJSONResponse(t *testing.T) {
	for _, tc := range failoverProtocols() {
		t.Run(string(tc.p), func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, heartbeatRateError)
			}))
			defer down.Close()
			f := nativeFailover(t, down.URL, tc)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy = domain.LegacyRoutingPolicy() })
			path, body := recoveryRequest(tc, true)
			status, raw, m := f.native(path, body, nil)
			if status != 200 || m.Committed || m.Attempts != 1 || m.Final == nil || m.Final.Error.Source != "downstream" || !json.Valid([]byte(raw)) || !strings.Contains(raw, "fixture overloaded") {
				t.Fatal(status, raw, m)
			}
			assertReleased(t, f)
		})
	}
}

func TestSSEResponsesBareNativeErrorShapes(t *testing.T) {
	for name, raw := range map[string]string{
		"root":           `{"type":"error","code":"rate_limit_exceeded","message":"fixture overloaded","param":"fixture"}`,
		"response_error": `{"response":{"error":{"code":"rate_limit_exceeded","message":"fixture overloaded","param":"fixture"}}}`,
	} {
		for _, heartbeat := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/heartbeat=%t", name, heartbeat), func(t *testing.T) {
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					if heartbeat {
						io.WriteString(w, ": PING\n\n")
					}
					io.WriteString(w, raw)
				}))
				defer down.Close()
				var tc protocolCase
				for _, candidate := range failoverProtocols() {
					if candidate.p == domain.Responses {
						tc = candidate
					}
				}
				f := nativeFailover(t, down.URL, tc)
				setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.RateLimit = false })
				if !heartbeat {
					setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy = domain.LegacyRoutingPolicy() })
				}
				path, body := recoveryRequest(tc, true)
				_, text, m := f.native(path, body, nil)
				if m.Final == nil || m.Final.Error.Source != "downstream" || m.Attempts != 1 || !strings.Contains(text, "fixture overloaded") || !strings.Contains(text, `"param":"fixture"`) {
					t.Fatal(text, m)
				}
				if heartbeat {
					b := budget{limit: 1 << 20}
					reader, err := newSSEReader(strings.NewReader(text), 64<<10, 1<<20, &b)
					if err != nil {
						t.Fatal(err)
					}
					defer reader.close()
					if _, err := reader.next(64 << 10); err != nil {
						t.Fatal(err)
					}
					frame, err := reader.next(64 << 10)
					if err != nil {
						t.Fatal(text, err)
					}
					assertResponsesBareErrorFrame(t, frame, 1)
				} else if !json.Valid([]byte(text)) || m.Committed {
					t.Fatal(text, m)
				}
				assertReleased(t, f)
			})
		}
	}
}

func TestSSEHeartbeatOnlyEOFIsNotSuccess(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || !m.Committed || m.FirstResponseMS != nil || m.Attempts != 1 || m.Final == nil || m.Final.Error.Source != "local" || strings.Contains(raw, "[DONE]") {
		t.Fatal(status, raw, m)
	}
	assertReleased(t, f)
}

func TestSSEHeartbeatDoesNotLiftFirstBusinessSizeLimit(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\ndata: {\"choices\":[{\"delta\":{\"content\":\""+strings.Repeat("x", 2048)+"\"}}]}\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, func(c *bootstrap.Config) { c.Limits.SSEFirstBytes = 1024 })
	_, _, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if !m.Committed || m.FirstResponseMS != nil || m.Reason != "stream_protocol_error" || m.Attempts != 1 {
		t.Fatal(m)
	}
	assertReleased(t, f)
}

func TestSSEHeartbeatCancellationStopsProvider(t *testing.T) {
	canceled := make(chan struct{})
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(canceled)
	}))
	defer down.Close()
	f := nativeFailover(t, down.URL, failoverProtocols()[0])
	setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = true })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"public-a","stream":true}`))
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != ": PING\n" {
		t.Fatal(line, err)
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("provider retained after client cancellation")
	}
	select {
	case m := <-f.events:
		if m.Reason != "client_canceled" || m.FirstResponseMS != nil || m.Attempts != 1 || !m.Committed {
			t.Fatal(m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("gateway retained after client cancellation")
	}
	assertReleased(t, f)
}
