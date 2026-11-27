package gateway

import (
	"context"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"github.com/halfisnine/prism-gate/internal/store"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func responsesFixture(t *testing.T, downstream http.HandlerFunc) *engineFixture {
	t.Helper()
	ds := httptest.NewServer(downstream)
	t.Cleanup(ds.Close)
	f := setupEngine(t, ds.URL, nil)
	ctx := context.Background()
	d, _ := f.repo.Draft(ctx)
	_, err := f.repo.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Channels[0].Protocols = append(c.Channels[0].Protocols, domain.Responses)
		for i := range c.Models {
			c.Models[i].Protocols = append(c.Models[i].Protocols, domain.Responses)
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slot := "upstream-a"
		if r.Header.Get("X-Test-Slot") != "" {
			slot = r.Header.Get("X-Test-Slot")
		}
		f.e.Inference(w, r, slot, domain.Responses)
	}))
	return f
}
func (f *engineFixture) responseCall(raw string, slot string) (int, string, Metadata) {
	f.t.Helper()
	r, _ := http.NewRequest("POST", f.server.URL+"/v1/responses", strings.NewReader(raw))
	r.Header.Set("X-Test-Slot", slot)
	resp, err := f.server.Client().Do(r)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return resp.StatusCode, string(body), <-f.events
}
func TestResponsesPersistsBeforeJSONAndSSEOutput(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var counter atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/responses" {
					t.Error(r.URL.Path)
				}
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), `"tools"`) || !strings.Contains(string(raw), `"reasoning"`) {
					t.Error("request extension lost", string(raw))
				}
				id := fmt.Sprintf("resp_%d", counter.Add(1))
				result := fmt.Sprintf(`{"id":%q,"object":"response","output":[{"type":"function_call","arguments":"{\"x\":1}"}],"reasoning":{"effort":"high"},"usage":{"input_tokens":10,"output_tokens":2,"input_tokens_details":{"cached_tokens":3}},"extensions":[1,null]}`, id)
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":%s}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", result, result)
				} else {
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, result)
				}
			})
			body := fmt.Sprintf(`{"model":"public-a","stream":%t,"tools":[],"reasoning":{"effort":"high"},"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AA"}]}],"unknown":[1,null]}`, stream)
			status, raw, m := f.responseCall(body, "")
			if status != 200 || !strings.Contains(raw, "function_call") || !strings.Contains(raw, "extensions") {
				t.Fatal(status, raw)
			}
			a, err := f.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash("resp_1"), time.Now())
			if err != nil || a.KeyID != m.KeyID || a.TargetID != m.TargetID || a.DownstreamModel != m.TargetName || a.RouteIdentityID == "" {
				t.Fatal(a, m, err)
			}
			if m.Usage.Input == nil || *m.Usage.Input != 10 || m.Usage.CacheRead == nil || *m.Usage.CacheRead != 3 {
				t.Fatal(m.Usage)
			}
			// Interleave another public request; continuation still fixes the first route.
			f.responseCall(strings.Replace(body, "public-a", "public-b", 1), "")
			status, raw, next := f.responseCall(strings.TrimSuffix(body, "}")+`,"previous_response_id":"resp_1"}`, "")
			if status != 200 || next.KeyID != m.KeyID || next.TargetID != m.TargetID || next.Attempts != 1 {
				t.Fatal(status, raw, next, m)
			}
			before := counter.Load()
			status, raw, _ = f.responseCall(`{"model":"public-a","previous_response_id":"resp_1"}`, "upstream-b")
			if status != 404 || !strings.Contains(raw, "conversation_not_found") || counter.Load() != before {
				t.Fatal(status, raw)
			}
			assertReleased(t, f)
		})
	}
}
func TestResponsesRouteChangesRollbackAndRetirement(t *testing.T) {
	var calls atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"id":"resp_%d"}`, calls.Add(1)) })
	_, _, first := f.responseCall(`{"model":"public-a"}`, "")
	originalVersion := first.Version
	mutate := func(fn func(*domain.BusinessConfig)) {
		d, _ := f.repo.Draft(context.Background())
		_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
			fn(c)
			return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		f.publish()
	}
	mutate(func(c *domain.BusinessConfig) {
		c.Models[0].Routes[0].Weight = 4
		v := domain.Money(2000000000)
		c.Prices[0].Input = &v
		c.Channels[0].HeaderSet = map[string]string{"User-Agent": "changed-transport"}
	})
	status, raw, m := f.responseCall(`{"model":"public-a","previous_response_id":"resp_1"}`, "")
	if status != 200 || m.KeyID != first.KeyID || m.TargetID != first.TargetID {
		t.Fatal(status, raw)
	}
	mutate(func(c *domain.BusinessConfig) {
		c.Channels[0].HeaderSet = map[string]string{"OpenAI-Project": "different-account"}
	})
	before := calls.Load()
	status, raw, _ = f.responseCall(`{"model":"public-a","previous_response_id":"resp_1"}`, "")
	if status != 409 || !strings.Contains(raw, "conversation_route_changed") || calls.Load() != before {
		t.Fatal(status, raw)
	}
	d, _ := f.repo.Draft(context.Background())
	active, _ := f.repo.ActiveVersion(context.Background())
	_, err := f.e.snapshots.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: domain.VersionID(active), SourceVersion: originalVersion})
	if err != nil {
		t.Fatal(err)
	}
	status, raw, _ = f.responseCall(`{"model":"public-a","previous_response_id":"resp_1"}`, "")
	if status != 409 || calls.Load() != before {
		t.Fatal("rollback resurrected", status, raw)
	}
	_, _, created := f.responseCall(`{"model":"public-a"}`, "")
	id := fmt.Sprintf("resp_%d", calls.Load())
	d, _ = f.repo.Draft(context.Background())
	if _, err = f.repo.RetireKey(context.Background(), created.KeyID, d.Revision); err != nil {
		t.Fatal(err)
	}
	f.publish()
	before = calls.Load()
	status, raw, _ = f.responseCall(fmt.Sprintf(`{"model":"public-a","previous_response_id":%q}`, id), "")
	if status != 409 || !strings.Contains(raw, "conversation_key_retired") || calls.Load() != before {
		t.Fatal(status, raw)
	}
	if secret, err := f.repo.ResolveSecret(context.Background(), created.KeyID, f.channel); err != nil || secret == "" {
		t.Fatal("retired secret removed", err)
	}
	if _, err := f.repo.ReadState(context.Background(), created.KeyID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.VersionConfig(context.Background(), created.Version); err != nil {
		t.Fatal(err)
	}
}
func TestResponsesContinuationQuotaAndStateMissingNeverSwitch(t *testing.T) {
	for _, mode := range []string{"quota", "missing", "disabled", "deleted_target", "renamed_target", "disabled_target", "base_url", "adapter"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 1 {
					io.WriteString(w, `{"id":"resp_fixed"}`)
					return
				}
				if mode == "quota" {
					w.WriteHeader(429)
					io.WriteString(w, `{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`)
				} else {
					w.WriteHeader(404)
					io.WriteString(w, `{"error":{"code":"response_not_found","message":"no state"}}`)
				}
			})
			_, _, m := f.responseCall(`{"model":"public-a"}`, "")
			if mode == "disabled" {
				state, _ := f.e.states.Read(context.Background(), m.KeyID)
				f.e.states.Change(context.Background(), m.KeyID, state.Revision, false, "manual", false)
			}
			if strings.HasSuffix(mode, "target") || mode == "base_url" || mode == "adapter" {
				d, _ := f.repo.Draft(context.Background())
				f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
					if mode == "base_url" {
						c.Channels[0].BaseURL += "/new-account"
					} else if mode == "adapter" {
						c.Channels[0].Adapter = domain.Compatible
					} else {
						for i := range c.Models[0].Routes {
							if c.Models[0].Routes[i].ID == m.TargetID {
								switch mode {
								case "deleted_target":
									c.Models[0].Routes = append(c.Models[0].Routes[:i], c.Models[0].Routes[i+1:]...)
								case "renamed_target":
									c.Models[0].Routes[i].DownstreamName = "new-name"
								case "disabled_target":
									c.Models[0].Routes[i].Enabled = false
								}
								break
							}
						}
					}
					return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
				})
				f.publish()
			}
			status, raw, next := f.responseCall(`{"model":"public-a","previous_response_id":"resp_fixed"}`, "")
			expected := int32(2)
			if mode != "quota" && mode != "missing" {
				expected = 1
			}
			if calls.Load() != expected || next.Attempts > 1 {
				t.Fatal(mode, status, raw, calls.Load(), next)
			}
			state, _ := f.repo.ReadState(context.Background(), m.KeyID)
			if mode == "quota" && state.Enabled {
				t.Fatal("quota did not disable")
			}
			if mode == "missing" && !state.Enabled {
				t.Fatal("missing state disabled key")
			}
			if mode != "quota" && mode != "missing" && status != 409 {
				t.Fatal(status, raw)
			}
		})
	}
}
func TestResponsesNewQuotaRetryAndStreamCommit(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprint(committed), func(t *testing.T) {
			var calls atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				if n == 1 {
					if committed {
						io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_first\"}}\n\n")
					}
					io.WriteString(w, "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"insufficient_user_quota\",\"message\":\"wallet quota insufficient\"}}}\n\n")
					return
				}
				io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_second\"}}\n\n")
			})
			status, raw, m := f.responseCall(`{"model":"public-a","stream":true}`, "")
			expected := int32(2)
			if committed {
				expected = 1
			}
			if status != 200 || calls.Load() != expected || m.Attempts != int(expected) {
				t.Fatal(status, raw, m, calls.Load())
			}
			state, _ := f.repo.ReadState(context.Background(), f.keys[0])
			if state.Enabled {
				t.Fatal("quota key enabled")
			}
			if committed && strings.Contains(raw, "response.completed") {
				t.Fatal("postcommit replay")
			}
			assertReleased(t, f)
		})
	}
}

type failingAffinityRepo struct {
	*store.SQLite
	fail bool
}

func (r *failingAffinityRepo) SaveResponseAffinity(ctx context.Context, a domain.ResponseAffinity, n int) error {
	if r.fail {
		return fmt.Errorf("injected persistence failure")
	}
	return r.SQLite.SaveResponseAffinity(ctx, a, n)
}
func TestResponsesSaveFailureCapacityAndRestart(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var calls atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				id := fmt.Sprintf("resp_%d", calls.Add(1))
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "event: response.created\ndata: {\"response\":{\"id\":%q}}\n\n", id)
				} else {
					fmt.Fprintf(w, `{"id":%q}`, id)
				}
			})
			f.e.config.Responses.Capacity = 1
			body := fmt.Sprintf(`{"model":"public-a","stream":%t}`, stream)
			status, raw, first := f.responseCall(body, "")
			if status != 200 {
				t.Fatal(status, raw)
			}
			status, raw, _ = f.responseCall(body, "")
			if status != 409 || strings.Contains(raw, "resp_2") || !strings.Contains(raw, "conversation_capacity_exhausted") {
				t.Fatal(status, raw)
			}
			// Replace process objects and reopen both databases; no affinity memory cache.
			f.server.Close()
			f.e.Close()
			f.repo.Close()
			repo, err := store.OpenSQLite(context.Background(), f.e.config.Storage.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { repo.Close() })
			f.repo = repo
			f.e = New(f.e.config, snapshot.New(repo, f.e.config.Limits.SnapshotBytes, 3600), keystate.New(repo), repo)
			f.e.Observe = func(m Metadata) { f.events <- m }
			f.e.config.Responses.Capacity = 10
			f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.e.Inference(w, r, "upstream-a", domain.Responses) }))
			t.Cleanup(func() { f.server.Close(); f.e.Close() })
			status, raw, m := f.responseCall(strings.TrimSuffix(body, "}")+`,"previous_response_id":"resp_1"}`, "")
			if status != 200 || m.KeyID != first.KeyID || m.TargetID != first.TargetID {
				t.Fatal("restart", status, raw, m)
			}
			f.e.repo = &failingAffinityRepo{repo, true}
			status, raw, _ = f.responseCall(body, "")
			if status != 409 || strings.Contains(raw, "resp_4") || !strings.Contains(raw, "conversation_store_unavailable") {
				t.Fatal(status, raw)
			}
			assertReleased(t, f)
		})
	}
}
func TestResponsesReferencesAndExpiredAssociation(t *testing.T) {
	var calls atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, `{"id":"resp_expired"}`) })
	for _, extra := range []string{`"input":[{"role":"user","content":[{"type":"input_file","file_id":"external"}]}]`, `"conversation":"external"`, `"previous_response_id":"one","previous_response_id":"two"`, `"previous_response_id":42`} {
		status, raw, _ := f.responseCall(`{"model":"public-a",`+extra+`}`, "")
		if status != 400 || calls.Load() != 0 {
			t.Fatal(status, raw)
		}
	}
	f.e.config.Responses.Retention = time.Nanosecond
	f.responseCall(`{"model":"public-a"}`, "")
	status, raw, _ := f.responseCall(`{"model":"public-a","previous_response_id":"resp_expired"}`, "")
	if status != 409 || !strings.Contains(raw, "conversation_expired") || calls.Load() != 1 {
		t.Fatal(status, raw)
	}
}

type associationCheckingWriter struct {
	http.ResponseWriter
	repo    *store.SQLite
	checked *atomic.Bool
	t       *testing.T
}

func (w associationCheckingWriter) Write(b []byte) (int, error) {
	if strings.Contains(string(b), "resp_before_output") {
		_, err := w.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash("resp_before_output"), time.Now())
		if err != nil {
			w.t.Error("ID exposed before association commit", err)
		} else {
			w.checked.Store(true)
		}
	}
	return w.ResponseWriter.Write(b)
}
func (w associationCheckingWriter) Flush()                      { w.ResponseWriter.(http.Flusher).Flush() }
func (w associationCheckingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func TestResponsesAssociationAlreadyCommittedAtFirstIDWrite(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_before_output\"}}\n\n")
				} else {
					io.WriteString(w, `{"id":"resp_before_output"}`)
				}
			})
			f.server.Close()
			var checked atomic.Bool
			f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				f.e.Inference(associationCheckingWriter{w, f.repo, &checked, t}, r, "upstream-a", domain.Responses)
			}))
			status, raw, _ := f.responseCall(fmt.Sprintf(`{"model":"public-a","stream":%t}`, stream), "")
			if status != 200 || !checked.Load() {
				t.Fatal(status, raw, checked.Load())
			}
		})
	}
}
func TestResponsesNativeRootErrorAndContinuationSSE(t *testing.T) {
	for _, mode := range []string{"new_json", "new_sse", "continue_precommit", "continue_postcommit"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if strings.HasPrefix(mode, "continue") && n == 1 {
					io.WriteString(w, `{"id":"resp_fixed"}`)
					return
				}
				if mode == "new_json" {
					if n == 1 {
						writeQuota(w, walletError)
					} else {
						io.WriteString(w, `{"id":"resp_success"}`)
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if mode == "continue_postcommit" {
					io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_second\"}}\n\n")
				}
				if n == 1 || strings.HasPrefix(mode, "continue") {
					io.WriteString(w, "event: error\ndata: {\"type\":\"error\",\"code\":\"insufficient_user_quota\",\"message\":\"wallet quota insufficient\",\"sequence_number\":1}\n\n")
				} else {
					io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_success\"}}\n\n")
				}
			})
			raw := `{"model":"public-a","stream":true}`
			if strings.HasPrefix(mode, "continue") {
				f.responseCall(`{"model":"public-a"}`, "")
				raw = `{"model":"public-a","stream":true,"previous_response_id":"resp_fixed"}`
			}
			if mode == "new_json" {
				raw = `{"model":"public-a"}`
			}
			status, body, m := f.responseCall(raw, "")
			want := 2
			if strings.HasPrefix(mode, "continue") {
				want = 1
			}
			if m.Attempts != want || calls.Load() != 2 {
				t.Fatal(status, body, m, calls.Load())
			}
			state, _ := f.repo.ReadState(context.Background(), f.keys[0])
			if state.Enabled {
				t.Fatal("quota did not disable original")
			}
			assertReleased(t, f)
		})
	}
}
func TestResponsesPostcommitNewIDFailureKeepsEarlierAssociation(t *testing.T) {
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":3,\"response\":{\"id\":\"resp_first\"}}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_cannot_save\"}}\n\n")
	})
	f.e.config.Responses.Capacity = 1
	status, body, m := f.responseCall(`{"model":"public-a","stream":true}`, "")
	if status != 200 || !m.Committed || m.Reason != "conversation_capacity_exhausted" || strings.Contains(body, "resp_cannot_save") || !strings.Contains(body, `"type":"error"`) || !strings.Contains(body, `"sequence_number":4`) {
		t.Fatal(status, body, m)
	}
	if _, err := f.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash("resp_first"), time.Now()); err != nil {
		t.Fatal(err)
	}
	assertReleased(t, f)
}

func TestResponsesErrorResponseIDMustAlsoPersistBeforePassthrough(t *testing.T) {
	for _, nested := range []bool{false, true} {
		t.Run(fmt.Sprint(nested), func(t *testing.T) {
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(400)
				if nested {
					io.WriteString(w, `{"response":{"id":"resp_failed","error":{"code":"provider_error","message":"original"}}}`)
				} else {
					io.WriteString(w, `{"id":"resp_failed","error":{"code":"provider_error","message":"original"}}`)
				}
			})
			f.e.repo = &failingAffinityRepo{f.repo, true}
			status, raw, _ := f.responseCall(`{"model":"public-a"}`, "")
			if status != 409 || strings.Contains(raw, "resp_failed") {
				t.Fatal(status, raw)
			}
			f.e.repo = f.repo
			status, raw, _ = f.responseCall(`{"model":"public-a"}`, "")
			if status != 400 || !strings.Contains(raw, "resp_failed") {
				t.Fatal(status, raw)
			}
			if _, err := f.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash("resp_failed"), time.Now()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestResponsesAssociationFailureDoesNotSuppressConfirmedQuotaDisable(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "event: response.failed\ndata: {\"response\":{\"id\":\"resp_quota\",\"error\":{\"code\":\"insufficient_user_quota\",\"message\":\"wallet quota insufficient\"}}}\n\n")
				} else {
					w.WriteHeader(403)
					io.WriteString(w, `{"id":"resp_quota","error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`)
				}
			})
			f.e.repo = &failingAffinityRepo{f.repo, true}
			status, raw, m := f.responseCall(fmt.Sprintf(`{"model":"public-a","stream":%t}`, stream), "")
			if status != 409 || m.Attempts != 1 || strings.Contains(raw, "resp_quota") {
				t.Fatal(status, raw, m)
			}
			state, _ := f.repo.ReadState(context.Background(), f.keys[0])
			if state.Enabled {
				t.Fatal("persistence failure suppressed quota disable")
			}
		})
	}
}

func TestResponsesNativeTerminalEventDoesNotWaitForSocketEOF(t *testing.T) {
	for _, kind := range []string{"response.completed", "response.incomplete", "event-name-only"} {
		t.Run(kind, func(t *testing.T) {
			f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if kind == "event-name-only" {
					io.WriteString(w, "event: response.completed\ndata: {\"response\":{\"id\":\"resp_terminal\"}}\n\n")
				} else {
					fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q,\"response\":{\"id\":\"resp_terminal\",\"status\":\"completed\"}}\n\n", kind, kind)
				}
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			})
			idle := 1
			in := f.channelInput()
			in.Timeouts.Idle = &idle
			f.changeChannel(in)
			f.publish()
			start := time.Now()
			status, raw, m := f.responseCall(`{"model":"public-a","stream":true}`, "")
			if status != 200 || m.Reason != "" || time.Since(start) > 900*time.Millisecond || (kind != "event-name-only" && !strings.Contains(raw, kind)) {
				t.Fatal(status, raw, m, time.Since(start))
			}
			assertReleased(t, f)
		})
	}
}

func TestResponsesRoutingQueryCannotOverrideBoundIdentity(t *testing.T) {
	var calls atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("tenant") != "configured-account" || r.URL.Query().Get("key") != "" {
			t.Error("routing query changed", r.URL.String())
		}
		io.WriteString(w, `{"id":"resp_tenant"}`)
	})
	in := f.channelInput()
	in.BaseURL += "?tenant=configured-account"
	f.changeChannel(in)
	f.publish()
	status, raw, _ := f.responseCall(`{"model":"public-a"}`, "")
	if status != 200 {
		t.Fatal(status, raw)
	}
	for _, body := range []string{`{"model":"public-a"}`, `{"model":"public-a","previous_response_id":"resp_tenant"}`} {
		r, _ := http.NewRequest("POST", f.server.URL+"/v1/responses?tenant=other-account", strings.NewReader(body))
		resp, err := f.server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		<-f.events
		if resp.StatusCode != 400 || !strings.Contains(string(b), "unsupported_request_query") || calls.Load() != 1 {
			t.Fatal(resp.StatusCode, string(b), calls.Load())
		}
	}
	r, _ := http.NewRequest("POST", f.server.URL+"/v1/responses?key=upstream-only", strings.NewReader(`{"model":"public-a","previous_response_id":"resp_tenant"}`))
	resp, err := f.server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	<-f.events
	if resp.StatusCode != 200 || calls.Load() != 2 {
		t.Fatal(resp.StatusCode, calls.Load())
	}
}
func TestResponsesAccountResourcesRejectEscapesButKeepInlineTools(t *testing.T) {
	var calls atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, `{"output":[]}`) })
	blocked := []string{
		`"input":[{"type":"\u0069tem_reference","id":"msg_external"}]`,
		`"input":[{"type":"item_reference","id":"msg_external"}]`,
		`"tools":[{"type":"file_search","vector_store_ids":["vs_external"]}]`,
		`"tools":[{"type":"\u0066ile_search","vector_store_ids":["vs_external"]}]`,
		`"tools":[{"type":"file_search","vector_store_ids":[],"vector_store_ids":["vs_external"]}]`,
		`"tools":[{"type":"code_interpreter","container":"cntr_external"}]`,
		`"tools":[{"type":"code_interpreter","container":{"type":"auto","file_ids":["file_external"]}}]`,
		`"tools":[{"type":"code_interpreter","container":{"id":"cntr_external"}}]`,
		`"prompt":{"id":"pmpt_external","version":"1"}`,
	}
	for _, extra := range blocked {
		status, raw, _ := f.responseCall(`{"model":"public-a",`+extra+`}`, "")
		if status != 400 || !strings.Contains(raw, "unsupported_resource_reference") || calls.Load() != 0 {
			t.Fatal(extra, status, raw, calls.Load())
		}
	}
	for _, extra := range []string{
		`"tools":[{"type":"code_interpreter","container":{"type":"auto","file_ids":[  ]}}]`,
		`"tools":[{"type":"code_interpreter","container":"auto"}]`,
		`"tools":[{"type":"file_search","vector_store_ids":[]}]`,
		`"tools":[{"type":"function","name":"test","parameters":{"file_id":"business","container":"business","vector_store_ids":["business"]}}],"input":[{"type":"function_call_output","call_id":"inline","output":"external"}]`,
	} {
		status, raw, _ := f.responseCall(`{"model":"public-a",`+extra+`}`, "")
		if status != 200 {
			t.Fatal(extra, status, raw)
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}
