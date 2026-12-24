package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func protocolEngine(t *testing.T, base string, configure func(*bootstrap.Config)) *engineFixture {
	f := setupEngine(t, base, configure)
	d, _ := f.repo.Draft(context.Background())
	_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		protocols := []domain.Protocol{domain.Chat, domain.Messages, domain.Gemini}
		c.Channels[0].Protocols = protocols
		for i := range c.Models {
			c.Models[i].Protocols = protocols
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := domain.Chat
		if strings.HasPrefix(r.URL.Path, "/v1/messages") {
			p = domain.Messages
		}
		if strings.HasPrefix(r.URL.Path, "/v1beta/") {
			p = domain.Gemini
		}
		f.e.Inference(w, r, "upstream-a", p)
	}))
	return f
}
func (f *engineFixture) native(path, body string, headers http.Header) (int, string, Metadata) {
	f.t.Helper()
	req, _ := http.NewRequest("POST", f.server.URL+path, strings.NewReader(body))
	req.Header = headers
	res, err := f.server.Client().Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	select {
	case meta := <-f.events:
		return res.StatusCode, string(raw), meta
	case <-time.After(3 * time.Second):
		f.t.Fatal("no metadata")
	}
	return 0, "", Metadata{}
}
func assertKeyEnabled(t *testing.T, f *engineFixture, key int, want bool) {
	t.Helper()
	s, err := f.repo.ReadState(context.Background(), f.keys[key])
	if err != nil || s.Enabled != want {
		t.Fatal(s, err)
	}
}

func TestSSEFragmentationMultilineHeartbeatUTF8AndExtensions(t *testing.T) {
	frames := ": keepalive\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}],\n" + "data: \"future\":\"你好\"}\n\n" +
		"event: vendor_extension\ndata: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"function\":{\"arguments\":\"{\\\"x\\\":1}\"}}],\"thinking\":\"思考\",\"image\":\"data:abc\"}}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4}}\n\n" +
		"data: [DONE]\n\n"
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, b := range []byte(frames) {
			_, _ = w.Write([]byte{b})
			w.(http.Flusher).Flush()
		}
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	attempts := make(chan Attempt, 2)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true,"tools":[{"type":"function","function":{"parameters":{"type":"object"}}}],"reasoning_effort":"high"}`, nil)
	if status != 200 || raw != frames || !m.Committed || m.Attempts != 1 || m.FirstResponseMS == nil || m.Usage.Input == nil || *m.Usage.Output != 4 {
		t.Fatal(status, raw, m)
	}
	a := <-attempts
	if len(a.ResponseBody) != 0 || len(a.RequestBody) != 0 || a.Final != nil {
		t.Fatal("success body retained", a)
	}
	assertReleased(t, f)
}
func TestSSEPrecommitQuotaUsesNextKeyAndSameTarget(t *testing.T) {
	var mu sync.Mutex
	observed := []string{}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		observed = append(observed, r.Header.Get("Authorization")+" "+string(raw))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if r.Header.Get("Authorization") == "Bearer downstream-a" {
			_, _ = io.WriteString(w, "data: {\"response\":{\"error\":{\"code\":\"insufficient_user_quota\",\"message\":\"wallet quota insufficient\"}}}\n\n")
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || strings.Contains(raw, "quota") || strings.Contains(raw, "hidden-heartbeat") || m.Attempts != 2 || m.Final != nil {
		t.Fatal(status, raw, m)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(observed) != 2 || !strings.Contains(observed[0], `"model":"`+m.TargetName+`"`) || !strings.Contains(observed[1], `"model":"`+m.TargetName+`"`) {
		t.Fatal(observed)
	}
	assertKeyEnabled(t, f, 0, false)
	assertKeyEnabled(t, f, 1, true)
	assertReleased(t, f)
}
func TestSSECommittedQuotaDisablesWithoutReplayOrSuccessMarker(t *testing.T) {
	var calls atomic.Int32
	start := "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, start)
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, "data: {\"error\":{\"code\":\"insufficient_user_quota\",\"message\":\"wallet quota insufficient\"}}\n\ndata: [DONE]\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	d, _ := f.repo.Draft(context.Background())
	_, _ = f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for i := range c.Settings.ErrorRules {
			c.Settings.ErrorRules[i].Enabled = true
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	f.publish()
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || !strings.HasPrefix(raw, start) || strings.Contains(raw, "[DONE]") || !strings.Contains(raw, "quota_exhausted") || calls.Load() != 1 || m.Attempts != 1 || m.Final == nil || m.Final.Response.RuleID != "builtin_quota" || !m.Committed || m.Final.Response.Status != 200 {
		t.Fatal(status, raw, m)
	}
	assertKeyEnabled(t, f, 0, false)
	assertKeyEnabled(t, f, 1, true)
	assertReleased(t, f)
}
func TestSSEInspectionAndEventLimitsNeverDisableKey(t *testing.T) {
	for _, stage := range []string{"first", "later"} {
		t.Run(stage, func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if stage == "later" {
					_, _ = io.WriteString(w, "data: {\"choices\":[]}\n\n")
					w.(http.Flusher).Flush()
				}
				size := 65 << 10
				if stage == "later" {
					size = 1 << 20
				}
				_, _ = io.WriteString(w, "data: {\"future\":\""+strings.Repeat("x", size)+"\"}\n\ndata: [DONE]\n\n")
			}))
			defer down.Close()
			f := protocolEngine(t, down.URL, nil)
			status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
			want := 502
			if stage == "later" {
				want = 200
			}
			if status != want || m.Attempts != 1 || m.Final == nil || strings.Contains(raw, "[DONE]") || m.Reason != "stream_protocol_error" {
				t.Fatal(status, raw, m)
			}
			assertKeyEnabled(t, f, 0, true)
			assertReleased(t, f)
		})
	}
}
func TestSSEHeartbeatsDoNotExtendFirstBusinessDeadline(t *testing.T) {
	canceled := make(chan struct{}, 1)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				canceled <- struct{}{}
				return
			case <-ticker.C:
				_, _ = io.WriteString(w, ": ping\n\n")
				w.(http.Flusher).Flush()
			}
		}
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	in := f.channelInput()
	one := 1
	in.Timeouts.First = &one
	in.Timeouts.Idle = &one
	f.changeChannel(in)
	f.publish()
	started := time.Now()
	status, _, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || !m.Committed || m.FirstResponseMS != nil || m.Attempts != 1 || m.Reason != "first_response_timeout" || time.Since(started) > 2500*time.Millisecond {
		t.Fatal(status, m, time.Since(started))
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("downstream IO retained")
	}
	assertKeyEnabled(t, f, 0, true)
	assertReleased(t, f)
}
func TestSSEIdleTimeoutAndClientCancellationReleaseIO(t *testing.T) {
	for _, mode := range []string{"idle", "cancel", "total"} {
		t.Run(mode, func(t *testing.T) {
			canceled := make(chan struct{}, 1)
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"choices\":[]}\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				canceled <- struct{}{}
			}))
			defer down.Close()
			f := protocolEngine(t, down.URL, func(c *bootstrap.Config) {
				if mode == "total" {
					c.Limits.MaxRequestDuration = 200 * time.Millisecond
				}
			})
			if mode == "idle" {
				in := f.channelInput()
				one := 1
				in.Timeouts.Idle = &one
				f.changeChannel(in)
				f.publish()
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"public-a","stream":true}`))
			res, err := f.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b := bufio.NewReader(res.Body)
			line, err := b.ReadString('\n')
			if err != nil || !strings.Contains(line, "choices") {
				t.Fatal(line, err)
			}
			if mode == "cancel" {
				cancel()
			}
			_, _ = io.ReadAll(b)
			res.Body.Close()
			var m Metadata
			select {
			case m = <-f.events:
			case <-time.After(3 * time.Second):
				t.Fatal("inference retained")
			}
			want := "stream_idle_timeout"
			if mode == "cancel" {
				want = "client_canceled"
			}
			if mode == "total" {
				want = "total_timeout"
			}
			if m.Reason != want || m.Attempts != 1 || !m.Committed {
				t.Fatal(m)
			}
			select {
			case <-canceled:
			case <-time.After(time.Second):
				t.Fatal("socket retained")
			}
			assertReleased(t, f)
		})
	}
}
func TestSSEBlockedUpstreamWriteIsInterruptedByTotalOrIdleDeadline(t *testing.T) {
	for _, mode := range []string{"total", "idle"} {
		t.Run(mode, func(t *testing.T) {
			canceled := make(chan struct{}, 1)
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				frame := "data: {\"choices\":[],\"future\":\"" + strings.Repeat("x", 32<<10) + "\"}\n\n"
				for {
					select {
					case <-r.Context().Done():
						canceled <- struct{}{}
						return
					default:
						if _, err := io.WriteString(w, frame); err != nil {
							canceled <- struct{}{}
							return
						}
						w.(http.Flusher).Flush()
					}
				}
			}))
			defer down.Close()
			f := protocolEngine(t, down.URL, func(c *bootstrap.Config) {
				c.Limits.MaxRequestDuration = 300 * time.Millisecond
				if mode == "idle" {
					c.Limits.MaxRequestDuration = 5 * time.Second
				}
			})
			if mode == "idle" {
				in := f.channelInput()
				one := 1
				in.Timeouts.Idle = &one
				f.changeChannel(in)
				f.publish()
			}
			started := time.Now()
			conn, err := net.Dial("tcp", strings.TrimPrefix(f.server.URL, "http://"))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			body := `{"model":"public-a","stream":true}`
			_, err = fmt.Fprintf(conn, "POST /v1/chat/completions HTTP/1.1\r\nHost: test\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
			if err != nil {
				t.Fatal(err)
			}
			// Do not consume a byte: the gateway must release its blocked socket write.
			select {
			case m := <-f.events:
				if m.Attempts != 1 || !m.Committed || m.Final == nil || m.Final.WriteError == "" || mode == "idle" && m.Reason != "stream_idle_timeout" || mode == "total" && m.Reason != "total_timeout" {
					t.Fatal(m)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("blocked upstream write ignored deadline")
			}
			select {
			case <-canceled:
			case <-time.After(time.Second):
				t.Fatal("downstream not closed")
			}
			if mode == "idle" && time.Since(started) > 3*time.Second {
				t.Fatal("idle cancel did not interrupt blocked write", time.Since(started))
			}
			assertReleased(t, f)
		})
	}
}

func TestSSELargeNativeErrorKeepsBoundedRecordAndReleasesEventBudget(t *testing.T) {
	errorJSON := `{"error":{"message":"` + strings.Repeat("x", 900<<10) + `","code":"provider_error"}}`
	frames := "data: {\"choices\":[]}\n\ndata: " + errorJSON + "\n\n"
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, frames+"data: [DONE]\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || withoutRequestID(t, raw, m.RequestID) != frames || m.Attempts != 1 || m.Final == nil || !m.Final.ResponseBodyTruncated || len(m.Final.Response.Body) > snapshotBodyLimit {
		t.Fatal("large error response or record changed", status, len(raw), m)
	}
	assertKeyEnabled(t, f, 0, true)
	assertReleased(t, f)
}
