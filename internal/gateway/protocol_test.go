package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestMessagesGeminiNativeRequestResponseAndStreamingMatrix(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Messages, domain.Gemini} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprint(p, "/", stream), func(t *testing.T) {
				var observedPath, observedQuery, auth, foreign, version, beta, received string
				response := `{"type":"message","content":[{"type":"thinking","thinking":"想"},{"type":"tool_use","input":{"long":1234567890123456789}},{"type":"image","source":{"type":"base64","data":"abc"}}],"usage":{"input_tokens":7,"output_tokens":9,"cache_read_input_tokens":2}}`
				if p == domain.Gemini {
					response = `{"candidates":[{"content":{"parts":[{"thought":true,"text":"想"},{"functionCall":{"args":{"long":1234567890123456789}}},{"inlineData":{"mimeType":"image/png","data":"abc"}}]}}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":9,"cachedContentTokenCount":2}}`
				}
				if stream {
					if p == domain.Messages {
						response = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":7,\"cache_read_input_tokens\":2}}}\n\nevent: vendor\ndata: " + response + "\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":9}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
					} else {
						response = "data: " + response + "\n\n"
					}
				}
				if stream {
					if p == domain.Messages {
						response = strings.ReplaceAll(response, "\n", "\r\n")
					} else {
						response = strings.ReplaceAll(response, "\n", "\r")
					}
				}
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					raw, _ := io.ReadAll(r.Body)
					observedPath, observedQuery, received = r.URL.Path, r.URL.RawQuery, string(raw)
					auth = r.Header.Get("X-Api-Key")
					foreign = r.Header.Get("Authorization") + r.Header.Get("X-Goog-Api-Key")
					if p == domain.Gemini {
						auth = r.Header.Get("X-Goog-Api-Key")
						foreign = r.Header.Get("Authorization") + r.Header.Get("X-Api-Key")
					}
					version, beta = r.Header.Get("Anthropic-Version"), r.Header.Get("Anthropic-Beta")
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
					} else {
						w.Header().Set("Content-Type", "application/json")
					}
					_, _ = io.WriteString(w, response)
				}))
				defer down.Close()
				base := down.URL + "/proxy/v1?base=keep"
				if p == domain.Gemini {
					base = down.URL + "/proxy/v1beta?base=keep"
				}
				f := protocolEngine(t, base, nil)
				path := "/v1/messages?trace=keep&key=upstream-key"
				body := fmt.Sprintf(`{"model":"public-a","stream":%v,"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","data":"abc"}},{"type":"tool_result","content":"ok"}]}],"thinking":{"type":"enabled"},"cache_control":{"type":"ephemeral"},"future":1234567890123456789}`, stream)
				if p == domain.Gemini {
					action := "generateContent"
					if stream {
						action = "streamGenerateContent"
					}
					path = "/v1beta/models/public-a:" + action + "?trace=keep&key=upstream-key"
					if stream {
						path += "&alt=sse"
					}
					body = `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/png","data":"abc"}},{"functionResponse":{"response":{"value":1234567890123456789}}}]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":1024}},"future":1234567890123456789}`
				}
				headers := http.Header{"Authorization": {"Bearer upstream-key"}, "X-Api-Key": {"upstream-key"}, "X-Goog-Api-Key": {"upstream-key"}, "Anthropic-Version": {"2023-06-01"}, "Anthropic-Beta": {"interleaved-thinking-2025-05-14"}}
				status, raw, m := f.native(path, body, headers)
				if status != 200 || raw != response || auth != "downstream-a" || foreign != "" || m.Attempts != 1 || m.Usage.Input == nil || *m.Usage.Input != 7 || *m.Usage.Output != 9 || *m.Usage.CacheRead != 2 {
					t.Fatal(status, raw, auth, foreign, m)
				}
				if !strings.Contains(observedQuery, "trace=keep") || !strings.Contains(observedQuery, "base=keep") || strings.Contains(observedQuery, "key=") {
					t.Fatal(observedQuery)
				}
				if p == domain.Messages {
					if observedPath != "/proxy/v1/messages" || version != "2023-06-01" || beta != "interleaved-thinking-2025-05-14" || received != strings.Replace(body, `"public-a"`, `"`+m.TargetName+`"`, 1) {
						t.Fatal(observedPath, received, version, beta)
					}
				} else {
					action := "generateContent"
					if stream {
						action = "streamGenerateContent"
						if !strings.Contains(observedQuery, "alt=sse") {
							t.Fatal(observedQuery)
						}
					}
					if observedPath != "/proxy/v1beta/models/"+m.TargetName+":"+action || received != body {
						t.Fatal(observedPath, received)
					}
				}
				assertReleased(t, f)
			})
		}
	}
}
func TestMessagesGeminiQuotaOrdinaryAndNestedErrorMatrix(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Messages, domain.Gemini} {
		for _, stream := range []bool{false, true} {
			for _, quota := range []bool{false, true} {
				for _, nested := range []bool{false, true} {
					t.Run(fmt.Sprint(p, stream, quota, nested), func(t *testing.T) {
						var calls atomic.Int32
						down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
							calls.Add(1)
							code, message := "invalid_api_key", "ordinary auth fault"
							if quota {
								code, message = "insufficient_user_quota", "wallet quota insufficient"
							}
							response := fmt.Sprintf(`{"error":{"code":%q,"type":"api_error","message":%q}}`, code, message)
							if nested {
								response = `{"data":` + response + `}`
							}
							if r.Header.Get("X-Api-Key") == "downstream-b" || r.Header.Get("X-Goog-Api-Key") == "downstream-b" {
								response = `{"candidates":[],"type":"message","content":[]}`
							}
							if stream {
								w.Header().Set("Content-Type", "text/event-stream")
								response = "data: " + response + "\n\n"
							}
							_, _ = io.WriteString(w, response)
						}))
						defer down.Close()
						f := protocolEngine(t, down.URL, nil)
						path := "/v1/messages"
						body := fmt.Sprintf(`{"model":"public-a","stream":%v}`, stream)
						if p == domain.Gemini {
							path = "/v1beta/models/public-a:generateContent"
							if stream {
								path = "/v1beta/models/public-a:streamGenerateContent?alt=sse"
							}
							body = `{}`
						}
						_, raw, m := f.native(path, body, nil)
						want := 1
						if quota {
							want = 2
						}
						if m.Attempts != want || int(calls.Load()) != want {
							t.Fatal(raw, m, calls.Load())
						}
						assertKeyEnabled(t, f, 0, !quota)
						assertKeyEnabled(t, f, 1, true)
						if !quota && m.Final == nil {
							t.Fatal("ordinary error did not terminate", m)
						}
						assertReleased(t, f)
					})
				}
			}
		}
	}
}
func TestKnownProviderReferencesRejectButInlineAndToolValuesStayOpaque(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); _, _ = io.WriteString(w, `{"choices":[]}`) }))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	cases := []struct{ path, body string }{
		{"/v1/messages", `{"model":"public-a","messages":[{"content":[{"type":"tool_result","content":[{"source":{"file_id":"remote-file"}}]}]}]}`},
		{"/v1beta/models/public-a:generateContent", `{"cachedContent":null,"cachedContent":"cachedContents/remote"}`},
		{"/v1beta/models/public-a:generateContent", `{"systemInstruction":{"parts":[{"fileData":{"fileUri":"gs://remote/file"}}]}}`},
		{"/v1/chat/completions", `{"model":"public-a","messages":[{"content":[{"type":"file","file":{"file_id":"file-remote"}}]}]}`},
		{"/v1/messages", `{"model":"public-a","messages":[{"content":[{"source":{"file_id":"file-remote"}}]}]}`},
		{"/v1beta/models/public-a:generateContent", `{"cachedContent":"cachedContents/remote"}`},
		{"/v1beta/models/public-a:generateContent", `{"contents":[{"parts":[{"fileData":{"fileUri":"gs://remote/file"}}]}]}`},
		{"/v1beta/models/public-a:streamGenerateContent?alt=json", `{}`},
	}
	for _, c := range cases {
		status, _, m := f.native(c.path, c.body, nil)
		if status != 400 || m.Attempts != 0 {
			t.Fatal(status, m)
		}
	}
	if calls.Load() != 0 {
		t.Fatal(calls.Load())
	}
	assertKeyEnabled(t, f, 0, true)
	status, _, _ := f.native("/v1/messages", `{"model":"public-a","cache_control":{"type":"ephemeral"},"messages":[{"content":[{"type":"tool_use","input":{"file_id":"ordinary-user-value"}},{"type":"image","source":{"type":"base64","data":"abc"}}]}]}`, nil)
	if status != 200 || calls.Load() != 1 {
		t.Fatal(status, calls.Load())
	}
	// Mismatched protocol remains an inbound error with no fallback.
	d, _ := f.repo.Draft(context.Background())
	_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Models[0].Protocols = []domain.Protocol{domain.Chat}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	status, raw, m := f.native("/v1/messages", `{"model":"public-a"}`, nil)
	if status != 400 || m.Attempts != 0 || !strings.Contains(raw, `"type":"error"`) {
		t.Fatal(status, raw, m)
	}
}

func TestMessagesGeminiNativeErrorEnvelopesBeforeAndAfterCommit(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Messages, domain.Gemini} {
		for _, committed := range []bool{false, true} {
			t.Run(fmt.Sprint(p, committed), func(t *testing.T) {
				body := `{"type":"error","error":{"type":"authentication_error","message":"native error $0.12"}}`
				if p == domain.Gemini {
					body = `{"error":{"code":401,"status":"UNAUTHENTICATED","message":"native error $0.12"}}`
				}
				prefix := ""
				event := "data: " + body + "\n\n"
				if p == domain.Messages {
					event = "event: error\n" + event
				}
				if committed {
					if p == domain.Messages {
						prefix = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\"}}\n\n"
					} else {
						prefix = "data: {\"candidates\":[]}\n\n"
					}
				}
				var calls atomic.Int32
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, prefix+event+"data: [DONE]\n\n")
				}))
				defer down.Close()
				f := protocolEngine(t, down.URL, nil)
				path := "/v1/messages"
				request := `{"model":"public-a","stream":true}`
				if p == domain.Gemini {
					path = "/v1beta/models/public-a:streamGenerateContent?alt=sse"
					request = `{}`
				}
				status, raw, m := f.native(path, request, nil)
				if status != 200 || withoutRequestID(t, raw, m.RequestID) != prefix+event || m.Attempts != 1 || calls.Load() != 1 || m.Final == nil {
					t.Fatal(status, raw, m)
				}
				assertKeyEnabled(t, f, 0, true)
				assertReleased(t, f)
			})
		}
	}
}

func TestNativePrimitiveArrayElementsCannotPanicResourceInspection(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"content":[],"candidates":[]}`)
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	for _, item := range []string{"null", "1", "true", "false", "-12.5e2", `"text"`} {
		for _, c := range []struct{ path, body string }{
			{"/v1/messages", `{"model":"public-a","messages":[` + item + `]}`},
			{"/v1/messages", `{"model":"public-a","messages":[{"content":[` + item + `]}]}`},
			{"/v1/messages", `{"model":"public-a","system":[` + item + `]}`},
			{"/v1beta/models/public-a:generateContent", `{"contents":[` + item + `]}`},
			{"/v1beta/models/public-a:generateContent", `{"contents":[{"parts":[` + item + `]}]}`},
		} {
			status, _, m := f.native(c.path, c.body, nil)
			if status != 200 || m.Attempts != 1 {
				t.Fatal(c, status, m)
			}
		}
	}
	if calls.Load() != 30 {
		t.Fatal(calls.Load())
	}
	assertKeyEnabled(t, f, 0, true)
	assertKeyEnabled(t, f, 1, true)
	assertReleased(t, f)
}
func TestHTTPErrorStatusSSEUsesQuotaRetryAndOrdinaryErrorBoundaries(t *testing.T) {
	for _, downStatus := range []int{403, 429} {
		for _, p := range []domain.Protocol{domain.Chat, domain.Messages, domain.Gemini} {
			for _, quota := range []bool{false, true} {
				t.Run(fmt.Sprint(p, quota, downStatus), func(t *testing.T) {
					var calls atomic.Int32
					down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						calls.Add(1)
						w.Header().Set("Content-Type", "text/event-stream")
						key := r.Header.Get("Authorization") + r.Header.Get("X-Api-Key") + r.Header.Get("X-Goog-Api-Key")
						if strings.Contains(key, "downstream-b") {
							_, _ = io.WriteString(w, "data: {\"choices\":[],\"candidates\":[],\"type\":\"message\"}\n\n")
							return
						}
						w.WriteHeader(downStatus)
						code, message := "permission_denied", "not permitted"
						if quota {
							code, message = "insufficient_user_quota", "wallet quota insufficient"
						}
						_, _ = fmt.Fprintf(w, "data: {\"error\":{\"code\":%q,\"message\":%q}}\n\n", code, message)
					}))
					defer down.Close()
					f := protocolEngine(t, down.URL, nil)
					path, body := "/v1/chat/completions", `{"model":"public-a","stream":true}`
					if p == domain.Messages {
						path = "/v1/messages"
					}
					if p == domain.Gemini {
						path = "/v1beta/models/public-a:streamGenerateContent?alt=sse"
						body = `{}`
					}
					status, raw, m := f.native(path, body, nil)
					wantStatus, wantCalls := downStatus, 1
					if quota {
						wantStatus, wantCalls = 200, 2
					}
					if status != wantStatus || m.Attempts != wantCalls || int(calls.Load()) != wantCalls {
						t.Fatal(status, raw, m, calls.Load())
					}
					if quota && strings.Contains(raw, "wallet quota") {
						t.Fatal("failed first attempt leaked", raw)
					}
					assertKeyEnabled(t, f, 0, !quota)
					assertKeyEnabled(t, f, 1, true)
					assertReleased(t, f)
				})
			}
		}
	}
}

func TestHTTPErrorStatusSSEStillHonorsInspectionAndIdleLimits(t *testing.T) {
	for _, status := range []int{403, 429} {
		for _, mode := range []string{"inspection", "idle"} {
			t.Run(fmt.Sprint(status, mode), func(t *testing.T) {
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					w.WriteHeader(status)
					w.(http.Flusher).Flush()
					if mode == "inspection" {
						_, _ = io.WriteString(w, ":"+strings.Repeat("x", 65<<10)+"\n\n")
						return
					}
					<-r.Context().Done()
				}))
				defer down.Close()
				f := protocolEngine(t, down.URL, nil)
				in := f.channelInput()
				first, idle := 3, 1
				in.Timeouts.First = &first
				in.Timeouts.Idle = &idle
				f.changeChannel(in)
				f.publish()
				actual, _, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
				want, reason := 502, "stream_protocol_error"
				if mode == "idle" {
					want, reason = 504, "stream_idle_timeout"
				}
				if actual != want || m.Reason != reason || m.Committed || m.Attempts != 1 {
					t.Fatal(actual, m)
				}
				assertKeyEnabled(t, f, 0, true)
				assertKeyEnabled(t, f, 1, true)
				assertReleased(t, f)
			})
		}
	}
}
