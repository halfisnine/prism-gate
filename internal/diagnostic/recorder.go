// Package diagnostic records bounded observations without changing relay decisions.
package diagnostic

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

const BodyLimit = 8 << 20
const MaxEvents = 64

var compressors = make(chan struct{}, 2)

type contextKey struct{}
type Recorder struct {
	mu       sync.Mutex
	started  time.Time
	value    domain.Diagnostic
	response *responseCapture
}

func New(id, trace, caller string, attempt int) *Recorder {
	now := time.Now()
	return &Recorder{started: now, value: domain.Diagnostic{RequestID: id, TraceID: ID(trace), CallerRequestID: ID(caller), Attempt: attempt, Layer: "prism_gate", StartedAt: now.UTC().Format(time.RFC3339Nano), Inbound: domain.DiagnosticBody{State: "not_required"}, Outbound: domain.DiagnosticBody{State: "not_required"}}}
}
func ID(s string) string {
	if len(s) > 128 {
		return ""
	}
	for _, c := range s {
		if c != '-' && c != '_' && c != '.' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
			return ""
		}
	}
	return s
}
func With(ctx context.Context, r *Recorder) context.Context {
	return context.WithValue(ctx, contextKey{}, r)
}
func From(ctx context.Context) *Recorder { r, _ := ctx.Value(contextKey{}).(*Recorder); return r }
func (r *Recorder) Event(name, detail string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.event(name, detail)
}
func (r *Recorder) event(name, detail string) {
	if len(detail) > 512 {
		detail = detail[:512]
	}
	e := domain.DiagnosticEvent{Name: name, At: time.Now().UTC().Format(time.RFC3339Nano), ElapsedUS: time.Since(r.started).Microseconds(), Detail: detail}
	if len(r.value.Events) == MaxEvents {
		copy(r.value.Events[32:], r.value.Events[33:])
		r.value.Events = r.value.Events[:MaxEvents-1]
		r.value.DroppedEvents++
	}
	r.value.Events = append(r.value.Events, e)
}
func (r *Recorder) Inspect(raw []byte) {
	if r == nil {
		return
	}
	var obj map[string]json.RawMessage
	if len(raw) > BodyLimit || json.Unmarshal(raw, &obj) != nil {
		return
	}
	p := map[string]any{"body_bytes": len(raw)}
	for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens", "stop", "reasoning_effort", "reasoning", "thinking", "stream", "stream_options", "tool_choice", "response_format"} {
		if b, ok := obj[k]; ok {
			if len(b) <= 4096 {
				var v any
				if json.Unmarshal(b, &v) == nil {
					p[k] = v
				}
			} else {
				p[k] = map[string]any{"bytes": len(b), "truncated": true}
			}
		}
	}
	for _, k := range []string{"messages", "tools", "input"} {
		var a []json.RawMessage
		if json.Unmarshal(obj[k], &a) == nil {
			p[k+"_count"] = len(a)
		}
	}
	r.mu.Lock()
	r.value.Parameters = p
	r.mu.Unlock()
}
func (r *Recorder) Timeouts(t domain.Timeouts) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.value.Timeouts = map[string]int{"connect": t.Connect, "first_response": t.First, "idle": t.Idle, "total": t.Total, "caller_write": 120}
	r.mu.Unlock()
}
func (r *Recorder) Headers(h http.Header) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, k := range []string{"X-Request-ID", "Request-ID", "X-Oneapi-Request-Id"} {
		if v := ID(h.Get(k)); v != "" {
			r.value.ProviderRequestID = v
			break
		}
	}
	r.event("response_headers", "")
}
func (r *Recorder) Trace(req *http.Request) *http.Request {
	if r == nil {
		return req
	}
	trace := &httptrace.ClientTrace{ConnectStart: func(_, _ string) { r.Event("connect_start", "") }, ConnectDone: func(_, _ string, e error) { r.Event("connect_done", errorText(e)) }, TLSHandshakeStart: func() { r.Event("tls_start", "") }, TLSHandshakeDone: func(_ tls.ConnectionState, e error) { r.Event("tls_done", errorText(e)) }, GotConn: func(i httptrace.GotConnInfo) {
		detail := "new"
		if i.Reused {
			detail = "reused"
		}
		r.Event("connection_ready", detail)
	}, WroteRequest: func(i httptrace.WroteRequestInfo) { r.Event("request_sent", errorText(i.Err)) }, GotFirstResponseByte: func() { r.Event("first_response_byte", "") }}
	return req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
}
func errorText(e error) string {
	if e == nil {
		return ""
	}
	return e.Error()
}
func (r *Recorder) Frame(raw, data []byte, heartbeat, terminal bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.value.LastReadAt = time.Now().UTC().Format(time.RFC3339Nano)

	sample := domain.DiagnosticSample{At: r.value.LastReadAt, OriginalBytes: len(raw), CapturedBytes: min(len(raw), 2048), Base64: base64.StdEncoding.EncodeToString(raw[:min(len(raw), 2048)])}
	if len(r.value.Samples) == 8 {
		copy(r.value.Samples[4:], r.value.Samples[5:])
		r.value.Samples = r.value.Samples[:7]
	}
	r.value.Samples = append(r.value.Samples, sample)
	if heartbeat {
		r.value.Heartbeats++
		return
	}
	r.value.ReceivedEvents++
	if r.value.ReceivedEvents == 1 {
		r.event("first_business_event", "")
	}
	r.value.TerminalSeen = r.value.TerminalSeen || terminal
	var obj map[string]any
	if json.Unmarshal(data, &obj) == nil {
		r.value.ContentInspected = true
		if id, ok := obj["id"].(string); ok && ID(id) != "" && r.value.ProviderRequestID == "" {
			r.value.ProviderRequestID = id
		}
		if kind, ok := obj["type"].(string); ok {
			switch kind {
			case "response.completed", "response.failed", "response.incomplete", "message_stop":
				r.value.TerminalSeen = true
			}
		}
		if hasUsage(obj) {
			r.value.UsageSeen = true
		}
		if effective(obj) {
			r.value.EffectiveEvents++
			if r.value.EffectiveEvents == 1 {
				r.event("first_effective_content", "")
			}
		}
	}
	if terminal {
		r.event("protocol_terminal", "")
	}
}

// Only recognized output fields count; role, IDs, usage and whitespace do not.
func hasUsage(obj map[string]any) bool {
	if obj["usage"] != nil || obj["usageMetadata"] != nil {
		return true
	}
	for _, key := range []string{"response", "message"} {
		if child, ok := obj[key].(map[string]any); ok && hasUsage(child) {
			return true
		}
	}
	return false
}
func effective(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			switch k {
			case "content", "text", "thinking", "reasoning_content", "reasoning", "partial_json", "audio", "image", "image_url", "inlineData", "functionCall", "tool_calls", "function_call":
				if meaningful(v) {
					return true
				}
			case "delta":
				if text, ok := v.(string); ok && strings.TrimSpace(text) != "" {
					return true
				}
				if effective(v) {
					return true
				}
			case "choices", "message", "response", "candidates", "parts", "output":
				if effective(v) {
					return true
				}
			}
		}
	case []any:
		for _, v := range x {
			if effective(v) {
				return true
			}
		}
	}
	return false
}
func meaningful(v any) bool {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		for _, v := range x {
			if meaningful(v) {
				return true
			}
		}
	case map[string]any:
		for k, v := range x {
			if k != "type" && k != "index" && k != "role" && meaningful(v) {
				return true
			}
		}
	}
	return false
}
func (r *Recorder) Write(n int, err error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > 0 {
		if r.value.WrittenBytes == 0 {
			r.event("first_write", "")
		}
		r.value.WrittenBytes += int64(n)
		r.value.LastWriteAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if err != nil {
		r.value.WriteError = errorText(err)
		r.event("caller_write_failed", r.value.WriteError)
	}
}
func (r *Recorder) Finish(reason string) domain.Diagnostic {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.value.EndReason = reason
	r.event("finished", reason)
	out := r.value
	out.Events = append([]domain.DiagnosticEvent(nil), out.Events...)
	out.Samples = append([]domain.DiagnosticSample(nil), out.Samples...)
	if reason != "success" && r.response != nil {
		out.Response, out.ResponsePreview, out.ResponseReadComplete = r.response.finish(true)
		r.response = nil
	}

	return out
}
func Compress(raw []byte) domain.DiagnosticBody {
	b := domain.DiagnosticBody{State: "not_available", OriginalBytes: len(raw)}
	if raw == nil {
		return b
	}
	if len(raw) > BodyLimit {
		b.State = "body_limit"
		return b
	}
	select {
	case compressors <- struct{}{}:
		defer func() { <-compressors }()
	default:
		b.State = "compression_busy"
		return b
	}
	h := sha256.Sum256(raw)
	b.SHA256 = hex.EncodeToString(h[:])
	var dst bytes.Buffer
	w, _ := gzip.NewWriterLevel(&dst, gzip.BestSpeed)
	if _, err := w.Write(raw); err != nil {
		b.State = "compression_failed"
		return b
	}
	if w.Close() != nil {
		b.State = "compression_failed"
		return b
	}
	b.Complete = true
	b.State = "pending"
	b.Encoding = "gzip"
	b.Data = dst.Bytes()
	b.CompressedBytes = len(b.Data)
	return b
}
func Decode(b domain.DiagnosticBody) ([]byte, error) {
	if b.Encoding != "gzip" || len(b.Data) > BodyLimit+(64<<10) || b.OriginalBytes < 0 || b.OriginalBytes > BodyLimit {
		return nil, errors.New("invalid diagnostic body metadata")
	}
	r, e := gzip.NewReader(bytes.NewReader(b.Data))
	if e != nil {
		return nil, e
	}
	defer r.Close()
	raw, e := io.ReadAll(io.LimitReader(r, BodyLimit+1))
	if e != nil || len(raw) != b.OriginalBytes {
		return nil, errors.New("diagnostic body size mismatch")
	}
	h := sha256.Sum256(raw)
	if hex.EncodeToString(h[:]) != b.SHA256 {
		return nil, errors.New("diagnostic body checksum mismatch")
	}
	return raw, nil
}

func (r *Recorder) Watch(ctx context.Context, name string) func() {
	if r == nil {
		return func() {}
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { r.Event(name, errorText(context.Cause(ctx))); close(done) })
	return func() {
		if !stop() {
			<-done
		}
	}
}

// Body observes the transport's raw reads, including non-SSE responses, without changing them.
func (r *Recorder) Body(body io.ReadCloser) io.ReadCloser {
	if r == nil {
		return body
	}
	r.mu.Lock()
	if r.response == nil {
		r.response = newResponseCapture()
	}
	r.mu.Unlock()
	return &observedBody{ReadCloser: body, r: r}
}

type observedBody struct {
	io.ReadCloser
	r *Recorder
}

func (b *observedBody) Read(p []byte) (int, error) {
	n, e := b.ReadCloser.Read(p)
	b.r.mu.Lock()
	if b.r.response != nil {
		b.r.response.add(p[:n], e)
	}
	if n > 0 {
		b.r.value.ReceivedBytes += int64(n)
		b.r.value.LastReadAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if e != nil {
		b.r.event("provider_read_end", errorText(e))
	}
	b.r.mu.Unlock()
	return n, e
}
func (b *observedBody) Close() error {
	e := b.ReadCloser.Close()
	b.r.Event("provider_body_closed", errorText(e))
	return e
}

// ObserveJSON is a non-stream response fact, separate from raw transport byte counts.
func (r *Recorder) ObserveJSON(raw []byte) {
	if r == nil {
		return
	}
	r.Frame(nil, raw, false, true)
}

// ObserveWriter tracks calls handed to the inbound connection, not proof of client consumption.
func (r *Recorder) ObserveWriter(w http.ResponseWriter) http.ResponseWriter {
	return &observedWriter{ResponseWriter: w, r: r}
}

type observedWriter struct {
	http.ResponseWriter
	r *Recorder
}

func (w *observedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedWriter) Write(p []byte) (int, error) {
	n, e := w.ResponseWriter.Write(p)
	w.r.Write(n, e)
	return n, e
}
func (w *observedWriter) FlushError() error {
	e := http.NewResponseController(w.ResponseWriter).Flush()
	if e != nil {
		w.r.Write(0, e)
	}
	return e
}
func (w *observedWriter) Flush() { _ = w.FlushError() }

func (r *Recorder) RequestInfo(req *http.Request) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.value.Method = req.Method
	r.value.Path = req.URL.Path
	if len(r.value.Path) > 2048 {
		r.value.Path = r.value.Path[:2048]
	}
	r.value.UserAgent = req.UserAgent()
	if len(r.value.UserAgent) > 512 {
		r.value.UserAgent = r.value.UserAgent[:512]
	}
	r.value.HTTPProtocol = req.Proto
	r.value.DeclaredRequestBytes = req.ContentLength
}
