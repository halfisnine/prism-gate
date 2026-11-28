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
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

type protocolCase struct {
	p                                     domain.Protocol
	path, body, start, end, success, auth string
}

func failoverProtocols() []protocolCase {
	return []protocolCase{
		{domain.Chat, "/v1/chat/completions", `{"model":"public-a","messages":[],"future":123}`, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n", "data: [DONE]\n\n", `{"choices":[{"message":{"content":"ok"}}]}`, "Authorization"},
		{domain.Responses, "/v1/responses", `{"model":"public-a","input":"hello","future":123}`, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_success\"}}\n\n", "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_success\"}}\n\n", `{"id":"resp_success","output":[]}`, "Authorization"},
		{domain.Messages, "/v1/messages", `{"model":"public-a","messages":[],"max_tokens":10,"future":123}`, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_ok\"}}\n\n", "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", `{"type":"message","content":[{"type":"text","text":"ok"}]}`, "X-Api-Key"},
		{domain.Gemini, "/v1beta/models/public-a:generateContent", `{"contents":[],"future":123}`, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]}}]}\n\n", "", `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`, "X-Goog-Api-Key"},
	}
}
func nativeFailover(t *testing.T, ds string, tc protocolCase) *engineFixture {
	f := protocolEngine(t, ds, nil)
	// Add Responses to the all-protocol fixture before creating second channel.
	d, _ := f.repo.Draft(context.Background())
	_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for i := range c.Channels {
			c.Channels[i].Protocols = append(c.Channels[i].Protocols, domain.Responses)
		}
		for i := range c.Models {
			c.Models[i].Protocols = append(c.Models[i].Protocols, domain.Responses)
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	multiChannelFixture(t, f, domain.RoundRobin)
	setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.MaxKeysPerChannel.Max = 1 })
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.e.Inference(w, r, "upstream-a", tc.p) }))
	return f
}
func TestFailoverFourProtocolsJSONAndSSE(t *testing.T) {
	for _, tc := range failoverProtocols() {
		for _, stream := range []bool{false, true} {
			for _, committed := range []bool{false, true} {
				if !stream && committed {
					continue
				}
				t.Run(fmt.Sprintf("%s/stream=%t/committed=%t", tc.p, stream, committed), func(t *testing.T) {
					var n atomic.Int32
					ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						n.Add(1)
						io.Copy(io.Discard, r.Body)
						isA := strings.Contains(r.Header.Get(tc.auth), "downstream")
						if stream {
							w.Header().Set("Content-Type", "text/event-stream")
							if isA {
								if committed {
									io.WriteString(w, tc.start)
									w.(http.Flusher).Flush()
								}
								io.WriteString(w, ": hidden\n\ndata: "+quotaError+"\n\n"+tc.end)
								return
							}
							io.WriteString(w, tc.start+tc.end)
							return
						}
						if isA {
							w.WriteHeader(403)
							io.WriteString(w, quotaError)
							return
						}
						io.WriteString(w, tc.success)
					}))
					defer ds.Close()
					f := nativeFailover(t, ds.URL, tc)
					body, path := tc.body, tc.path
					if stream {
						body = strings.TrimSuffix(body, "}") + `,"stream":true}`
						if tc.p == domain.Gemini {
							path = strings.Replace(path, ":generateContent", ":streamGenerateContent?alt=sse", 1)
						}
					}
					status, raw, m := f.native(path, body, nil)
					want := 2
					if committed {
						want = 1
					}
					if status != 200 || m.Attempts != want || int(n.Load()) != want {
						t.Fatal(status, raw, m, n.Load())
					}
					if committed {
						if !m.Committed || strings.Contains(raw, "[DONE]") || strings.Contains(raw, "response.completed") || strings.Contains(raw, "message_stop") {
							t.Fatal("replayed committed stream", raw, m)
						}
					} else if strings.Contains(raw, "hidden") || strings.Contains(raw, "quota") {
						t.Fatal("leaked intermediate", raw)
					}
					assertKeyEnabled(t, f, 0, false)
					assertKeyEnabled(t, f, 1, true)
					if tc.p == domain.Responses && !committed {
						a, err := f.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash("resp_success"), time.Now())
						if err != nil || a.ChannelID != m.Channel || a.KeyID != m.KeyID {
							t.Fatal(a, err, m)
						}
					}
					assertReleased(t, f)
				})
			}
		}
	}
}
func TestFailoverResponsesContinuationAndPersistenceFailure(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var fail atomic.Bool
			var n atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				i := n.Add(1)
				if fail.Load() {
					w.WriteHeader(403)
					io.WriteString(w, quotaError)
					return
				}
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_fixed_%d\"}}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\"}\n\n", i)
				} else {
					fmt.Fprintf(w, `{"id":"resp_fixed_%d","output":[]}`, i)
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
			status, raw, next := f.responseCall(strings.TrimSuffix(body, "}")+`,"previous_response_id":"resp_fixed_1"}`, "")
			if next.Attempts != 1 || next.Channel != first.Channel || next.KeyID != first.KeyID || n.Load() != 2 || status == 200 {
				t.Fatal(status, raw, next, first)
			}
			// A fresh request with a failing affinity repository cannot silently switch.
			fail.Store(false)
			// Even the optional ambiguous transport trigger cannot bypass local persistence failure.
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = true })
			f.e.repo = &failingAffinityRepo{SQLite: f.repo, fail: true}
			status, raw, next = f.responseCall(body, "")
			if next.Attempts != 1 || strings.Contains(raw, "resp_fixed_3") || n.Load() != 3 || status != 409 {
				t.Fatal(status, raw, next, n.Load())
			}
			assertReleased(t, f)
		})
	}
}
