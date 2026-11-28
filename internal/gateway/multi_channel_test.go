package gateway

import (
	"context"
	"encoding/json"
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

func multiChannelFixture(t *testing.T, f *engineFixture, strategy domain.RoutingStrategy) string {
	t.Helper()
	ctx := context.Background()
	d, _ := f.repo.Draft(ctx)
	first := d.Config.Channels[0]
	d, err := f.repo.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "second", BaseURL: first.BaseURL, Adapter: domain.NewAPI, Enabled: true, Protocols: first.Protocols}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	second := d.Config.Channels[len(d.Config.Channels)-1].ID
	_, err = f.repo.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: second, Format: "lines", Content: "second-key"})
	if err != nil {
		t.Fatal(err)
	}
	d, _ = f.repo.Draft(ctx)
	m := d.Config.Models[0]
	b := m.Bindings()[0]
	b.Weight = 3
	_, err = f.repo.WriteModel(ctx, m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: m.PublicName, Protocols: m.Protocols, ChannelStrategy: strategy, ChannelBindings: []domain.ModelChannel{b, {ChannelID: second, Enabled: true, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "target-a", Enabled: true, Weight: 1}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	return second
}
func TestMultiChannelWeightedTargetsAndNoOrdinaryFailover(t *testing.T) {
	var failure atomic.Bool
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failure.Load() {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	second := multiChannelFixture(t, f, domain.Weighted)
	counts := map[string]int{}
	targets := map[string]int{}
	for i := 0; i < 40; i++ {
		status, raw, m := f.call(`{"model":"public-a","messages":[]}`, nil)
		if status != 200 {
			t.Fatal(status, string(raw))
		}
		counts[m.Channel]++
		targets[m.Channel+"/"+m.TargetName]++
		if m.AssociationID == "" {
			t.Fatal("missing association")
		}
	}
	if counts[f.channel] != 30 || counts[second] != 10 || targets[f.channel+"/target-a"] != 15 || targets[f.channel+"/target-b"] != 15 {
		t.Fatal(counts, targets)
	}
	failure.Store(true)
	status, _, m := f.call(`{"model":"public-a","messages":[]}`, nil)
	if status != 429 || m.Attempts != 1 {
		t.Fatal(status, m)
	}
	for _, k := range f.keys {
		state, err := f.e.states.Read(context.Background(), k)
		if err != nil || !state.Enabled {
			t.Fatal(state, err)
		}
	}
	assertReleased(t, f)
}
func TestMultiChannelQuotaRetriesStayOnChannelAndTarget(t *testing.T) {
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer downstream-a" {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"code":"insufficient_user_quota","message":"用户额度不足, 剩余额度: $0.00"}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer ds.Close()
	f := setupEngine(t, ds.URL, nil)
	multiChannelFixture(t, f, domain.RoundRobin)
	status, raw, m := f.call(`{"model":"public-a","messages":[]}`, nil)
	if status != 200 || m.Attempts != 2 || m.Channel != f.channel || m.TargetName != "target-a" || m.KeyID != f.keys[1] {
		t.Fatal(status, string(raw), m)
	}
	state, _ := f.e.states.Read(context.Background(), f.keys[0])
	if state.Enabled {
		t.Fatal("quota key not disabled")
	}
}
func TestMultiChannelResponsesPinsAssociationAcrossReorderAndRejectsRemoval(t *testing.T) {
	var count atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":"resp_mc_%d","output":[]}`, count.Add(1))
	})
	second := multiChannelFixture(t, f, domain.RoundRobin)
	status, raw, first := f.responseCall(`{"model":"public-a","input":"hello"}`, "")
	if status != 200 {
		t.Fatal(status, raw)
	}
	var response struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(raw), &response)
	a, err := f.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash(response.ID), time.Now())
	if err != nil || a.AssociationID != first.AssociationID {
		t.Fatal(a, err)
	}
	_, _, other := f.responseCall(`{"model":"public-a","input":"hello"}`, "")
	if other.Channel != second {
		t.Fatal(other)
	}
	d, _ := f.repo.Draft(context.Background())
	m := d.Config.Models[0]
	m.ChannelBindings[0], m.ChannelBindings[1] = m.ChannelBindings[1], m.ChannelBindings[0]
	_, err = f.repo.WriteModel(context.Background(), m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: m.Input()})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	body := fmt.Sprintf(`{"model":"public-a","input":"next","previous_response_id":%q}`, response.ID)
	status, raw, next := f.responseCall(body, "")
	if status != 200 || next.Channel != first.Channel || next.KeyID != first.KeyID || next.TargetID != first.TargetID || next.AssociationID != first.AssociationID {
		t.Fatal(status, raw, next, first)
	}
	d, _ = f.repo.Draft(context.Background())
	m = d.Config.Models[0]
	m.ChannelBindings = m.ChannelBindings[:1]
	_, err = f.repo.WriteModel(context.Background(), m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: m.Input()})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	status, raw, next = f.responseCall(body, "")
	if status != 409 || next.Attempts != 0 || !strings.Contains(raw, "conversation_route_changed") {
		t.Fatal(status, raw, next)
	}
}

func TestMultiChannelProtocolFilterDoesNotDistortOtherProtocolCursor(t *testing.T) {
	var count atomic.Int32
	f := responsesFixture(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":"resp_protocol_%d","output":[]}`, count.Add(1))
	})
	second := multiChannelFixture(t, f, domain.RoundRobin)
	ctx := context.Background()
	d, _ := f.repo.Draft(ctx)
	ch := d.Config.Channels[1]
	_, err := f.repo.WriteChannel(ctx, second, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: ch.Name, BaseURL: ch.BaseURL, Adapter: ch.Adapter, Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	for i := 0; i < 4; i++ {
		status, raw, m := f.responseCall(`{"model":"public-a","input":"hello"}`, "")
		if status != 200 || m.Channel != f.channel {
			t.Fatal(status, raw, m)
		}
	}
	// Return Chat to a plain Chat handler, preserving the shared selectors.
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.e.Chat(w, r, "upstream-a") }))
	counts := map[string]int{}
	for i := 0; i < 4; i++ {
		status, raw, m := f.call(`{"model":"public-a","messages":[]}`, nil)
		if status != 200 {
			t.Fatal(status, string(raw))
		}
		counts[m.Channel]++
	}
	if counts[f.channel] != 2 || counts[second] != 2 {
		t.Fatal(counts)
	}
}
