package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func priorityFixture(t *testing.T, f *engineFixture, statuses *[]int, change func(*domain.BusinessConfig)) {
	t.Helper()
	setFailover(t, f, func(c *domain.BusinessConfig) {
		m := &c.Models[0]
		b := m.Bindings()[0].Clone()
		b.RoutingStrategy = domain.Priority
		b.TargetFailoverStatuses = statuses
		b.Routes = append(b.Routes, domain.TargetRoute{ID: "target_third", DownstreamName: "target-c", Enabled: true, Weight: 1})
		m.ChannelBindings = []domain.ModelChannel{b}
		m.ChannelID = ""
		m.Routes = nil
		m.RoutingStrategy = ""
		m.ChannelStrategy = domain.RoundRobin
		m.RoutingPolicy.MaxKeysPerChannel.Max = 1
		if change != nil {
			change(c)
		}
	})
}
func TestPriorityTargetsRawStatusOrderAndKeyReuse(t *testing.T) {
	empty := []int{}
	custom := []int{418}
	for _, tc := range []struct {
		name     string
		status   int
		statuses *[]int
		want     []string
	}{
		{"rate", 429, nil, []string{"target-a", "target-b", "target-c"}},
		{"internal", 500, nil, []string{"target-a", "target-b", "target-c"}},
		{"gateway", 502, nil, []string{"target-a", "target-b", "target-c"}},
		{"unavailable", 503, nil, []string{"target-a", "target-b", "target-c"}},
		{"timeout_response", 504, nil, []string{"target-a", "target-b", "target-c"}},
		{"custom", 418, &custom, []string{"target-a", "target-b", "target-c"}},
		{"empty", 500, &empty, []string{"target-a"}},
		{"not_listed", 418, nil, []string{"target-a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, auths := []string{}, []string{}
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Model string }
				json.NewDecoder(r.Body).Decode(&body)
				calls = append(calls, body.Model)
				auths = append(auths, r.Header.Get("Authorization"))
				if body.Model != "target-c" {
					w.WriteHeader(tc.status)
					io.WriteString(w, `{"error":{"message":"failed"}}`)
					return
				}
				io.WriteString(w, `{"model":"target-c","choices":[{"message":{"content":"target-c","tool_calls":[{"function":{"arguments":"target-c"}}]}}]}`)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			priorityFixture(t, f, tc.statuses, nil)
			attempts := []Attempt{}
			f.e.ObserveAttempt = func(a Attempt) { attempts = append(attempts, a) }
			status, body, m := f.call(`{"model":"public-a"}`, nil)
			if !reflect.DeepEqual(calls, tc.want) || m.Attempts != len(tc.want) || m.ChannelsTried != 1 {
				t.Fatal(status, calls, m)
			}
			for _, auth := range auths {
				if auth != auths[0] {
					t.Fatal("status switch changed Key")
				}
			}
			for _, id := range f.keys {
				state, e := f.e.states.Read(context.Background(), id)
				if e != nil || !state.Enabled {
					t.Fatal("status disabled Key", state, e)
				}
			}
			if len(tc.want) > 1 {
				if status != 200 || !strings.Contains(string(body), `"model":"public-a"`) || !strings.Contains(string(body), `"content":"target-c"`) || attempts[0].RoutingAction != "next_target" {
					t.Fatal(status, string(body), attempts)
				}
				// A fresh request starts at the preferred target, regardless of Key RR.
				calls = nil
				_, _, _ = f.call(`{"model":"public-a"}`, nil)
				if !reflect.DeepEqual(calls, tc.want) {
					t.Fatal("did not restart priority", calls)
				}
			}
			assertReleased(t, f)
		})
	}
}
func TestPriorityQuotaStaysOnTargetAndNeverReturnsToDisabledKey(t *testing.T) {
	calls := []string{}
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Model string }
		json.NewDecoder(r.Body).Decode(&b)
		auth := r.Header.Get("Authorization")
		calls = append(calls, b.Model+"/"+auth)
		if strings.HasSuffix(auth, "downstream-a") {
			w.WriteHeader(403)
			io.WriteString(w, quotaError)
			return
		}
		if b.Model == "target-a" {
			w.WriteHeader(429)
			return
		}
		io.WriteString(w, `{"model":"target-b","ok":true}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	quotaStatuses := []int{403, 429, 500, 502, 503, 504}
	priorityFixture(t, f, &quotaStatuses, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.MaxKeysPerChannel.Max = 2 })
	attempts := []Attempt{}
	f.e.ObserveAttempt = func(a Attempt) { attempts = append(attempts, a) }
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 200 || m.Attempts != 3 || len(calls) != 3 || calls[0] != "target-a/Bearer downstream-a" || calls[1] != "target-a/Bearer downstream-b" || calls[2] != "target-b/Bearer downstream-b" {
		t.Fatal(status, calls, m)
	}
	if attempts[0].RoutingAction != "next_key" || attempts[1].RoutingAction != "next_target" {
		t.Fatal(attempts)
	}
	state, _ := f.e.states.Read(context.Background(), f.keys[0])
	if state.Enabled {
		t.Fatal("quota key remained enabled")
	}
	assertReleased(t, f)
}
func TestPriorityBudgetDisabledTargetsAndCrossChannel(t *testing.T) {
	for _, budget := range []int{1, 2, 6} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			calls := []string{}
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b struct{ Model string }
				json.NewDecoder(r.Body).Decode(&b)
				calls = append(calls, b.Model)
				w.WriteHeader(429)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			priorityFixture(t, f, nil, func(c *domain.BusinessConfig) {
				m := &c.Models[0]
				m.RoutingPolicy.MaxCalls.Max = budget
				m.ChannelBindings[0].Routes[1].Enabled = false
				m.ChannelBindings = append(m.ChannelBindings, domain.ModelChannel{ID: "assoc_backup", ChannelID: c.Channels[1].ID, Enabled: true, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{ID: "target_backup", DownstreamName: "backup", Enabled: true, Weight: 1}}})
			})
			status, _, m := f.call(`{"model":"public-a"}`, nil)
			want := []string{"target-a", "target-c", "backup"}
			if budget < len(want) {
				want = want[:budget]
			}
			if status != 503 || !reflect.DeepEqual(calls, want) || m.Attempts != len(want) {
				t.Fatal(status, calls, m)
			}
			assertReleased(t, f)
		})
	}
}
func TestPriorityFourProtocolStreamingAliasAndCommitBoundary(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		for _, failAfterCommit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", p, failAfterCommit), func(t *testing.T) {
				calls := 0
				ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					raw, _ := io.ReadAll(r.Body)
					if !json.Valid(raw) || strings.Contains(string(raw), `"max_tokens"`) || strings.Contains(string(raw), `"maxOutputTokens"`) {
						t.Error("request limits not removed", string(raw))
					}
					target := ""
					var b struct{ Model string }
					json.Unmarshal(raw, &b)
					target = b.Model
					if p == domain.Gemini {
						target = r.URL.Path
					}
					if strings.Contains(target, "target-a") && !failAfterCommit {
						w.WriteHeader(500)
						io.WriteString(w, `{"error":{"message":"bad"}}`)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					data := `{"model":"private","choices":[{"delta":{"content":"private"}}]}`
					switch p {
					case domain.Responses:
						data = `{"type":"response.created","response":{"id":"resp_priority","model":"private","output":[]}}`
					case domain.Messages:
						data = `{"type":"message_start","message":{"id":"msg_priority","model":"private","content":[]}}`
					case domain.Gemini:
						data = `{"modelVersion":"private","candidates":[{"content":{"parts":[{"text":"private"}]}}]}`
					}
					io.WriteString(w, "id: keep\ndata: "+data+"\n\n")
					w.(http.Flusher).Flush()
					if failAfterCommit {
						io.WriteString(w, "event: error\ndata: {\"error\":{\"type\":\"overloaded_error\",\"message\":\"late\"}}\n\n")
						return
					}
					if p == domain.Chat {
						io.WriteString(w, "data: [DONE]\n\n")
					}
				}))
				defer ds.Close()
				f := protocolEngine(t, ds.URL, nil)
				priorityFixture(t, f, nil, func(c *domain.BusinessConfig) {
					if p == domain.Responses {
						c.Channels[0].Protocols = append(c.Channels[0].Protocols, p)
						c.Models[0].Protocols = append(c.Models[0].Protocols, p)
					}
					c.Models[0].ChannelBindings[0].RemoveOutputTokenLimit = true
				})
				path := "/v1/chat/completions"
				body := `{"model":"public-a","stream":true,"max_tokens":10,"generationConfig":{"maxOutputTokens":4},"future":1234567890123456789}`
				if p == domain.Gemini {
					path = "/v1beta/models/public-a:streamGenerateContent"
				}
				rr := httptest.NewRecorder()
				req := httptest.NewRequest("POST", path, strings.NewReader(body))
				f.e.Inference(rr, req, "upstream-a", p)
				m := <-f.events
				want := 2
				if failAfterCommit {
					want = 1
				}
				field := `"model":"public-a"`
				if p == domain.Gemini {
					field = `"modelVersion":"public-a"`
				}
				if rr.Code != 200 || calls != want || !strings.Contains(rr.Body.String(), field) || !strings.Contains(rr.Body.String(), "id: keep") || !m.Committed {
					t.Fatal(rr.Code, calls, rr.Body.String(), m)
				}
				if m.TargetName == "public-a" {
					t.Fatal("actual target lost")
				}
				assertReleased(t, f)
			})
		}
	}
}

func TestPriorityFourProtocolJSONParametersAndResponsesAffinity(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		t.Run(string(p), func(t *testing.T) {
			calls := []string{}
			failPinned := false
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var b map[string]json.RawMessage
				json.Unmarshal(raw, &b)
				var target string
				json.Unmarshal(b["model"], &target)
				if p == domain.Gemini {
					target = r.URL.Path
				}
				calls = append(calls, target)
				if b["max_tokens"] != nil || b["max_completion_tokens"] != nil || strings.Contains(string(b["generationConfig"]), "maxOutputTokens") || string(b["future"]) != "1234567890123456789" {
					t.Error(string(raw))
				}
				if strings.Contains(target, "target-a") || failPinned {
					w.WriteHeader(500)
					io.WriteString(w, `{"error":{"message":"failed"}}`)
					return
				}
				data := `{"model":"private","text":"private"}`
				if p == domain.Responses {
					data = `{"id":"resp_priority_json","model":"private","output":[]}`
				}
				if p == domain.Gemini {
					data = `{"modelVersion":"private","candidates":[]}`
				}
				io.WriteString(w, data)
			}))
			defer ds.Close()
			f := protocolEngine(t, ds.URL, nil)
			priorityFixture(t, f, nil, func(c *domain.BusinessConfig) {
				if p == domain.Responses {
					c.Channels[0].Protocols = append(c.Channels[0].Protocols, p)
					c.Models[0].Protocols = append(c.Models[0].Protocols, p)
				}
				c.Models[0].ChannelBindings[0].RemoveOutputTokenLimit = true
			})
			path := "/v1/chat/completions"
			if p == domain.Gemini {
				path = "/v1beta/models/public-a:generateContent"
			}
			call := func(previous string) *httptest.ResponseRecorder {
				extra := ""
				if previous != "" {
					extra = `,"previous_response_id":"` + previous + `"`
				}
				req := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"public-a","max_tokens":10,"max_completion_tokens":20,"generationConfig":{"maxOutputTokens":30,"temperature":0.5},"future":1234567890123456789`+extra+`}`))
				rr := httptest.NewRecorder()
				f.e.Inference(rr, req, "upstream-a", p)
				return rr
			}
			rr := call("")
			m := <-f.events
			field := `"model":"public-a"`
			if p == domain.Gemini {
				field = `"modelVersion":"public-a"`
			}
			if rr.Code != 200 || len(calls) != 2 || !strings.Contains(rr.Body.String(), field) || m.TargetName != "target-b" {
				t.Fatal(rr.Code, calls, rr.Body.String(), m)
			}
			if p == domain.Responses {
				failPinned = true
				rr = call("resp_priority_json")
				m = <-f.events
				if rr.Code != 500 || len(calls) != 3 || calls[2] != "target-b" || m.Attempts != 1 {
					t.Fatal("affinity switched", rr.Code, calls, m)
				}
			}
			assertReleased(t, f)
		})
	}
}
func TestPriorityRequestParametersAreAssociationScoped(t *testing.T) {
	received := []string{}
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received = append(received, string(b))
		io.WriteString(w, `{"ok":true}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	priorityFixture(t, f, nil, func(c *domain.BusinessConfig) { c.Models[0].ChannelBindings[0].RemoveOutputTokenLimit = true })
	for _, name := range []string{"public-a", "public-b"} {
		f.call(`{"model":"`+name+`","max_tokens":200}`, nil)
	}
	if len(received) != 2 || strings.Contains(received[0], "max_tokens") || !strings.Contains(received[1], `"max_tokens":200`) {
		t.Fatal(received)
	}
	assertReleased(t, f)
}
func TestPublicResponseModelAliasWithExplicitGzip(t *testing.T) {
	random := make([]byte, 160<<10)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range random {
		random[i] = byte(rng.Uint32())
	}
	content := base64.StdEncoding.EncodeToString(random)
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	io.WriteString(gz, `{"model":"private","choices":[{"message":{"content":"`+content+`"}}]}`)
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if compressed.Len() <= memoryThreshold {
		t.Fatal("fixture did not spill")
	}
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "application/json")
		w.Write(compressed.Bytes())
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	in := f.channelInput()
	headers := map[string]string{"Accept-Encoding": "gzip"}
	in.HeaderSet = &headers
	f.changeChannel(in)
	f.publish()
	status, raw, _ := f.call(`{"model":"public-a"}`, nil)
	want := `{"model":"public-a","choices":[{"message":{"content":"` + content + `"}}]}`
	if status != 200 || string(raw) != want {
		t.Fatal(status, "response differs", len(raw), len(want))
	}
	assertReleased(t, f)
}

func TestPriorityTransportFailureDoesNotAdvanceTarget(t *testing.T) {
	var calls atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	priorityFixture(t, f, nil, nil)
	_, _, m := f.call(`{"model":"public-a"}`, nil)
	if calls.Load() != 1 || m.Attempts != 1 {
		t.Fatal(calls.Load(), m)
	}
	assertReleased(t, f)
}

func TestPriorityTargetsShareOriginalDeadline(t *testing.T) {
	var calls atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			time.Sleep(600 * time.Millisecond)
			w.WriteHeader(500)
			return
		}
		<-r.Context().Done()
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	priorityFixture(t, f, nil, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.TotalSeconds = 1 })
	start := time.Now()
	_, _, m := f.call(`{"model":"public-a"}`, nil)
	if calls.Load() != 2 || m.Attempts != 2 || m.Reason != "total_timeout" || time.Since(start) > 1400*time.Millisecond {
		t.Fatal(m, calls.Load(), time.Since(start))
	}
	assertReleased(t, f)
}
