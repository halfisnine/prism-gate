package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
)

// Removing exactly the two new additions lets legacy tests continue asserting
// byte-exact preservation of all unrelated native fields and SSE metadata.
func withoutRequestID(t *testing.T, raw, id string) string {
	t.Helper()
	suffix, field := "（请求编号："+id+"）", `,"request_id":"`+id+`"`
	if id == "" || strings.Count(raw, suffix) != 1 || strings.Count(raw, field) != 1 {
		t.Fatalf("missing or duplicate gateway ID: id=%q, bytes=%d", id, len(raw))
	}
	return strings.Replace(strings.Replace(raw, suffix, "", 1), field, "", 1)
}

func assertRequestID(t *testing.T, raw, id string) {
	t.Helper()
	if !json.Valid([]byte(raw)) {
		lines := strings.Split(raw, "\n")
		for _, line := range lines {
			if strings.HasPrefix(line, "data:") && strings.Contains(line, "（请求编号："+id+"）") {
				raw = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				break
			}
		}
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &body); err != nil || string(body["request_id"]) != fmt.Sprintf("%q", id) || len(id) != 32 || strings.Count(raw, "（请求编号："+id+"）") != 1 {
		t.Fatalf("error/log correlation failed: id=%q, body=%s, err=%v", id, raw, err)
	}
}

func TestErrorRequestIDAcrossProtocolsAndBoundaries(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		for _, mode := range []string{"native_json", "rule_json", "inbound", "local", "native_precommit", "native_postcommit", "rule_postcommit"} {
			t.Run(fmt.Sprint(p, "/", mode), func(t *testing.T) {
				native := `{"error":{"code":"permission_denied","message":"provider denied"}}`
				prefix := "data: {\"choices\":[]}\n\n"
				if p == domain.Messages {
					native = `{"type":"error","error":{"type":"permission_error","message":"provider denied"}}`
					prefix = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\"}}\n\n"
				} else if p == domain.Gemini {
					native = `{"error":{"code":403,"status":"PERMISSION_DENIED","message":"provider denied"}}`
					prefix = "data: {\"candidates\":[]}\n\n"
				} else if p == domain.Responses {
					native = `{"type":"error","code":"permission_denied","message":"provider denied","sequence_number":4}`
					prefix = "event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":3,\"response\":{\"id\":\"resp_reqid\"}}\n\n"
				}
				var calls atomic.Int32
				handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					if strings.Contains(mode, "commit") {
						w.Header().Set("Content-Type", "text/event-stream")
						if strings.Contains(mode, "postcommit") {
							_, _ = io.WriteString(w, prefix)
						}
						_, _ = io.WriteString(w, "event: error\nid: provider-event\ndata: "+native+"\n\ndata: [DONE]\n\n")
					} else {
						w.WriteHeader(403)
						_, _ = io.WriteString(w, native)
					}
				})
				var f *engineFixture
				if p == domain.Responses {
					f = responsesFixture(t, handler)
				} else {
					down := httptest.NewServer(handler)
					defer down.Close()
					f = protocolEngine(t, down.URL, nil)
				}
				if strings.HasPrefix(mode, "rule_") {
					rules := domain.DefaultErrorRules()
					for i := range rules {
						rules[i].Enabled = false
					}
					rules = append(rules, domain.ErrorRule{ID: "support", Name: "支持定位", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Contains: []string{"provider denied"}}, Response: domain.RuleResponse{Message: "请稍后重试"}})
					f.rules(rules, nil, nil)
				}
				if mode == "local" {
					f.e.initErr = fmt.Errorf("test unavailable state")
				}
				path, request := "/v1/chat/completions", `{"model":"public-a","stream":true}`
				if p == domain.Responses {
					path = "/v1/responses"
				} else if p == domain.Messages {
					path = "/v1/messages"
				} else if p == domain.Gemini {
					path, request = "/v1beta/models/public-a:streamGenerateContent?alt=sse", `{}`
				}
				if mode == "inbound" {
					request = `{"model":`
				}
				status, raw, m := f.native(path, request, http.Header{"X-Request-ID": {"client-supplied-id"}})
				assertRequestID(t, raw, m.RequestID)
				if m.Protocol != p {
					t.Fatal("fixture used wrong protocol", m.Protocol, p)
				}
				if p == domain.Responses && mode == "rule_postcommit" && !strings.Contains(raw, `"sequence_number":4`) {
					t.Fatal("Responses error sequence lost", raw)
				}
				wantStatus, wantCalls := 403, 1
				if strings.Contains(mode, "commit") {
					wantStatus = 200
				}
				if mode == "rule_json" || mode == "local" {
					wantStatus = 503
				}
				if mode == "inbound" {
					wantStatus = 400
				}
				if mode == "local" || mode == "inbound" {
					wantCalls = 0
				}
				if status != wantStatus || int(calls.Load()) != wantCalls || m.Attempts != wantCalls {
					t.Fatal(status, raw, m, calls.Load())
				}
				if strings.Contains(mode, "postcommit") && !strings.HasPrefix(raw, prefix) {
					t.Fatal("successful stream prefix changed", raw)
				}
				if strings.HasPrefix(mode, "native_") && m.Final.Error.Body != native {
					t.Fatal("raw provider evidence changed", m.Final)
				}
				if mode != "inbound" && m.Final.Response.Body != raw {
					// Committed stream snapshots contain only the final event.
					if !strings.Contains(mode, "postcommit") || m.Final.Response.Body != strings.TrimPrefix(raw, prefix) {
						t.Fatal("recorded response differs from client output", m.Final.Response.Body, raw)
					}
				}
				assertKeyEnabled(t, f, 0, true)
				assertKeyEnabled(t, f, 1, true)
				assertReleased(t, f)
			})
		}
	}
}

func TestErrorRequestIDSSEPreservesMetadataAndLineEndings(t *testing.T) {
	const data = `{"error":{"message":"denied"},"request_id":"gateway"}`
	for _, newline := range []string{"\n", "\r\n", "\r"} {
		raw := strings.Join([]string{": keep", "event: error", "id: provider-event", "retry: 1000", `data: {"error":`, `data: {"message":"denied"}}`, "", ""}, newline)
		want := strings.Join([]string{": keep", "event: error", "id: provider-event", "retry: 1000", "data: " + data, "", ""}, newline)
		if got := string(replaceErrorFrameData([]byte(raw), data)); got != want {
			t.Fatal("event metadata changed", got, want)
		}
		multiline := strings.Replace(data, `{"error":`, "{\n\"error\":", 1)
		if got := string(replaceErrorFrameData([]byte(raw), multiline)); got != want {
			t.Fatal("multiline JSON broke SSE framing", got, want)
		}
	}
}

func TestErrorRequestIDStreamDecorationHonorsMemoryBudget(t *testing.T) {
	const prefix = "data: {\"choices\":[]}\n\n"
	native := `{"error":{"message":"` + strings.Repeat("x", 48<<10) + `"}}`
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, prefix+"data: "+native+"\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, func(c *bootstrap.Config) { c.Limits.ParseMemoryBytes = 1 << 20 })
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	assertRequestID(t, raw, m.RequestID)
	if status != 200 || !strings.HasPrefix(raw, prefix) || m.Reason != "parse_budget_exhausted" || m.Attempts != 1 || len(raw) > 4096 {
		t.Fatal(status, len(raw), m)
	}
	assertKeyEnabled(t, f, 0, true)
	assertReleased(t, f)
}
