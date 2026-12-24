package gateway

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestDiagnosticCanceledStreamKeepsFullRequestWithoutReplaying(t *testing.T) {
	downClosed := make(chan struct{})
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Diagnostic-Trace-ID") != "" || r.Header.Get("X-Silvermoon-Request-ID") != "" {
			t.Error("internal IDs reached supplier")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"provider-id\",\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" \"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(downClosed)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	attempts := make(chan Attempt, 1)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	raw := `{"model":"public-a","messages":[{"role":"system","content":"` + strings.Repeat("long prompt ", 7000) + `"}],"stream":true,"reasoning_effort":"xhigh","stop":["tail-stop"]}`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL+"/v1/chat/completions", strings.NewReader(raw))
	req.Header.Set("X-Diagnostic-Trace-ID", "entry-id")
	req.Header.Set("X-Silvermoon-Request-ID", "silvermoon-id")
	resp, e := f.server.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = bufio.NewReader(resp.Body).ReadString('\n'); e != nil {
		t.Fatal(e)
	}
	cancel()
	resp.Body.Close()
	var meta Metadata
	select {
	case meta = <-f.events:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not finish")
	}
	if meta.Reason != "client_canceled" || meta.Attempts != 1 || meta.Diagnostic == nil {
		t.Fatal(meta)
	}
	saved, e := diagnostic.Decode(meta.Diagnostic.Inbound)
	if e != nil || string(saved) != raw {
		t.Fatal("full inbound lost", e)
	}
	if meta.Diagnostic.Parameters["reasoning_effort"] != "xhigh" || meta.Diagnostic.TraceID != "entry-id" {
		t.Fatal(meta.Diagnostic)
	}
	select {
	case a := <-attempts:
		if a.Diagnostic == nil || a.Diagnostic.EffectiveEvents != 0 || a.Diagnostic.TerminalSeen || a.Diagnostic.ProviderRequestID != "provider-id" {
			t.Fatal(a.Diagnostic)
		}
		saved, e = diagnostic.Decode(a.Diagnostic.Outbound)
		if e != nil || !strings.Contains(string(saved), "tail-stop") {
			t.Fatal("actual supplier body lost", e)
		}
		responseRaw, err := diagnostic.Decode(*a.Diagnostic.Response)
		if err != nil || !strings.Contains(string(responseRaw), "provider-id") || a.Diagnostic.Response.Complete {
			t.Fatal("canceled SSE evidence absent or falsely complete", err, a.Diagnostic)
		}
	case <-time.After(time.Second):
		t.Fatal("missing attempt")
	}
	select {
	case <-downClosed:
	case <-time.After(time.Second):
		t.Fatal("supplier body not closed")
	}
}

func TestDiagnosticManagementLateValidationKeepsResponse(t *testing.T) {
	for _, raw := range []string{`{"unexpected":"HTTP200 but no choices"}`, `{"choices":[{"message":{"content":"` + strings.Repeat("long-probe-text", 4000) + `"}}]}`} {
		t.Run(raw[:20], func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, raw) }))
			defer down.Close()
			f := setupEngine(t, down.URL, nil)
			version, _ := f.repo.ActiveVersion(context.Background())
			out := f.e.TestInference(httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"public-a"}`)), domain.Chat, domain.VersionID(version))
			meta := <-f.events
			if out.Success || meta.Reason == "" || meta.Diagnostic.EndReason != meta.Reason || meta.Diagnostic.Response == nil {
				t.Fatal(out, meta.Reason, meta.Diagnostic)
			}
			got, e := diagnostic.Decode(*meta.Diagnostic.Response)
			if e != nil || string(got) != raw {
				t.Fatal("late validation lost original response", e)
			}
		})
	}
}
func TestDiagnosticMissingTerminalDoesNotChangeLegacyResponse(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\" \"}}]}\n\n")
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	attempts := make(chan Attempt, 1)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	status, _, meta := f.call(`{"model":"public-a","stream":true}`, nil)
	a := <-attempts
	if status != 200 || meta.Reason != "" || a.Diagnostic.EndReason != "missing_terminal" || a.Diagnostic.Outbound.State != "pending" {
		t.Fatal(status, meta.Reason, a.Diagnostic)
	}
}

type diagnosticBrokenWriter struct{ *httptest.ResponseRecorder }

func (w diagnosticBrokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestDiagnosticNonStreamWriteFailureKeepsSupplierBody(t *testing.T) {
	response := `{"model":"target-a","choices":[{"message":{"content":"answer"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	attempts := make(chan Attempt, 1)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	raw := `{"model":"public-a","messages":[{"role":"user","content":"question"}]}`
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(raw))
	f.e.Chat(diagnosticBrokenWriter{httptest.NewRecorder()}, req, "upstream-a")
	meta := <-f.events
	a := <-attempts
	if meta.Reason != "client_write_failed" || meta.Diagnostic.WriteError == "" || meta.Diagnostic.Outbound.State != "pending" {
		t.Fatal(meta.Reason, meta.Diagnostic)
	}
	if a.Diagnostic.ReceivedBytes != int64(len(response)) || a.Diagnostic.LastReadAt == "" || !a.Diagnostic.UsageSeen || a.Diagnostic.EffectiveEvents != 1 {
		t.Fatal(a.Diagnostic)
	}
	responseRaw, err := diagnostic.Decode(*meta.Diagnostic.Response)
	if err != nil || string(responseRaw) != response {
		t.Fatal("late write failure lost supplier response", err)
	}
	body, e := diagnostic.Decode(meta.Diagnostic.Outbound)
	if e != nil || !strings.Contains(string(body), "question") {
		t.Fatal("actual sent body lost after late write failure", e)
	}
}

func TestDiagnosticLargeErrorResponseKeepsTailAndOriginalModel(t *testing.T) {
	raw := `{"error":{"message":"` + strings.Repeat("中间内容", 20000) + `TAIL-ERROR"},"model":"target-a"}`
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500); io.WriteString(w, raw) }))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	attempts := make(chan Attempt, 1)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	f.call(`{"model":"public-a"}`, nil)
	a := <-attempts
	if a.Diagnostic.Response == nil {
		t.Fatal("response absent")
	}
	got, e := diagnostic.Decode(*a.Diagnostic.Response)
	if e != nil || string(got) != raw {
		t.Fatal("full response mismatch", e)
	}
	p := a.Diagnostic.ResponsePreview
	if p == nil || p.TotalBytes != int64(len(raw)) || !strings.HasSuffix(string(p.Data), `TAIL-ERROR"},"model":"target-a"}`) {
		t.Fatal("tail missing", p)
	}
}
func TestDiagnosticBodyLimitDoesNotLimitAllowedResponse(t *testing.T) {
	raw := `{"error":{"message":"` + strings.Repeat("x", diagnostic.BodyLimit) + `TAIL"}}`
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500); io.WriteString(w, raw) }))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	f.e.config.Limits.ResponseBodyBytes = 16 << 20
	attempts := make(chan Attempt, 1)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	_, _, meta := f.call(`{"model":"public-a"}`, nil)
	a := <-attempts
	if meta.Reason == "response_too_large" || a.Diagnostic.Response == nil || a.Diagnostic.Response.State != "body_limit" || !strings.HasSuffix(string(a.Diagnostic.ResponsePreview.Data), `TAIL"}}`) {
		t.Fatal(meta.Reason, a.Diagnostic)
	}
}

func TestDiagnosticRetryThenWriteFailureKeepsFinalSupplierBody(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			writeQuota(w, walletError)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"answer"}}]}`)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	attempts := make(chan Attempt, 2)
	f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"public-a","messages":[{"role":"user","content":"retry-question"}]}`))
	f.e.Chat(diagnosticBrokenWriter{httptest.NewRecorder()}, req, "upstream-a")
	meta := <-f.events
	if meta.Attempts != 2 || meta.Reason != "client_write_failed" || meta.Diagnostic.Outbound.State != "pending" {
		t.Fatal(meta.Attempts, meta.Reason, meta.Diagnostic)
	}
	first, second := <-attempts, <-attempts
	if first.Diagnostic.Outbound.State != "pending" || second.Diagnostic.Outbound.State != "not_required" {
		t.Fatal(first.Diagnostic, second.Diagnostic)
	}
}
