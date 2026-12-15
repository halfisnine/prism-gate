package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
)

const misplacedJSONError = `{"error":{"message":"No available channel for model gemini-4-hydrogen under group gemini (distributor)","type":"new_api_error","param":"","code":"model_not_found"}}`

// End a real chunked HTTP response without its final chunk. The JSON document
// may be complete even though the transfer framing is incomplete.
func unfinishedErrorResponse(t *testing.T, w http.ResponseWriter, status int, media, body string) {
	t.Helper()
	conn, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	defer conn.Close()
	fmt.Fprintf(rw, "HTTP/1.1 %d %s\r\nContent-Type: %s\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n%x\r\n%s\r\n", status, http.StatusText(status), media, len(body), body)
	if err := rw.Flush(); err != nil {
		t.Error(err)
	}
}

func recoveryRequest(tc protocolCase, stream bool) (string, string) {
	path, body := tc.path, tc.body
	if stream {
		body = strings.TrimSuffix(body, "}") + `,"stream":true}`
		if tc.p == domain.Gemini {
			path = strings.Replace(path, ":generateContent", ":streamGenerateContent?alt=sse", 1)
		}
	}
	return path, body
}

func TestRecoveredJSONErrorFourProtocolsFailover(t *testing.T) {
	for _, tc := range failoverProtocols() {
		for _, stream := range []bool{false, true} {
			for _, wire := range []string{"wrong_sse_type", "json_unexpected_eof", "sse_unexpected_eof"} {
				t.Run(fmt.Sprintf("%s/stream=%t/%s", tc.p, stream, wire), func(t *testing.T) {
					var calls atomic.Int32
					ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						calls.Add(1)
						io.Copy(io.Discard, r.Body)
						if strings.Contains(r.Header.Get(tc.auth), "downstream") {
							media := "text/event-stream"
							if wire == "json_unexpected_eof" {
								media = "application/json"
							}
							if wire != "wrong_sse_type" {
								unfinishedErrorResponse(t, w, 503, media, misplacedJSONError)
							} else {
								w.Header().Set("Content-Type", media)
								w.WriteHeader(503)
								io.WriteString(w, misplacedJSONError)
							}
							return
						}
						if stream {
							w.Header().Set("Content-Type", "text/event-stream")
							io.WriteString(w, tc.start+tc.end)
						} else {
							io.WriteString(w, tc.success)
						}
					}))
					defer ds.Close()
					f := nativeFailover(t, ds.URL, tc)
					attempts := make(chan Attempt, 4)
					f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
					path, body := recoveryRequest(tc, stream)
					status, raw, m := f.native(path, body, nil)
					if status != 200 || m.Attempts != 2 || calls.Load() != 2 || strings.Contains(raw, "model_not_found") || strings.Contains(raw, "No available channel") {
						t.Fatal(status, raw, m, calls.Load())
					}
					a := <-attempts
					if a.Classification.Category != "model_unavailable" || a.Classification.Evidence["error.code"] != "model_not_found" || a.RoutingReason != "model_unavailable" || a.RoutingAction != "next_channel" || string(a.ResponseBody) != misplacedJSONError || a.Committed {
						t.Fatal(a)
					}
					if (wire != "wrong_sse_type" || stream) && !strings.Contains(a.Error, "unexpected EOF") {
						t.Fatal("original read failure missing from attempt", a)
					}
					assertKeyEnabled(t, f, 0, true)
					assertKeyEnabled(t, f, 1, true)
					assertReleased(t, f)
				})
			}
		}
	}
}

func TestRecoveredJSONErrorFinalRulesAndExhaustion(t *testing.T) {
	for _, mode := range []string{"legacy", "model_switch_off", "exhausted", "rules_off"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				unfinishedErrorResponse(t, w, 503, "text/event-stream", misplacedJSONError)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			rules := domain.DefaultErrorRules()
			for i := range rules {
				if rules[i].ID == "routing_exhausted" {
					rules[i].Response.Message = "当前模型暂时不可用，请稍后再次重试~"
				}
				if mode == "rules_off" {
					rules[i].Enabled = false
				}
			}
			f.rules(rules, nil, nil)
			if mode == "exhausted" || mode == "model_switch_off" {
				setFailover(t, f, func(c *domain.BusinessConfig) {
					c.Models[0].RoutingPolicy.Triggers.ModelUnavailable = mode != "model_switch_off"
				})
			}
			attempts := make(chan Attempt, 4)
			f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
			status, raw, m := f.call(`{"model":"public-a","stream":true}`, nil)
			if status != 503 || m.Attempts != 1 || calls.Load() != 1 || m.Final == nil || m.Committed {
				t.Fatal(status, string(raw), m, calls.Load())
			}
			switch mode {
			case "exhausted":
				if m.Final.Response.RuleID != "routing_exhausted" || m.Reason != "routing_exhausted" || !strings.Contains(string(raw), `"code":"model_unavailable"`) || !strings.Contains(string(raw), "请稍后再次重试~") {
					t.Fatal(string(raw), m.Final)
				}
			case "rules_off":
				if withoutRequestID(t, string(raw), m.RequestID) != misplacedJSONError || !m.Final.Response.Passthrough {
					t.Fatal(string(raw), m.Final)
				}
			default:
				if m.Final.Response.RuleID != "model_code" || m.Final.Error.Code != "model_not_found" || m.Final.Error.Body != misplacedJSONError || m.Final.Error.Incomplete {
					t.Fatal(string(raw), m.Final)
				}
			}
			a := <-attempts
			if string(a.ResponseBody) != misplacedJSONError || !strings.Contains(a.Error, "unexpected EOF") {
				t.Fatal("failure evidence was lost", a)
			}
			assertKeyEnabled(t, f, 0, true)
			assertKeyEnabled(t, f, 1, true)
			assertReleased(t, f)
		})
	}
}

func TestJSONErrorRecoveryRejectsUnsafeBodies(t *testing.T) {
	readErr := errors.Join(errResponseRead, io.ErrUnexpectedEOF)
	for _, tc := range []struct {
		name, body, encoding string
		status               int
		err                  error
		committed, truncated bool
	}{
		{name: "partial", body: `{"error":{"code":"model_not_found","message":"missing"}`, status: 503, err: readErr},
		{name: "no_envelope", body: `{"message":"model_not_found"}`, status: 503, err: readErr},
		{name: "empty_error", body: `{"error":{}}`, status: 503, err: readErr},
		{name: "oversized", body: misplacedJSONError + strings.Repeat(" ", adapter.MaxErrorBytes), status: 503, err: readErr},
		{name: "captured_prefix_only", body: misplacedJSONError, status: 503, err: readErr, truncated: true},
		{name: "multiple_documents", body: misplacedJSONError + `{}`, status: 503, err: readErr},
		{name: "invalid_utf8", body: strings.Replace(misplacedJSONError, "distributor", "\xff", 1), status: 503, err: readErr},
		{name: "compressed", body: misplacedJSONError, encoding: "gzip", status: 503, err: readErr},
		{name: "success_status", body: misplacedJSONError, status: 200, err: readErr},
		{name: "committed", body: misplacedJSONError, status: 503, err: readErr, committed: true},
		{name: "timeout", body: misplacedJSONError, status: 503, err: errors.Join(readErr, context.DeadlineExceeded)},
		{name: "canceled", body: misplacedJSONError, status: 503, err: errors.Join(readErr, context.Canceled)},
		{name: "first_timeout", body: misplacedJSONError, status: 503, err: errors.Join(readErr, errFirstResponse)},
		{name: "idle_timeout", body: misplacedJSONError, status: 503, err: errors.Join(readErr, errStreamIdle)},
		{name: "limit", body: misplacedJSONError, status: 503, err: errors.Join(readErr, ErrLimit)},
		{name: "sse_limit", body: misplacedJSONError, status: 503, err: errors.Join(readErr, errSSELimit)},
		{name: "sse_protocol", body: misplacedJSONError, status: 503, err: errors.Join(readErr, errSSEProtocol)},
		{name: "other_read_error", body: misplacedJSONError, status: 503, err: errors.Join(errResponseRead, io.ErrClosedPipe)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &attemptResponse{response: &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Encoding": {tc.encoding}}}, body: &spool{limit: 1 << 20}, sse: true, committed: tc.committed, totalBytes: int64(len(tc.body))}
			if _, err := a.body.Write([]byte(tc.body)); err != nil {
				t.Fatal(err)
			}
			if tc.truncated {
				a.totalBytes++
			}
			if a.recoverJSONError(tc.err, func(status int, raw []byte) adapter.Classification {
				return adapter.Classify(domain.NewAPI, status, raw, nil)
			}) {
				t.Fatal("unsafe response accepted")
			}
			if !a.sse {
				t.Fatal("rejected recovery changed response")
			}
		})
	}
}

func TestRecoveredJSONErrorQuotaRequiresCompleteEvidence(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(fmt.Sprint(complete), func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				if r.Header.Get("Authorization") == "Bearer downstream-a" {
					body := quotaError
					if !complete {
						body = strings.TrimSuffix(body, "}")
					}
					unfinishedErrorResponse(t, w, 403, "application/json", body)
					return
				}
				io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			status, raw, m := f.call(`{"model":"public-a"}`, nil)
			if complete {
				if status != 200 || m.Attempts != 2 || calls.Load() != 2 {
					t.Fatal(status, string(raw), m)
				}
			} else if status != 502 || m.Attempts != 1 || calls.Load() != 1 || m.Reason != "response_read_failed" {
				t.Fatal(status, string(raw), m)
			}
			assertKeyEnabled(t, f, 0, !complete)
			assertKeyEnabled(t, f, 1, true)
			assertReleased(t, f)
		})
	}
}

func TestRecoveredJSONErrorResponsesContinuationKeepsOriginalRoute(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var fail atomic.Bool
			var calls atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				if fail.Load() {
					unfinishedErrorResponse(t, w, 503, "text/event-stream", misplacedJSONError)
					return
				}
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_json_recovery\"}}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\"}\n\n")
				} else {
					io.WriteString(w, `{"id":"resp_json_recovery","output":[]}`)
				}
			})
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, nil)
			body := fmt.Sprintf(`{"model":"public-a","stream":%t}`, stream)
			status, raw, first := f.responseCall(body, "")
			if status != 200 {
				t.Fatal(status, raw)
			}
			fail.Store(true)
			status, raw, next := f.responseCall(strings.TrimSuffix(body, "}")+`,"previous_response_id":"resp_json_recovery"}`, "")
			if status != 503 || next.Attempts != 1 || calls.Load() != 2 || next.Channel != first.Channel || next.KeyID != first.KeyID || next.TargetID != first.TargetID || next.Final == nil || next.Final.Error.Code != "model_not_found" || next.Final.Error.Source != "downstream" {
				t.Fatal(status, raw, next, first)
			}
			assertKeyEnabled(t, f, 0, true)
			assertKeyEnabled(t, f, 1, true)
			assertReleased(t, f)
		})
	}
}
