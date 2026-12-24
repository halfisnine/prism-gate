package gateway

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestHeartbeat503FlushesBeforeRetry(t *testing.T) {
	for _, ping := range []string{": PING\n\n", "event: ping\ndata: {\"type\":\"ping\"}\n\n"} {
		t.Run(fmt.Sprintf("%q", ping), func(t *testing.T) {
			release := make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				if strings.Contains(r.Header.Get("Authorization"), "downstream") {
					w.WriteHeader(503)
					io.WriteString(w, ping)
					w.(http.Flusher).Flush()
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
					io.WriteString(w, `{"error":{"type":"overloaded_error","message":"held-fixture-error"}}`)
					return
				}
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"switched-answer\"}}]}\n\ndata: [DONE]\n\n")
			}))
			defer func() { unblock(); down.Close() }()
			f := nativeFailover(t, down.URL, failoverProtocols()[0])
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"public-a","stream":true}`))
			resp, err := f.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatal(resp.StatusCode)
			}
			reader := bufio.NewReader(resp.Body)
			var first strings.Builder
			for first.Len() < len(ping) {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				first.WriteString(line)
			}
			if first.String() != ping || calls.Load() != 1 {
				t.Fatal(first.String(), calls.Load())
			}
			unblock()
			tail, err := io.ReadAll(reader)
			if err != nil || !strings.Contains(string(tail), "switched-answer") || strings.Contains(string(tail), "held-fixture-error") {
				t.Fatal(string(tail), err)
			}
			m := <-f.events
			if m.Status != 200 || m.Reason != "" || m.Attempts != 2 {
				t.Fatal(m)
			}
			assertReleased(t, f)
		})
	}
}

func TestHeartbeatFrameWhitelist(t *testing.T) {
	for _, tc := range []struct {
		raw              string
		heartbeat, empty bool
	}{
		{": PING\n\n", true, false},
		{": keepalive\r\n: comment\r\n\r\n", true, false},
		{"event: ping\n\n", true, false},
		{"event: ping\ndata: {}\n\n", true, false},
		{"data: {\"type\":\"ping\"}\n\n", true, false},
		{"event: ping\ndata: {\"type\":\"ping\"}\n\n", true, false},
		{"\n", false, true},
		{"\r\n", false, true},
		{": PING\nid: id\n\n", false, false},
		{": PING\nretry: 1000\n\n", false, false},
		{"event: ping\ndata: {\"type\":\"ping\",\"id\":\"resp-id\"}\n\n", false, false},
		{"data: {\"type\":\"error\",\"type\":\"ping\"}\n\n", false, false},
		{"event: ping\ndata: {\"type\":\"ping\",\"usage\":{}}\n\n", false, false},
		{"event: ping\ndata: {\"type\":\"ping\",\"error\":{\"message\":\"failed\"}}\n\n", false, false},
		{"event: custom\ndata: {\"type\":\"ping\"}\n\n", false, false},
	} {
		t.Run(fmt.Sprintf("%q", tc.raw), func(t *testing.T) {
			b := budget{limit: 1 << 20}
			reader, err := newSSEReader(strings.NewReader(tc.raw), 64<<10, 1<<20, &b)
			if err != nil {
				t.Fatal(err)
			}
			frame, err := reader.next(64 << 10)
			reader.close()
			if err != nil || frame.heartbeat != tc.heartbeat || frame.empty != tc.empty || b.usage() != 0 {
				t.Fatal(frame, err, b.usage())
			}
		})
	}
}

func TestHeartbeatEmptyFramesDoNotCommitOrCount(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "\n\r\n\r\n")
	}))
	defer down.Close()
	f := protocolEngine(t, down.URL, nil)
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 502 || m.Committed || m.BusinessStarted || m.FirstResponseMS != nil || !strings.HasPrefix(raw, "{") {
		t.Fatal(status, raw, m)
	}
	assertReleased(t, f)
}

func TestHeartbeatMixedErrorUsesRoutingInsteadOfPing(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": PING\n\n")
		if calls.Add(1) == 1 {
			io.WriteString(w, "event: ping\ndata: {\"type\":\"ping\",\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"mixed-error-must-not-leak\"}}\n\n")
			return
		}
		io.WriteString(w, "data: {\"choices\":[]}\n\ndata: [DONE]\n\n")
	}))
	defer down.Close()
	f := nativeFailover(t, down.URL, failoverProtocols()[0])
	status, raw, m := f.native("/v1/chat/completions", `{"model":"public-a","stream":true}`, nil)
	if status != 200 || m.Reason != "" || m.Attempts != 2 || calls.Load() != 2 || strings.Contains(raw, "mixed-error-must-not-leak") {
		t.Fatal(status, raw, m)
	}
	assertReleased(t, f)
}

type heartbeatFailWriter struct {
	*httptest.ResponseRecorder
	writes, failAt int
}

func (w *heartbeatFailWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(p)
}

func TestHeartbeatWriteFailureNeverRetries(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		t.Run(fmt.Sprint(failAt), func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, ": PING\n\ndata: {\"choices\":[]}\n\ndata: "+heartbeatRateError+"\n\n")
			}))
			defer down.Close()
			f := nativeFailover(t, down.URL, failoverProtocols()[0])
			setFailover(t, f, func(c *domain.BusinessConfig) { c.Models[0].RoutingPolicy.Triggers.AmbiguousTransport = true })
			w := &heartbeatFailWriter{ResponseRecorder: httptest.NewRecorder(), failAt: failAt}
			r := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewBufferString(`{"model":"public-a","stream":true}`))
			f.e.Chat(w, r, "upstream-a")
			m := <-f.events
			if calls.Load() != 1 || m.Attempts != 1 || !m.Committed || m.BusinessStarted != (failAt == 2) || w.writes != failAt || m.Final == nil || m.Final.WriteError == "" {
				t.Fatal(m, w.writes, calls.Load())
			}
			assertReleased(t, f)
		})
	}
}
