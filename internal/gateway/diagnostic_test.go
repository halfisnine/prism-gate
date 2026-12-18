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
	case <-time.After(time.Second):
		t.Fatal("missing attempt")
	}
	select {
	case <-downClosed:
	case <-time.After(time.Second):
		t.Fatal("supplier body not closed")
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
	body, e := diagnostic.Decode(meta.Diagnostic.Outbound)
	if e != nil || !strings.Contains(string(body), "question") {
		t.Fatal("actual sent body lost after late write failure", e)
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
