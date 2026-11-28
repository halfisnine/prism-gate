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

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/halfisnine/prism-gate/internal/store"
)

type uncertainPlanRepo struct{ *store.SQLite }

func (r uncertainPlanRepo) InitialModelStates(context.Context, domain.VersionID, []string) (map[string]domain.KeyState, error) {
	return nil, errors.New("database unavailable")
}

type failedQuotaRepo struct{ *store.SQLite }

func (r failedQuotaRepo) ChangeState(context.Context, string, domain.StateRevision, bool, string, bool) (domain.KeyState, error) {
	return domain.KeyState{}, errors.New("uncertain commit")
}
func TestFailoverUnknownPlanAndCASFailureStop(t *testing.T) {
	for _, phase := range []string{"initial", "quota"} {
		t.Run(phase, func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				w.WriteHeader(403)
				io.WriteString(w, quotaError)
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, nil)
			if phase == "initial" {
				f.e.repo = uncertainPlanRepo{f.repo}
			} else {
				f.e.states = keystate.New(failedQuotaRepo{f.repo})
			}
			status, _, m := f.call(`{"model":"public-a"}`, nil)
			want := 0
			if phase == "quota" {
				want = 1
			}
			if status != 503 || m.Reason != "state_unavailable" || m.Attempts != want || int(n.Load()) != want {
				t.Fatal(status, m, n.Load())
			}
			assertReleased(t, f)
		})
	}
}
func TestFailoverInitialSetDoesNotAdmitRestoredKeysAndLateQuotaCAS(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer downstream-a" {
			close(entered)
			<-release
			w.WriteHeader(403)
			io.WriteString(w, quotaError)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	b := multiChannelFixture(t, f, domain.RoundRobin)
	setFailover(t, f, nil)
	ctx := context.Background()
	state, _ := f.repo.ReadState(ctx, f.keys[1])
	disabled, err := f.e.states.Change(ctx, f.keys[1], state.Revision, false, "manual", false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan Metadata, 1)
	go func() { _, _, m := f.call(`{"model":"public-a"}`, nil); done <- m }()
	<-entered
	// Restore a Key excluded during planning; do not add it to this request.
	if _, err = f.e.states.Change(ctx, f.keys[1], disabled.Revision, true, "restore", false); err != nil {
		t.Fatal(err)
	}
	// An administrator toggles A1 before its delayed quota failure returns.
	first, _ := f.repo.ReadState(ctx, f.keys[0])
	off, err := f.e.states.Change(ctx, first.KeyID, first.Revision, false, "manual", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.e.states.Change(ctx, first.KeyID, off.Revision, true, "restored", false); err != nil {
		t.Fatal(err)
	}
	close(release)
	m := <-done
	if m.Channel != b || m.Attempts != 2 {
		t.Fatal(m)
	}
	for _, key := range f.keys {
		s, _ := f.repo.ReadState(ctx, key)
		if !s.Enabled {
			t.Fatal("late quota overwrote restore", s)
		}
	}
	assertReleased(t, f)
}

func TestFailoverTLSAndProtocolFailuresNeverSwitch(t *testing.T) {
	for _, kind := range []string{"certificate", "protocol"} {
		t.Run(kind, func(t *testing.T) {
			var n atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: not-json\n\n")
			})
			var ds *httptest.Server
			if kind == "certificate" {
				ds = httptest.NewTLSServer(handler)
			} else {
				ds = httptest.NewServer(handler)
			}
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = true })
			status, _, m := f.call(`{"model":"public-a","stream":true}`, nil)
			if status != 502 || m.Attempts != 1 {
				t.Fatal(status, m)
			}
			for _, key := range f.keys {
				s, _ := f.repo.ReadState(context.Background(), key)
				if !s.Enabled {
					t.Fatal(s)
				}
			}
			assertReleased(t, f)
		})
	}
}

func TestFailoverPartialWriteAndReusedSocketEvidence(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(fmt.Sprint(advanced), func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					io.WriteString(w, "warm")
					return
				}
				n.Add(1)
				if r.Header.Get("Authorization") == "Bearer second-key" {
					io.Copy(io.Discard, r.Body)
					io.WriteString(w, `{"ok":true}`)
					return
				}
				// Consume only a positive prefix of a real non-idempotent request on a reused connection.
				one := make([]byte, 1)
				r.Body.Read(one)
				conn, _, _ := w.(http.Hijacker).Hijack()
				conn.Close()
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = advanced })
			warm, err := f.e.client.Get(ds.URL)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, warm.Body)
			warm.Body.Close()
			status, _, m := f.call(`{"model":"public-a","payload":"`+strings.Repeat("x", 32768)+`"}`, http.Header{"Idempotency-Key": {"same"}})
			want := 1
			if advanced {
				want = 2
			}
			if m.Attempts != want || int(n.Load()) != want || advanced && status != 200 {
				t.Fatal(status, m, n.Load())
			}
			assertReleased(t, f)
		})
	}
}

func TestFailoverMalformedHTTPIsNeverAmbiguousTransport(t *testing.T) {
	for _, payload := range []string{"HTTP/1.1 not-a-status broken\r\n\r\n", "HTTP/1.1 200 OK\r\nInvalid Header\r\n\r\n"} {
		t.Run(payload[:16], func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				conn, buf, _ := w.(http.Hijacker).Hijack()
				buf.WriteString(payload)
				buf.Flush()
				conn.Close()
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = true })
			status, _, m := f.call(`{"model":"public-a"}`, nil)
			if status != 502 || m.Attempts != 1 || n.Load() != 1 {
				t.Fatal(status, m, n.Load())
			}
			assertReleased(t, f)
		})
	}
}

func TestFailoverFirstResponseTimeoutUsesAmbiguousSwitch(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(fmt.Sprint(advanced), func(t *testing.T) {
			var n atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				io.Copy(io.Discard, r.Body)
				if r.Header.Get("Authorization") == "Bearer second-key" {
					io.WriteString(w, `{"ok":true}`)
					return
				}
				<-r.Context().Done()
			}))
			defer ds.Close()
			f := setupEngine(t, ds.URL, nil)
			multiChannelFixture(t, f, domain.RoundRobin)
			setFailover(t, f, func(c *domain.BusinessConfig) {
				first := 1
				c.Channels[0].Timeouts.First = &first
				c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = advanced
			})
			status, _, m := f.call(`{"model":"public-a"}`, nil)
			want := 1
			if advanced {
				want = 2
			}
			if m.Attempts != want || int(n.Load()) != want || advanced && status != 200 || !advanced && m.Reason != "first_response_timeout" {
				t.Fatal(status, m, n.Load())
			}
			assertReleased(t, f)
		})
	}
}
