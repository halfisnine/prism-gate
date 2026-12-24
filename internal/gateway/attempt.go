package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"time"
	"unicode/utf8"
)

const snapshotBodyLimit = 64 << 10

// Attempt transfers bounded raw failure evidence to the observer. Successful
// attempts carry metadata only. The future log writer owns its queue/retention.
type Attempt struct {
	QuotaProtection *bool
	QuotaAction     string
	Metadata
	StartedAt                                                                     time.Time
	RequestBytes, DownstreamBytes, ResponseBytes                                  int64
	RequestHeaderBytes, DownstreamHeaderBytes, ResponseHeaderBytes                int64
	Classification                                                                adapter.Classification
	Duration                                                                      time.Duration
	Error                                                                         string
	RequestHeaders, DownstreamHeaders, ResponseHeaders                            http.Header
	RequestHeadersTruncated, DownstreamHeadersTruncated, ResponseHeadersTruncated bool
	RequestBody, DownstreamBody, ResponseBody                                     []byte
	RequestTruncated, DownstreamTruncated, ResponseTruncated                      bool
}

func boundedCopy(raw []byte) ([]byte, bool) {
	n := len(raw)
	if n > snapshotBodyLimit {
		n = snapshotBodyLimit
	}
	return append([]byte(nil), raw[:n]...), n < len(raw)
}
func boundedHeaders(h http.Header) (http.Header, bool) {
	out := http.Header{}
	n := 0
	for k, vs := range h {
		for _, v := range vs {
			if n+len(k)+len(v) > 32<<10 {
				return out, true
			}
			out.Add(k, v)
			n += len(k) + len(v)
		}
	}
	return out, false
}
func (s *spool) prefix(limit int64) ([]byte, error) {
	r, err := s.reader()
	if err != nil {
		return nil, err
	}
	n := s.size
	if n > limit {
		n = limit
	}
	out := make([]byte, n)
	_, err = io.ReadFull(r, out)
	return out, err
}

type attemptResponse struct {
	responseSequence          int64
	releaseStream             func()
	sse, committed            bool
	totalBytes, upstreamBytes int64
	classification            adapter.Classification
	errorData, errorFrame     []byte
	usage                     domain.LogUsage
	firstByte                 time.Duration
	response                  *http.Response
	body                      *spool
}

var errResponseRead = errors.New("response_read_failed")

// A peer may send a complete JSON error with an SSE content type, or close
// before the HTTP framing ends. Only bounded, structured non-success errors
// received before any upstream output can replace this specific EOF failure.
// The caller keeps readErr separately for the immutable attempt snapshot.
func (a *attemptResponse) recoverJSONError(readErr error, classify func(int, []byte) adapter.Classification) bool {
	if a == nil || a.response == nil || a.body == nil || a.committed ||
		a.response.StatusCode < 400 || a.response.StatusCode > 599 ||
		!errors.Is(readErr, errResponseRead) || !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return false
	}
	for _, stop := range []error{context.Canceled, context.DeadlineExceeded, errFirstResponse, errStreamIdle, ErrLimit, errSSELimit, errSSEProtocol} {
		if errors.Is(readErr, stop) {
			return false
		}
	}
	encoding := a.response.Header.Get("Content-Encoding")
	if encoding != "" && encoding != "identity" || a.body.size > adapter.MaxErrorBytes || a.sse && a.totalBytes != a.body.size {
		return false
	}
	raw, err := a.body.bytes()
	if err != nil || !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	c := classify(a.response.StatusCode, raw)
	for _, path := range []string{"error", "response.error", "data.error", "event"} {
		if c.Evidence[path+".code"] != "" || c.Evidence[path+".type"] != "" || c.Evidence[path+".message"] != "" {
			// No SSE event was committed. Continue through the ordinary JSON
			// classification, routing and final-error pipeline with original bytes.
			a.sse = false
			return true
		}
	}
	return false
}

func resultReason(err error) string {
	if errors.Is(err, errFirstResponse) {
		return "first_response_timeout"
	}
	if errors.Is(err, errStreamIdle) {
		return "stream_idle_timeout"
	}
	if errors.Is(err, errSSELimit) || errors.Is(err, errSSEProtocol) {
		return "stream_protocol_error"
	}
	if errors.Is(err, ErrLimit) {
		return "response_too_large"
	}
	if errors.Is(err, errResponseRead) {
		return "response_read_failed"
	}
	return "downstream_unavailable"
}
func (e *Engine) call(ctx context.Context, destination string, headers http.Header, body []byte, t domain.Timeouts) (*attemptResponse, error) {
	started := time.Now()
	attemptCtx, cancel := context.WithCancelCause(context.WithValue(ctx, dialTimeoutKey{}, time.Duration(t.Connect)*time.Second))
	defer cancel(nil)
	stopDiagnostic := diagnostic.From(ctx).Watch(attemptCtx, "attempt_context_done")
	defer stopDiagnostic()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, destination, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil // Non-idempotent POST: no automatic Transport replay.
	req.Header = headers
	first := time.AfterFunc(time.Duration(t.First)*time.Second, func() { diagnostic.From(ctx).Event("first_response_timeout", ""); cancel(errFirstResponse) })
	defer first.Stop()
	response, err := e.dispatch(req)
	if err != nil {
		return nil, errors.Join(err, context.Cause(attemptCtx))
	}
	response.Body = diagnostic.From(ctx).Body(response.Body)
	defer response.Body.Close()
	diagnostic.From(ctx).Headers(response.Header)
	result := &attemptResponse{response: response, body: &spool{disk: &e.disk, dir: e.dir, limit: e.config.Limits.ResponseBodyBytes}}
	var b [1]byte
	n, readErr := response.Body.Read(b[:])
	first.Stop()
	if n > 0 {
		result.firstByte = time.Since(started)
		_, err = result.body.Write(b[:n])
	}
	if err == nil && readErr != nil && readErr != io.EOF {
		err = readErr
	}
	if err == nil && readErr != io.EOF {
		_, err = io.CopyBuffer(result.body, response.Body, make([]byte, 32<<10))
	}
	if err != nil {
		if !errors.Is(err, ErrLimit) {
			err = errors.Join(errResponseRead, err, context.Cause(attemptCtx))
		}
		return result, err
	}
	if probe, e := result.body.prefix(snapshotBodyLimit); e == nil {
		diagnostic.From(ctx).ObserveJSON(probe)
	}
	return result, nil
}

func (a *attemptResponse) close() {
	a.body.close()
	if a.releaseStream != nil {
		a.releaseStream()
		a.releaseStream = nil
	}
}
