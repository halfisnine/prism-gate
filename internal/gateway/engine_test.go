package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"github.com/halfisnine/prism-gate/internal/store"
)

type engineFixture struct {
	t       *testing.T
	e       *Engine
	repo    *store.SQLite
	server  *httptest.Server
	channel string
	keys    []string
	events  chan Metadata
}

func setupEngine(t *testing.T, base string, configure func(*bootstrap.Config)) *engineFixture {
	t.Helper()
	ctx := context.Background()
	c := bootstrap.Defaults()
	c.Storage.DataDir = t.TempDir()
	if configure != nil {
		configure(&c)
	}
	repo, err := store.OpenSQLite(ctx, c.Storage.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := repo.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "test", BaseURL: base, Adapter: domain.NewAPI, Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	ch := draft.Config.Channels[0].ID
	imported, err := repo.ImportKeys(ctx, domain.KeyImport{DraftRevision: draft.Revision, ChannelID: ch, Format: "lines", Content: "downstream-a\ndownstream-b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"public-a", "public-b"} {
		draft, _ = repo.Draft(ctx)
		one := domain.Money(1000000000)
		_, err = repo.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: draft.Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: name, ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "target-a", Enabled: true, Weight: 3}, {DownstreamName: "target-b", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{BillingType: domain.TokenBilling, Input: &one, Output: &one, CacheRead: &one, CacheWrite: &one}})
		if err != nil {
			t.Fatal(err)
		}
	}
	d, _ := repo.Draft(ctx)
	_, err = repo.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for i := range c.Settings.ErrorRules {
			c.Settings.ErrorRules[i].Enabled = false
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	manager := snapshot.New(repo, c.Limits.SnapshotBytes, 3600)
	state := keystate.New(repo)
	e := New(c, manager, state, repo)
	f := &engineFixture{t: t, e: e, repo: repo, channel: ch, events: make(chan Metadata, 128)}
	for _, item := range imported.Items {
		f.keys = append(f.keys, item.KeyID)
	}
	e.Observe = func(m Metadata) { f.events <- m }
	f.publish()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.Chat(w, r, "upstream-a") }))
	t.Cleanup(func() { f.server.Close(); e.Close(); repo.Close() })
	return f
}
func (f *engineFixture) publish() domain.PublicationResult {
	f.t.Helper()
	d, err := f.repo.Draft(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	active, _ := f.repo.ActiveVersion(context.Background())
	r, err := f.e.snapshots.Publish(context.Background(), domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: domain.VersionID(active)})
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}
func (f *engineFixture) call(body string, headers http.Header) (int, []byte, Metadata) {
	f.t.Helper()
	req, _ := http.NewRequest("POST", f.server.URL+"/v1/chat/completions?key=upstream-secret", strings.NewReader(body))
	req.Header = headers
	response, err := f.server.Client().Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return response.StatusCode, raw, <-f.events
}
func (f *engineFixture) channelInput() domain.ChannelInput {
	f.t.Helper()
	d, _ := f.repo.Draft(context.Background())
	ch := d.Config.Channels[0]
	return domain.ChannelInput{Name: ch.Name, BaseURL: ch.BaseURL, Adapter: ch.Adapter, Enabled: ch.Enabled, Protocols: ch.Protocols, AttemptPolicy: ch.AttemptPolicy, Timeouts: ch.Timeouts, ErrorRules: ch.ErrorRules, QuotaErrorResponse: ch.QuotaErrorResponse}
}
func (f *engineFixture) changeChannel(in domain.ChannelInput) {
	f.t.Helper()
	d, _ := f.repo.Draft(context.Background())
	if _, err := f.repo.WriteChannel(context.Background(), f.channel, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 3600); err != nil {
		f.t.Fatal(err)
	}
}
func assertReleased(t *testing.T, f *engineFixture) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		running, queued, parse, disk := f.e.Usage()
		if running == 0 && queued == 0 && parse == 0 && disk == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("resource leak", running, queued, parse, disk)
		}
		time.Sleep(time.Millisecond)
	}
	entries, err := os.ReadDir(f.e.dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("temporary files retained", entries)
	}
}

func TestChatPreservesFieldsRebuildsHeadersAndSharesChannelKeys(t *testing.T) {
	type observed struct {
		path, query, auth, ip, forwarded, custom, cookie, hop string
		body                                                  map[string]json.RawMessage
	}
	calls := make(chan observed, 10)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls <- observed{r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("X-Real-IP"), r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Custom"), r.Header.Get("Cookie"), r.Header.Get("X-Hop"), body}
		_, _ = io.WriteString(w, `{"id":"ok","choices":[{"message":{"content":"hello"}}]}`)
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL+"/prefix/v1?route=one", nil)
	in := f.channelInput()
	set := map[string]string{"X-Custom": "channel-value"}
	in.HeaderSet = &set
	in.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP", "X-Forwarded-For"}, Addresses: []string{"192.0.2.1"}}
	f.changeChannel(in)
	f.publish()
	body := `{"model":"public-a","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:example"}}]}],"tools":[{"type":"function","function":{"name":"x"}}],"reasoning_effort":"high","cache_control":{"type":"ephemeral"},"future":{"number":1234567890123456789},"stream":false}`
	var original map[string]json.RawMessage
	_ = json.Unmarshal([]byte(body), &original)
	headers := http.Header{"Authorization": {"Bearer upstream-secret"}, "X-Api-Key": {"upstream-secret"}, "X-Real-Ip": {"198.51.100.1"}, "Cookie": {"session=private"}, "Connection": {"X-Hop, Accept"}, "X-Hop": {"remove"}, "Accept": {"text/event-stream"}}
	for i, model := range []string{"public-a", "public-b", "public-a", "public-b"} {
		status, raw, meta := f.call(strings.Replace(body, "public-a", model, 1), headers)
		if status != 200 || !bytes.Contains(raw, []byte(`"hello"`)) {
			t.Fatal(status, string(raw))
		}
		got := <-calls
		if got.path != "/prefix/v1/chat/completions" || got.query != "route=one" || got.custom != "channel-value" || got.cookie != "" || got.hop != "" {
			t.Fatal(got)
		}
		wantKey := "downstream-a"
		wantIP := "192.0.2.1"
		if i%2 == 1 {
			wantKey = "downstream-b"
			wantIP = ""
		}
		if got.auth != "Bearer "+wantKey || got.ip != wantIP || got.forwarded != wantIP || meta.KeyID != f.keys[i%2] || meta.Attempts != 1 || meta.Version != 3 || meta.TargetID == "" || meta.UpstreamSlot != "upstream-a" {
			t.Fatal(got, meta)
		}
		for key, want := range original {
			if key == "model" {
				continue
			}
			if !bytes.Equal(got.body[key], want) {
				t.Fatal("field changed", key, string(got.body[key]), string(want))
			}
		}
		if string(got.body["model"]) != `"target-a"` && string(got.body["model"]) != `"target-b"` {
			t.Fatal(got.body)
		}
	}
	assertReleased(t, f)
}
func TestTLSVerificationAndRedirectNeverLeaksKey(t *testing.T) {
	downstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"ok":true}`) }))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	status, _, _ := f.call(`{"model":"public-a"}`, nil)
	if status != 502 {
		t.Fatal("untrusted TLS accepted", status)
	}
	roots := x509.NewCertPool()
	roots.AddCert(downstream.Certificate())
	f.e.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	status, _, _ = f.call(`{"model":"public-a"}`, nil)
	if status != 200 {
		t.Fatal("valid TLS rejected", status)
	}
	f.e.Close()
	f.e.transport.TLSClientConfig = &tls.Config{RootCAs: roots, ServerName: "wrong.invalid"}
	status, _, _ = f.call(`{"model":"public-a"}`, nil)
	if status != 502 {
		t.Fatal("hostname not verified", status)
	}
	var leaked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Add(1); t.Error("redirect followed") }))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	in := f.channelInput()
	in.BaseURL = redirect.URL
	f.changeChannel(in)
	f.publish()
	status, _, meta := f.call(`{"model":"public-a"}`, nil)
	if status != 307 || leaked.Load() != 0 || meta.Attempts != 1 {
		t.Fatal(status, meta)
	}
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if !state.Enabled || state.Revision != 1 {
			t.Fatal("transport failure disabled key", state)
		}
	}
}

func TestSelectorRRWeightedSequenceAndConcurrentSafety(t *testing.T) {
	m := domain.Model{RoutingStrategy: domain.Weighted, Routes: []domain.TargetRoute{{ID: "a", Enabled: true, Weight: 3}, {ID: "b", Enabled: true, Weight: 1}, {ID: "off", Enabled: false, Weight: 999}}}
	s := newSelector(m)
	var sequence string
	for i := 0; i < 8; i++ {
		r, _ := s.next()
		sequence += r.ID
	}
	if sequence != "aabaaaba" {
		t.Fatal(sequence)
	}
	var a, b atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 250; j++ {
				r, _ := s.next()
				if r.ID == "a" {
					a.Add(1)
				} else if r.ID == "b" {
					b.Add(1)
				} else {
					t.Error("disabled target selected")
				}
			}
		}()
	}
	wg.Wait()
	if a.Load() != 3000 || b.Load() != 1000 {
		t.Fatal(a.Load(), b.Load())
	}
	m.RoutingStrategy = domain.RoundRobin
	s = newSelector(m)
	for i := 0; i < 10; i++ {
		r, _ := s.next()
		if r.ID != []string{"a", "b"}[i%2] {
			t.Fatal("RR used weights", r)
		}
	}
}

func TestSpoolAndAdmissionBudgets(t *testing.T) {
	disk := budget{limit: 128 << 10}
	s := &spool{disk: &disk, dir: t.TempDir(), limit: 100 << 10}
	defer s.close()
	if _, err := s.Write(make([]byte, 64<<10)); err != nil || s.file != nil {
		t.Fatal("small body spilled", err)
	}
	if _, err := s.Write([]byte("x")); err != nil || s.file == nil || disk.usage() != 65537 {
		t.Fatal("large body not charged", err, disk.usage())
	}
	if _, err := s.Write(make([]byte, 50<<10)); !errorsIsLimit(err) {
		t.Fatal("body limit ignored", err)
	}
	other := &spool{disk: &disk, dir: t.TempDir(), limit: 100 << 10}
	if _, err := other.Write(make([]byte, 70<<10)); !errorsIsLimit(err) {
		t.Fatal("shared disk budget ignored", err)
	}
	other.close()
	s.close()
	s.file = nil
	if disk.usage() != 0 {
		t.Fatal("disk reservation leaked", disk.usage())
	}
	a := admission{running: make(chan struct{}, 1), waiting: make(chan struct{}, 1), wait: 40 * time.Millisecond}
	release, err := a.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	queued := make(chan error, 1)
	go func() { _, err := a.acquire(context.Background()); queued <- err }()
	for len(a.waiting) != 1 {
		time.Sleep(time.Millisecond)
	}
	if _, err = a.acquire(context.Background()); !errorsIsLimit(err) {
		t.Fatal("queue not bounded", err)
	}
	if err = <-queued; !errorsIsLimit(err) {
		t.Fatal("queue wait not bounded", err)
	}
	release()
}
func errorsIsLimit(err error) bool { return err == ErrLimit }

func TestBodyResponseAndParsingLimitsDoNotDisableKeys(t *testing.T) {
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(bytes.Repeat([]byte("x"), 80<<10)) }))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, func(c *bootstrap.Config) {
		c.Limits.ResponseBodyBytes = 70 << 10
		c.Limits.RequestBodyBytes = 128 << 10
	})
	status, _, meta := f.call(`{"model":"public-a","extra":"`+strings.Repeat("x", 70<<10)+`"}`, nil)
	if status != 502 || meta.Reason != "response_too_large" {
		t.Fatal(status, meta)
	}
	assertReleased(t, f)
	status, _, meta = f.call(`{"model":"public-a","extra":"`+strings.Repeat("x", 130<<10)+`"}`, nil)
	if status != 413 || meta.Attempts != 0 {
		t.Fatal(status, meta)
	}
	assertReleased(t, f)
	f.e.parse.limit = 1
	status, _, meta = f.call(`{"model":"public-a"}`, nil)
	if status != 503 || meta.Attempts != 0 {
		t.Fatal(status, meta)
	}
	assertReleased(t, f)
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if !state.Enabled || state.Revision != 1 {
			t.Fatal(state)
		}
	}
}

func TestInboundSocketCancellationCleansSpoolAndSlot(t *testing.T) {
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("partial upload forwarded") }))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	conn, err := net.Dial("tcp", strings.TrimPrefix(f.server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(conn, "POST /v1/chat/completions HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1000000\r\n\r\n%s", strings.Repeat("x", 70<<10))
	if err != nil {
		t.Fatal(err)
	}
	// Wait for disk spill to prove cancellation cleans an actual partial file.
	deadline := time.Now().Add(time.Second)
	for f.e.disk.usage() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("request not spilled")
		}
		time.Sleep(time.Millisecond)
	}
	conn.Close()
	select {
	case m := <-f.events:
		if m.Attempts != 0 {
			t.Fatal(m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("socket cancellation did not finish")
	}
	assertReleased(t, f)
}

func TestInFlightVersionDraftMembershipCursorAndRollback(t *testing.T) {
	type hit struct{ key, model, header, ip string }
	hits := make(chan hit, 16)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	var count atomic.Int32
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		hits <- hit{r.Header.Get("Authorization"), body["model"], r.Header.Get("X-Version"), r.Header.Get("X-Real-IP")}
		if count.Add(1) == 1 {
			entered <- struct{}{}
			<-release
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	ctx := context.Background()
	in := f.channelInput()
	set := map[string]string{"X-Version": "old"}
	in.HeaderSet = &set
	in.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1", "192.0.2.2"}}
	f.changeChannel(in)
	original := f.publish()
	firstDone := make(chan Metadata, 1)
	go func() { _, _, m := f.call(`{"model":"public-a"}`, nil); firstDone <- m }()
	<-entered
	oldHit := <-hits
	if oldHit.model != "target-a" || oldHit.key != "Bearer downstream-a" || oldHit.header != "old" || oldHit.ip != "192.0.2.1" {
		t.Fatal(oldHit)
	}
	d, _ := f.repo.Draft(ctx)
	result, err := f.repo.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: f.channel, Format: "single", Content: "downstream-c"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.repo.RetireKey(ctx, f.keys[1], result.DraftRevision)
	if err != nil {
		t.Fatal(err)
	}
	status, _, pre := f.call(`{"model":"public-a"}`, nil)
	preHit := <-hits
	if status != 200 || pre.KeyID != f.keys[1] || pre.Version != original.VersionID || preHit.model != "target-b" {
		t.Fatal("draft affected active request", status, pre, preHit)
	}
	// Change headers while preserving target IDs/strategy; publication must preserve RR cursor.
	in = f.channelInput()
	set = map[string]string{"X-Version": "new"}
	in.HeaderSet = &set
	f.changeChannel(in)
	published := f.publish()
	status, _, next := f.call(`{"model":"public-a"}`, nil)
	newHit := <-hits
	if status != 200 || next.Version != published.VersionID || next.KeyID == f.keys[1] || newHit.header != "new" || newHit.model != "target-a" {
		t.Fatal("new version/cursor not used", status, next, newHit)
	}
	releaseOnce.Do(func() { close(release) })
	oldMeta := <-firstDone
	if oldMeta.Version != original.VersionID || oldMeta.KeyID != f.keys[0] || oldMeta.TargetName != "target-a" {
		t.Fatal("in-flight changed version", oldMeta)
	}
	d, _ = f.repo.Draft(ctx)
	rollback, err := f.e.snapshots.Publish(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: published.VersionID, SourceVersion: original.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	_, _, after := f.call(`{"model":"public-a"}`, nil)
	rollbackHit := <-hits
	if after.Version != rollback.VersionID || rollbackHit.header != "old" || rollbackHit.model != "target-b" {
		t.Fatal("rollback did not preserve cursor/apply headers", after, rollbackHit)
	}
	assertReleased(t, f)
}

func TestIPOffShortageSupplementAndImmediateRecovery(t *testing.T) {
	ipHeaders := make(chan string, 16)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ipHeaders <- r.Header.Get("X-Real-IP")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	ctx := context.Background()
	f.call(`{"model":"public-a"}`, http.Header{"X-Real-Ip": {"198.51.100.1"}})
	if ip := <-ipHeaders; ip != "" {
		t.Fatal(ip)
	}
	in := f.channelInput()
	in.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1"}}
	f.changeChannel(in)
	f.publish()
	f.call(`{"model":"public-a"}`, nil)
	if ip := <-ipHeaders; ip != "" {
		t.Fatal("shortage did not forward unbound", ip)
	}
	in = f.channelInput()
	in.IPRewrite = &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.1", "192.0.2.2"}}
	f.changeChannel(in)
	f.publish()
	// Disable both then restore B. State changes are immediate and keep the published binding.
	for _, id := range f.keys {
		if _, err := f.e.states.Change(ctx, id, 1, false, "manual", false); err != nil {
			t.Fatal(err)
		}
	}
	status, _, meta := f.call(`{"model":"public-a"}`, nil)
	if status != 503 || meta.Attempts != 0 {
		t.Fatal(status, meta)
	}
	if _, err := f.e.states.Change(ctx, f.keys[1], 2, true, "", false); err != nil {
		t.Fatal(err)
	}
	status, _, meta = f.call(`{"model":"public-a"}`, nil)
	if status != 200 || meta.KeyID != f.keys[1] {
		t.Fatal(status, meta)
	}
	if ip := <-ipHeaders; ip != "192.0.2.2" {
		t.Fatal("restored key lost binding", ip)
	}
	// Production state entry hits injected unknown commit; new inference must refuse authorization.
	f.repo.Close()
	if _, err := f.e.states.Change(ctx, f.keys[1], 3, false, "manual", false); err == nil {
		t.Fatal("closed authority wrote")
	}
	status, _, meta = f.call(`{"model":"public-a"}`, nil)
	if status != 503 || meta.Attempts != 0 || f.e.states.Healthy() {
		t.Fatal("uncertain state authorized", status, meta)
	}
}

func TestTotalDeadlineCancelsBlockedDownstreamBody(t *testing.T) {
	canceled := make(chan struct{}, 1)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 70<<10))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	in := f.channelInput()
	one := 1
	in.Timeouts.Total = &one
	f.changeChannel(in)
	f.publish()
	started := time.Now()
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 504 || m.Reason != "total_timeout" || time.Since(started) > 3*time.Second {
		t.Fatal(status, m, time.Since(started))
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("downstream socket remained blocked")
	}
	assertReleased(t, f)
}
func TestClientCancellationStopsDownstreamAndBlockedUpstreamWrite(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		entered, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
		downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			entered <- struct{}{}
			<-r.Context().Done()
			canceled <- struct{}{}
		}))
		defer downstream.Close()
		f := setupEngine(t, downstream.URL, nil)
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL, strings.NewReader(`{"model":"public-a"}`))
		done := make(chan error, 1)
		go func() {
			res, err := f.server.Client().Do(req)
			if res != nil {
				res.Body.Close()
			}
			done <- err
		}()
		<-entered
		cancel()
		if err := <-done; err == nil {
			t.Fatal("client cancellation ignored")
		}
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("downstream not canceled")
		}
		select {
		case <-f.events:
		case <-time.After(time.Second):
			t.Fatal("handler not canceled")
		}
		assertReleased(t, f)
	})
	t.Run("blocked_write", func(t *testing.T) {
		downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.CopyN(w, strings.NewReader(strings.Repeat("x", 8<<20)), 8<<20)
		}))
		defer downstream.Close()
		f := setupEngine(t, downstream.URL, nil)
		in := f.channelInput()
		one := 1
		in.Timeouts.Total = &one
		f.changeChannel(in)
		f.publish()
		conn, err := net.Dial("tcp", strings.TrimPrefix(f.server.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.(*net.TCPConn).SetReadBuffer(1024)
		body := `{"model":"public-a"}`
		_, err = fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		if err != nil {
			t.Fatal(err)
		}
		// Never read from this client: the socket send buffer must hit its deadline.
		select {
		case m := <-f.events:
			if m.Reason != "client_write_failed" {
				t.Fatal("did not exercise blocked write", m)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("blocked write ignored total deadline")
		}
		assertReleased(t, f)
	})
}

func TestDefaultSixteenActiveEightQueuedAndNinthRejected(t *testing.T) {
	entered := make(chan struct{}, 16)
	release := make(chan struct{})
	var once sync.Once
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		select {
		case <-release:
			_, _ = io.WriteString(w, `{"ok":true}`)
		case <-r.Context().Done():
		}
	}))
	defer downstream.Close()
	defer once.Do(func() { close(release) })
	f := setupEngine(t, downstream.URL, nil)
	if cap(f.e.admission.running) != 16 || cap(f.e.admission.waiting) != 8 || f.e.admission.wait != 2*time.Second || f.e.parse.limit != 32<<20 || f.e.disk.limit != 128<<20 || f.e.config.Limits.RequestBodyBytes != 8<<20 || f.e.config.Limits.ResponseBodyBytes != 8<<20 {
		t.Fatal("defaults changed")
	}
	done := make(chan error, 24)
	call := func(ctx context.Context) {
		req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL, strings.NewReader(`{"model":"public-a"}`))
		res, err := f.server.Client().Do(req)
		if res != nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
		done <- err
	}
	for i := 0; i < 16; i++ {
		go call(context.Background())
	}
	for i := 0; i < 16; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("active slots did not fill")
		}
	}
	cancelers := []context.CancelFunc{}
	for i := 0; i < 8; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancelers = append(cancelers, cancel)
		go call(ctx)
	}
	deadline := time.Now().Add(time.Second)
	for len(f.e.admission.waiting) != 8 {
		if time.Now().After(deadline) {
			t.Fatal("queue did not fill")
		}
		time.Sleep(time.Millisecond)
	}
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 503 || m.Attempts != 0 {
		t.Fatal(status, m)
	}
	for _, cancel := range cancelers {
		cancel()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err == nil {
			t.Fatal("canceled queue request reported success")
		}
	}
	// HTTP/1 disconnects with unread bodies can remain unnoticed until admission.
	// The explicit two-second admission bound still reclaims every queued slot.
	deadline = time.Now().Add(3 * time.Second)
	for len(f.e.admission.waiting) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("canceled queue retained")
		}
		time.Sleep(time.Millisecond)
	}
	once.Do(func() { close(release) })
	for i := 0; i < 16; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 24; i++ {
		<-f.events
	}
	assertReleased(t, f)
}
func TestStartupDeadlineInterruptsPartialInboundBody(t *testing.T) {
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("partial request reached downstream") }))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, func(c *bootstrap.Config) { c.Limits.MaxRequestDuration = time.Second })

	conn, err := net.Dial("tcp", strings.TrimPrefix(f.server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1000000\r\n\r\n%s", strings.Repeat("x", 70<<10))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-f.events:
		if m.Attempts != 0 || m.Reason != "total_timeout" {
			t.Fatal(m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("partial upload exceeded overall deadline")
	}
	assertReleased(t, f)
}

func TestSelectorIdentityReuseAndRebuild(t *testing.T) {
	registry := selectors{routes: map[string]selectorEntry{}, keys: map[string]*keyCursor{}}
	ids := func() ([]string, []string) { return []string{"m"}, []string{"c"} }
	model := domain.Model{ID: "m", PublicName: "before", ChannelID: "c", RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{ID: "a", Enabled: true, Weight: 3}, {ID: "b", Enabled: true, Weight: 1}}}
	original, key := registry.get(1, model, ids)
	original.next()
	model.PublicName = "after"
	model.Protocols = []domain.Protocol{domain.Chat}
	model.Routes[0].Weight = 42
	reused, nextKey := registry.get(2, model, ids)
	if reused != original || key != nextKey {
		t.Fatal("unrelated publication reset selectors")
	}
	route, _ := reused.next()
	if route.ID != "b" {
		t.Fatal("cursor was reset")
	}
	model.RoutingStrategy = domain.Weighted
	changed, _ := registry.get(3, model, ids)
	if changed == original {
		t.Fatal("strategy change reused old selector")
	}
	oldModel := model
	oldModel.RoutingStrategy = domain.RoundRobin
	stale, _ := registry.get(1, oldModel, ids)
	if stale == changed {
		t.Fatal("old version used new strategy")
	}
	latest, _ := registry.get(3, model, ids)
	if latest != changed {
		t.Fatal("old request replaced current selector")
	}
}

func TestNoFallbackForProtocolModelAndOrdinaryDownstreamFailures(t *testing.T) {
	var calls atomic.Int32
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		status := 429
		if r.Header.Get("X-Test-Status") != "" {
			fmt.Sscan(r.Header.Get("X-Test-Status"), &status)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"ordinary failure"}}`)
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	for _, code := range []int{401, 403, 429, 500, 503} {
		in := f.channelInput()
		set := map[string]string{"X-Test-Status": fmt.Sprint(code)}
		in.HeaderSet = &set
		f.changeChannel(in)
		f.publish()
		before := calls.Load()
		status, _, m := f.call(`{"model":"public-a"}`, nil)
		if status != code || m.Attempts != 1 || calls.Load() != before+1 {
			t.Fatal("ordinary error replayed", status, m, calls.Load())
		}
	}
	before := calls.Load()
	for _, body := range []string{`{"model":"unknown"}`, `{"model":"public-a","model":"public-b"}`} {
		status, _, m := f.call(body, nil)
		if status < 400 || m.Attempts != 0 {
			t.Fatal(status, m)
		}
	}
	d, _ := f.repo.Draft(context.Background())
	model := d.Config.Models[0]
	model.Protocols = []domain.Protocol{domain.Messages}
	// Channel capability mismatch is rejected by publishing; use a declared dual-protocol channel.
	in := f.channelInput()
	in.Protocols = []domain.Protocol{domain.Chat, domain.Messages}
	f.changeChannel(in)
	d, _ = f.repo.Draft(context.Background())
	_, err := f.repo.WriteModel(context.Background(), model.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: model.PublicName, ChannelID: model.ChannelID, Protocols: model.Protocols, RoutingStrategy: model.RoutingStrategy, Routes: model.Routes}})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 400 || m.Attempts != 0 || calls.Load() != before {
		t.Fatal("protocol mismatch fell back", status, m)
	}
	for _, id := range f.keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if !state.Enabled || state.Revision != 1 {
			t.Fatal("ordinary failure disabled key", state)
		}
	}
}

func TestDefaultEightMiBRequestAndTemporaryRecovery(t *testing.T) {
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n < 7<<20 {
			t.Error("large request missing", n, err)
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	prefix := `{"model":"public-a","extra":"`
	suffix := `"}`
	body := prefix + strings.Repeat("x", (8<<20)-len(prefix)-len(suffix)) + suffix
	status, _, m := f.call(body, nil)
	if status != 200 || m.Attempts != 1 {
		t.Fatal("8MiB boundary rejected", status, m)
	}
	assertReleased(t, f)
	status, _, m = f.call(body+" ", nil)
	if status != 413 || m.Attempts != 0 {
		t.Fatal("over boundary accepted", status, m)
	}
	assertReleased(t, f)
	dir := t.TempDir()
	stale := dir + "/prismgate-body-stale"
	other := dir + "/keep.txt"
	if err := os.WriteFile(stale, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cleanSpools(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale body retained", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unrelated file removed", err)
	}
}
func TestSocketFailureDoesNotReplayRequest(t *testing.T) {
	var calls atomic.Int32
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	status, _, m := f.call(`{"model":"public-a"}`, nil)
	if status != 502 || m.Attempts != 1 || calls.Load() != 1 {
		t.Fatal("socket failure replayed", status, m, calls.Load())
	}
}

func TestRequestPinsVersionBeforeBodyCompletes(t *testing.T) {
	keys := make(chan string, 4)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys <- r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer downstream.Close()
	f := setupEngine(t, downstream.URL, nil)
	ctx := context.Background()
	prefix := `{"model":"public-a","padding":"` + strings.Repeat("x", 70<<10)
	suffix := `"}`
	conn, err := net.Dial("tcp", strings.TrimPrefix(f.server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n%s", len(prefix)+len(suffix), prefix)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for f.e.disk.usage() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("body read not started")
		}
		time.Sleep(time.Millisecond)
	}
	d, _ := f.repo.Draft(ctx)
	added, err := f.repo.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: f.channel, Format: "single", Content: "new-generation-key"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range f.keys {
		d, _ = f.repo.Draft(ctx)
		if _, err = f.repo.RetireKey(ctx, id, d.Revision); err != nil {
			t.Fatal(err)
		}
	}
	newest := f.publish()
	if _, err = io.WriteString(conn, suffix); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	old := <-f.events
	// The request remains pinned to v2, but PG-013 excludes a Key retired by
	// the current published version before its first attempt. It must not import
	// the new member into this old candidate set or block waiting for a call.
	if res.StatusCode != 503 || old.Version != 2 || old.Attempts != 0 || len(keys) != 0 {
		t.Fatal("old version membership or retirement boundary violated", res.StatusCode, old)
	}
	status, _, current := f.call(`{"model":"public-a"}`, nil)
	if status != 200 || current.Version != newest.VersionID || current.KeyID != added.Items[0].KeyID || <-keys != "Bearer new-generation-key" {
		t.Fatal("new snapshot not used", status, current)
	}
	assertReleased(t, f)
}
