package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestChannelCascadeRetainsModelsHistoryAndReattaches(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres-two-nodes"} {
		t.Run(backend, func(t *testing.T) {
			var f, other *entityFixture
			if backend == "sqlite" {
				f = entitySetup(t)
				other = f
			} else {
				f, other = failoverPGNodes(t)
			}
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.WriteString(w, `{"choices":[{"message":{"content":"restored"}}]}`)
			}))
			defer ds.Close()
			a, keys := f.toolChannel(ds.URL)
			b, _ := f.toolChannel(ds.URL)
			// B covers Chat only: removing A must not silently erase Responses support.
			ch := channelInput()
			ch.BaseURL = ds.URL
			ch.Protocols = []domain.Protocol{domain.Chat}
			f.call("PATCH", "channels/"+b, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: ch}, 200, nil)
			sole := f.model(a, "cascade-sole")
			multi := f.model(a, "cascade-multi")
			in := multi.Input()
			in.ChannelID = ""
			in.Routes = nil
			in.RoutingStrategy = ""
			in.Protocols = []domain.Protocol{domain.Chat, domain.Responses}
			in.ChannelStrategy = domain.Weighted
			ba := multi.Bindings()[0].Clone()
			ba.Weight = 7
			in.ChannelBindings = []domain.ModelChannel{ba, {ChannelID: b, Enabled: true, Weight: 3, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "keep", Enabled: true, Weight: 1}}}}
			f.call("PATCH", "models/"+multi.ID, domain.ModelWrite{DraftRevision: f.draft().Revision, ModelInput: in}, 200, nil)
			f.publish()
			before := f.live()
			// A genuinely unpublished change must survive a live cascade.
			ch.Name = "pending-only-name"
			f.call("PATCH", "channels/"+b, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: ch}, 200, nil)
			pending := f.draft()
			preserved := before.Config.Models[1].Bindings()[1].Clone()
			pinned, err := f.server.snapshots.AcquireActive(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer pinned.Release()
			if f.db != nil {
				f.exec(`CREATE TRIGGER reject_cascade BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'injected cascade failure'); END`)
				f.call("DELETE", "live/channels/"+a, domain.RevisionRequest{DraftRevision: before.Revision}, 503, nil)
				if !reflect.DeepEqual(before, f.live()) {
					t.Fatal("failed delete partially committed")
				}
				f.exec(`DROP TRIGGER reject_cascade`)
			}
			var after domain.Draft
			f.call("DELETE", "live/channels/"+a, domain.RevisionRequest{DraftRevision: before.Revision}, 200, &after)
			if len(after.Config.Channels) != 1 || len(after.Config.Keys) != 2 || len(after.Config.Models) != 2 || !reflect.DeepEqual(after.Config.Prices, before.Config.Prices) {
				t.Fatal("cascade lost unrelated config")
			}
			var page domain.KeyPage
			f.call("GET", "live/keys?limit=100", nil, 200, &page)
			if len(page.Items) != 2 {
				t.Fatal("deleted keys still listed")
			}
			if !reflect.DeepEqual(other.live(), after) {
				t.Fatal("other node stale")
			}
			m := after.Config.Models[0]
			if m.ID != sole.ID || len(m.Bindings()) != 0 || !m.RoutingIncomplete || !reflect.DeepEqual(m.RoutingPolicy, sole.RoutingPolicy) {
				t.Fatal("sole model not retained")
			}
			m = after.Config.Models[1]
			if !reflect.DeepEqual(m.Bindings(), []domain.ModelChannel{preserved}) || !reflect.DeepEqual(m.Protocols, in.Protocols) || !m.RoutingIncomplete || m.ChannelStrategy != domain.Weighted {
				t.Fatal("partial coverage or identity changed")
			}
			if err := domain.ValidateConfig(after.Config, 86400); err != nil {
				t.Fatalf("invalid retained config: %#v", err)
			}
			for _, key := range keys {
				if _, err := other.repo.ResolveSecret(context.Background(), key, a); err != nil {
					t.Fatal("retained credential lost", err)
				}
			}
			if !reflect.DeepEqual(pending.Config, f.draft().Config) || pinned.Snapshot.Version() != before.BaseVersionID {
				t.Fatal("pending or pinned history modified")
			}
			// Immutable release API remains readable after detachment.
			f.call("GET", "live/releases/"+strconv.Itoa(int(before.BaseVersionID)), nil, 200, nil)
			probe := func(id string, p domain.Protocol, success bool) {
				t.Helper()
				var out domain.ProbeResult
				f.call("POST", "live/models/"+id+"/probe", domain.ModelProbeRequest{ConfigSource: "published", ExpectedActiveVersion: f.live().BaseVersionID, Protocol: p, Prompt: "test"}, 200, &out)
				if out.Success != success {
					t.Fatal("probe availability", out)
				}
			}
			probe(sole.ID, domain.Chat, false)
			probe(multi.ID, domain.Responses, false)
			request, _ := http.NewRequest("POST", other.http.URL+"/v1/chat/completions", bytes.NewBufferString(`{"model":"cascade-sole","messages":[{"role":"user","content":"test"}]}`))
			request.Header.Set("Authorization", "Bearer "+other.server.config.Auth.UpstreamKeys[0].Value)
			response, err := other.http.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode != 503 {
				t.Fatal("unbound inference status", response.StatusCode)
			}
			if calls.Load() != 0 {
				t.Fatal("unbound route called downstream")
			}
			probe(multi.ID, domain.Chat, true)
			// Public metadata remains editable while unbound; new models cannot opt in.
			edit := after.Config.Models[0].Input()
			alias := "retained alias"
			edit.DisplayName = &alias
			f.call("PATCH", "live/models/"+sole.ID, domain.ModelWrite{DraftRevision: after.Revision, ModelInput: edit}, 200, &after)
			f.call("POST", "live/models", map[string]any{"draft_revision": after.Revision, "public_name": "forged-unbound", "protocols": []string{"openai_chat"}, "routing_incomplete": true}, 400, nil)
			rev := after.Revision
			after = domain.Draft{} // Decode a fresh response: false markers are omitted from JSON.
			f.call("POST", "live/models", attachment(rev, sole.PublicName, b, "restored"), 200, &after)
			if after.Config.Models[0].RoutingIncomplete || after.Config.Models[0].ID != sole.ID || after.Config.Models[0].DisplayName != alias || !reflect.DeepEqual(after.Config.Prices, before.Config.Prices) {
				t.Fatalf("reattachment replaced public config: incomplete=%v id=%v alias=%q prices=%v", after.Config.Models[0].RoutingIncomplete, after.Config.Models[0].ID == sole.ID, after.Config.Models[0].DisplayName, reflect.DeepEqual(after.Config.Prices, before.Config.Prices))
			}
			probe(sole.ID, domain.Chat, true)
			// Restoring recovers bindings and credentials; a reintroduced channel gets a fresh Responses identity.
			rev = after.Revision
			after = domain.Draft{}
			f.call("POST", "live/history/restore", map[string]any{"expected_version": rev, "source_version": before.BaseVersionID}, 200, &after)
			if after.Config.Channels[0].RouteIdentityID == before.Config.Channels[0].RouteIdentityID {
				t.Fatal("restore reused removed channel identity")
			}
			after.Config.Channels[0].RouteIdentityID = before.Config.Channels[0].RouteIdentityID
			if !reflect.DeepEqual(after.Config, before.Config) {
				t.Fatalf("restore changed original config: %#v", domain.Differences(before.Config, after.Config))
			}
		})
	}
}

func TestChannelCascadeConcurrentAppendCAS(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres-two-nodes"} {
		t.Run(backend, func(t *testing.T) {
			var a, b *entityFixture
			if backend == "sqlite" {
				a = entitySetup(t)
				b = a
			} else {
				a, b = failoverPGNodes(t)
			}
			ch := a.channel()
			a.importKey(ch, "single", "cascade-cas-secret")
			m := a.model(ch, "cascade-cas")
			a.publish()
			before := a.live()
			type mutation struct {
				node         *entityFixture
				method, path string
				body         any
			}
			changes := []mutation{{a, "DELETE", "channels/" + ch, domain.RevisionRequest{DraftRevision: before.Revision}}, {b, "POST", "models", attachment(before.Revision, m.PublicName, ch, "concurrent-added")}}
			statuses := make(chan int, 2)
			for _, change := range changes {
				go func(change mutation) {
					raw, _ := json.Marshal(change.body)
					req, _ := http.NewRequest(change.method, change.node.http.URL+"/api/admin/live/"+change.path, bytes.NewReader(raw))
					req.Header.Set("Authorization", "Bearer "+change.node.admin)
					res, err := change.node.http.Client().Do(req)
					if err != nil {
						statuses <- 0
						return
					}
					io.Copy(io.Discard, res.Body)
					res.Body.Close()
					statuses <- res.StatusCode
				}(change)
			}
			x, y := <-statuses, <-statuses
			if !((x == 200 && y == 409) || (x == 409 && y == 200)) {
				t.Fatal("CAS", x, y)
			}
			after := a.live()
			if after.Revision != before.Revision+1 {
				t.Fatal("multiple versions")
			}
			if len(after.Config.Channels) == 0 {
				if len(after.Config.Keys) != 0 || len(after.Config.Models[0].Bindings()) != 0 {
					t.Fatal("partial delete")
				}
			} else if len(after.Config.Models[0].Bindings()[0].Routes) != 3 || len(after.Config.Keys) != 1 {
				t.Fatal("lost append")
			}
		})
	}
}
