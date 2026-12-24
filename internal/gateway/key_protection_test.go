package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestKeyProtectionQuotaStillRetriesWithinBudget(t *testing.T) {
	for _, protect := range []bool{false, true} {
		for _, one := range []bool{false, true} {
			t.Run(strings.Join([]string{map[bool]string{false: "normal", true: "protected"}[protect], map[bool]string{false: "two", true: "one"}[one]}, "-"), func(t *testing.T) {
				var calls atomic.Int32
				down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); writeQuota(w, walletError) }))
				defer down.Close()
				f := setupEngine(t, down.URL, nil)
				ctx := context.Background()
				for _, id := range f.keys {
					if protect {
						state, _ := f.e.states.Read(ctx, id)
						if _, e := f.e.states.SetProtection(ctx, id, state.Revision, true); e != nil {
							t.Fatal(e)
						}
					}
				}
				if one {
					state, _ := f.e.states.Read(ctx, f.keys[1])
					f.e.states.Change(ctx, f.keys[1], state.Revision, false, "manual", false)
				}
				attempts := make(chan Attempt, 4)
				f.e.ObserveAttempt = func(a Attempt) { attempts <- a }
				expected := 2
				if one {
					expected = 1
				}
				status, _, m := f.call(`{"model":"public-a"}`, nil)
				if status != 403 || m.Reason != "quota_insufficient" || m.Attempts != expected || int(calls.Load()) != expected {
					t.Fatal(status, m.Reason, m.Attempts, calls.Load())
				}
				for i := 0; i < expected; i++ {
					a := <-attempts
					if a.Classification.Category != "quota_insufficient" || a.QuotaProtection == nil || *a.QuotaProtection != protect || a.QuotaAction != map[bool]string{false: "disabled", true: "protected_skip"}[protect] {
						t.Fatal(a.QuotaAction, a.QuotaProtection)
					}
					state, _ := f.repo.ReadState(ctx, a.KeyID)
					if state.Enabled != protect {
						t.Fatal(state)
					}
				}
				if protect {
					_, _, m = f.call(`{"model":"public-a"}`, nil)
					if m.Attempts != expected {
						t.Fatal("protection lost or request repeated keys", m)
					}
				}
			})
		}
	}
}
func TestKeyProtectionQuotaThenSuccess(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			writeQuota(w, walletError)
		} else {
			io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
		}
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	for _, id := range f.keys {
		state, _ := f.e.states.Read(context.Background(), id)
		f.e.states.SetProtection(context.Background(), id, state.Revision, true)
	}
	status, body, m := f.call(`{"model":"public-a"}`, nil)
	if status != 200 || !strings.Contains(string(body), "ok") || m.Attempts != 2 {
		t.Fatal(status, m)
	}
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if !state.Enabled {
			t.Fatal(state)
		}
	}
}

func TestKeyProtectionAfterBusinessSSEDoesNotReplay(t *testing.T) {
	var calls atomic.Int32
	start := "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, start)
		w.(http.Flusher).Flush()
		io.WriteString(w, "data: {\"error\":{\"code\":\"insufficient_user_quota\",\"message\":\"wallet quota insufficient\"}}\n\ndata: [DONE]\n\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	for _, id := range f.keys {
		state, _ := f.e.states.Read(context.Background(), id)
		f.e.states.SetProtection(context.Background(), id, state.Revision, true)
	}
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || !strings.HasPrefix(raw, start) || strings.Contains(raw, "[DONE]") || calls.Load() != 1 || m.Attempts != 1 {
		t.Fatal(status, raw, m)
	}
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if !state.Enabled {
			t.Fatal(state)
		}
	}
}

func TestKeyProtectionDoesNotMoveResponsesContinuation(t *testing.T) {
	var calls atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			io.WriteString(w, `{"id":"resp_protected","object":"response","output":[]}`)
		} else {
			writeQuota(w, walletError)
		}
	})
	_, _, first := f.responseCall(`{"model":"public-a"}`, "")
	state, _ := f.e.states.Read(context.Background(), first.KeyID)
	if _, e := f.e.states.SetProtection(context.Background(), first.KeyID, state.Revision, true); e != nil {
		t.Fatal(e)
	}
	status, _, last := f.responseCall(`{"model":"public-a","previous_response_id":"resp_protected"}`, "")
	if status != 403 || last.Attempts != 1 || last.KeyID != first.KeyID || calls.Load() != 2 {
		t.Fatal(status, last, calls.Load())
	}
	state, _ = f.repo.ReadState(context.Background(), first.KeyID)
	if !state.Enabled {
		t.Fatal(state)
	}
}

// The transaction guard, rather than a pinned routing snapshot, owns protection.
func TestKeyProtectionSavedDuringInflightQuota(t *testing.T) {
	arrived, release := make(chan struct{}), make(chan struct{})
	var n atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			close(arrived)
			<-release
			writeQuota(w, walletError)
		} else {
			io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
		}
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, _ := http.NewRequest("POST", f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"public-a"}`))
		resp, e := f.server.Client().Do(req)
		if e == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	<-arrived
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if _, e := f.e.states.SetProtection(context.Background(), id, state.Revision, true); e != nil {
			t.Fatal(e)
		}
	}
	close(release)
	<-done
	meta := <-f.events
	if meta.Reason != "" || meta.Attempts != 2 {
		t.Fatal(meta)
	}
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if !state.Enabled || !state.PreventAutoDisable {
			t.Fatal(state)
		}
	}
}
