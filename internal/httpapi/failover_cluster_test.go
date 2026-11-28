package httpapi

import (
	"context"
	"encoding/json"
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

func TestFailoverTwoPGNodesShareStateBudgetAndAffinity(t *testing.T) {
	var quota atomic.Bool
	quota.Store(true)
	var n atomic.Int32
	var mu sync.Mutex
	used := map[string]string{}
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seq := n.Add(1)
		key := r.Header.Get("Authorization")
		var body map[string]json.RawMessage
		json.NewDecoder(r.Body).Decode(&body)
		if quota.Load() && strings.HasPrefix(key, "Bearer A") {
			w.WriteHeader(403)
			io.WriteString(w, quotaLogError)
			return
		}
		if r.URL.Path == "/v1/responses" {
			id := fmt.Sprintf("resp_pg_joint_%d", seq)
			mu.Lock()
			used[id] = key
			mu.Unlock()
			fmt.Fprintf(w, `{"id":%q,"output":[]}`, id)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer ds.Close()
	a, b := failoverPGNodes(t)
	ca, _ := configureLoggedFailover(t, a, ds.URL)
	// The second independently cached Server sees publication and exhausted Keys.
	if status, raw := a.loggedCall(`{"model":"failover-logged"}`); status != 200 {
		t.Fatal(status, raw)
	}
	if status, raw := b.loggedCall(`{"model":"failover-logged"}`); status != 200 {
		t.Fatal(status, raw)
	}
	keys, err := b.repo.Keys(context.Background(), ca, "", "", domain.PageQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys.Items {
		if k.Enabled {
			t.Fatal("node B did not see quota disable", k)
		}
	}
	quota.Store(false)
	first := keys.Items[0]
	b.call("POST", "keys/state", domain.StateWrite{Enabled: true, Items: []domain.StateItem{{KeyID: first.ID, ExpectedRevision: first.StateRevision}}}, 200, nil)
	// Use Responses on both nodes with a common model/version, preserving route identity.
	d := a.draft()
	for i := range d.Config.Channels {
		ch := d.Config.Channels[i]
		input := channelInput()
		input.Name = ch.Name
		input.BaseURL = ch.BaseURL
		input.Protocols = []domain.Protocol{domain.Chat, domain.Responses}
		a.call("PATCH", "channels/"+ch.ID, domain.ChannelWrite{DraftRevision: a.draft().Revision, ChannelInput: input}, 200, nil)
	}
	m := a.draft().Config.Models[0]
	in := m.Input()
	in.Protocols = []domain.Protocol{domain.Chat, domain.Responses}
	a.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: a.draft().Revision, ModelInput: in}, 200, nil)
	a.publish()
	native := func(f *entityFixture, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", f.http.URL+"/v1/responses", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
		res, err := f.http.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	status, raw := native(a, `{"model":"failover-logged","input":"hello"}`)
	if status != 200 {
		t.Fatal(status, raw)
	}
	var created struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(raw), &created)
	original, err := b.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash(created.ID), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, raw = native(b, fmt.Sprintf(`{"model":"failover-logged","input":"next","previous_response_id":%q}`, created.ID))
	if status != 200 {
		t.Fatal(status, raw)
	}
	var continued struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(raw), &continued)
	next, err := a.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash(continued.ID), time.Now())
	if err != nil || next.KeyID != original.KeyID || next.ChannelID != original.ChannelID || next.TargetID != original.TargetID || next.AssociationID != original.AssociationID {
		t.Fatal(original, next, err)
	}
	mu.Lock()
	same := used[created.ID] == used[continued.ID]
	mu.Unlock()
	if !same {
		t.Fatal("actual auth changed")
	}
	// A new model budget published on A is visible through B's actual snapshot.
	d = a.draft()
	in = d.Config.Models[0].Input()
	in.RoutingPolicy.MaxCalls.Max = 1
	a.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in}, 200, nil)
	a.publish()
	quota.Store(true)
	_, _ = b.loggedCall(`{"model":"failover-logged"}`)
	page := b.waitLogs(5)
	found := false
	for _, r := range page.Items {
		if r.RoutingPolicy != nil && r.RoutingPolicy.MaxCalls.Max == 1 {
			found = true
			if r.Attempts > 1 {
				t.Fatal(r)
			}
		}
	}
	if !found {
		t.Fatal("B did not use published budget")
	}
	// Both database client pools unavailable: neither instance dispatches to another channel.
	before := n.Load()
	a.repo.Close()
	b.repo.Close()
	for _, f := range []*entityFixture{a, b} {
		if status, _ := f.loggedCall(`{"model":"failover-logged"}`); status != 503 {
			t.Fatal(status)
		}
	}
	if n.Load() != before {
		t.Fatal("database-unavailable fail-open")
	}
}
