package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func attachment(revision domain.DraftRevision, name, channel, target string) domain.ModelWrite {
	return domain.ModelWrite{DraftRevision: revision, AppendOnly: true, ModelInput: domain.ModelInput{PublicName: name, Protocols: []domain.Protocol{domain.Chat}, ChannelBindings: []domain.ModelChannel{{ChannelID: channel, Enabled: true, Weight: 99, RoutingStrategy: domain.Weighted, Routes: []domain.TargetRoute{{DownstreamName: target, Enabled: true, Weight: 99}}}}}}
}

func TestModelAppendPreservesFirstConfigAllStrategiesAndCandidateIdentity(t *testing.T) {
	for _, strategy := range []domain.RoutingStrategy{domain.RoundRobin, domain.Weighted, domain.Priority} {
		t.Run(string(strategy), func(t *testing.T) {
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Model string }
				json.NewDecoder(r.Body).Decode(&body)
				fmt.Fprintf(w, `{"model":%q,"choices":[{"message":{"content":%q}}]}`, body.Model, body.Model)
			}))
			defer ds.Close()
			f := entitySetup(t)
			a, _ := f.toolChannel(ds.URL)
			b, _ := f.toolChannel(ds.URL)
			first := f.model(a, "append-public")
			f.model(a, "other-last-model") // A merge candidate must not test the last model instead.
			f.publish()
			in := first.Input()
			binding := first.Bindings()[0].Clone()
			binding.RoutingStrategy = strategy
			binding.Weight = 7
			binding.Routes[1].Enabled = false
			in.ChannelID, in.RoutingStrategy, in.Routes = "", "", nil
			in.ChannelBindings, in.ChannelStrategy = []domain.ModelChannel{binding}, domain.Weighted
			in.RoutingPolicy = domain.DefaultRoutingPolicy()
			alias := "first alias"
			in.DisplayName = &alias
			var original domain.Draft
			f.call("PATCH", "live/models/"+first.ID, domain.ModelWrite{DraftRevision: f.live().Revision, ModelInput: in}, 200, &original)
			first = original.Config.Models[0]
			req := attachment(original.Revision, first.PublicName, b, "added-target")
			// Deliberately conflicting shared fields are ignored by append, including pricing.
			wrong := "must not replace alias"
			req.DisplayName = &wrong
			req.Protocols = []domain.Protocol{domain.Gemini}
			req.RoutingPolicy = domain.LegacyRoutingPolicy()
			req.Price = &domain.PriceInput{BillingType: domain.RequestBilling, PerRequest: priceMoney(t, "99")}
			var probe domain.ProbeResult
			f.call("POST", "live/models/new/probe", domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: original.BaseVersionID, Candidate: &req, Protocol: domain.Chat, Prompt: "test"}, 200, &probe)
			if !probe.Success || strings.Contains(probe.Text, "other-last-model") || !strings.Contains(probe.Text, first.PublicName) || !reflect.DeepEqual(f.live(), original) {
				t.Fatal("candidate used wrong model or persisted", probe)
			}
			var merged domain.Draft
			f.call("POST", "live/models", req, 200, &merged)
			m := merged.Config.Models[0]
			if len(merged.Config.Models) != 2 || m.ID != first.ID || m.DisplayName != first.DisplayName || !reflect.DeepEqual(m.Protocols, first.Protocols) || !reflect.DeepEqual(m.RoutingPolicy, first.RoutingPolicy) || m.ChannelStrategy != first.ChannelStrategy || !reflect.DeepEqual(merged.Config.Prices, original.Config.Prices) || !reflect.DeepEqual(m.Bindings()[0], first.Bindings()[0]) {
				t.Fatal("first settings replaced", m)
			}
			added := m.Bindings()[1]
			if added.Weight != 1 || added.RoutingStrategy != domain.RoundRobin || added.Routes[0].Weight != 1 || added.ID == "" || added.Routes[0].ID == "" {
				t.Fatal(added)
			}
			// Duplicate disabled target stays disabled and retains its weight and ID.
			req = attachment(merged.Revision, m.PublicName, a, first.Bindings()[0].Routes[1].DownstreamName)
			f.call("POST", "live/models", req, 200, &merged)
			if !reflect.DeepEqual(merged.Config.Models[0], m) || merged.Revision != req.DraftRevision {
				t.Fatal("duplicate mutated configuration")
			}
			req = attachment(merged.Revision, m.PublicName, a, "appended-last")
			f.call("POST", "live/models", req, 200, &merged)
			group := merged.Config.Models[0].Bindings()[0]
			if group.RoutingStrategy != strategy || group.Weight != binding.Weight || group.ID != binding.ID || len(group.Routes) != 3 || group.Routes[2].DownstreamName != "appended-last" || group.Routes[2].Weight != 1 || !reflect.DeepEqual(group.Routes[:2], binding.Routes) {
				t.Fatal("group strategy/order changed", group)
			}
			f.call("POST", "live/models", req, 409, nil)
			before := f.live()
			req = attachment(before.Revision, m.PublicName, "missing-channel", "bad")
			f.call("POST", "live/models", req, 422, nil)
			if !reflect.DeepEqual(before, f.live()) {
				t.Fatal("invalid append partially committed")
			}
			req = attachment(before.Revision, m.PublicName, a, "foreign")
			req.ChannelBindings[0].Routes[0].ID = binding.Routes[0].ID
			f.call("POST", "live/models", req, 422, nil)
			// Append must not undo an explicitly disabled channel association either.
			in = before.Config.Models[0].Input()
			in.ChannelBindings[1].Enabled = false
			f.call("PATCH", "live/models/"+m.ID, domain.ModelWrite{DraftRevision: before.Revision, ModelInput: in}, 200, &before)
			disabled := before.Config.Models[0].Bindings()[1].Clone()
			req = attachment(before.Revision, m.PublicName, b, "disabled-channel-addition")
			f.call("POST", "live/models", req, 200, &merged)
			kept := merged.Config.Models[0].Bindings()[1]
			if kept.Enabled || kept.ID != disabled.ID || !reflect.DeepEqual(kept.Routes[:1], disabled.Routes) || len(kept.Routes) != 2 {
				t.Fatal("append re-enabled or replaced disabled association", kept)
			}
			before = f.live()
			// Similar names and display aliases are not merge keys.
			req = modelRequest(t, b, "APPEND-public")
			req.AppendOnly, req.DraftRevision, req.Price = true, before.Revision, nil
			f.call("POST", "live/models", req, 200, &merged)
			if len(merged.Config.Models) != 3 || len(merged.Config.Prices) != len(before.Config.Prices) {
				t.Fatal("case-insensitive merge or invented price")
			}
		})
	}
}

func TestModelAppendLegacyIdentityAndExplicitEditBoundary(t *testing.T) {
	f := entitySetup(t)
	a, b := f.channel(), f.channel()
	m := f.model(a, "legacy-append")
	if len(m.ChannelBindings) != 0 {
		t.Fatal("fixture must cover a pre-N:M model")
	}
	f.publish()
	before := f.live()
	request := attachment(before.Revision, m.PublicName, b, "new-channel-target")
	var after domain.Draft
	f.call("POST", "live/models", request, 200, &after)
	if after.Config.Models[0].ID != m.ID || !reflect.DeepEqual(after.Config.Models[0].Bindings()[0], m.Bindings()[0]) || !reflect.DeepEqual(after.Config.Models[0].RoutingPolicy, m.RoutingPolicy) {
		t.Fatal("legacy routing identity or policy changed")
	}
	request.DraftRevision = after.Revision
	// The ordinary create endpoint still rejects duplicates unless append is explicit.
	request.AppendOnly = false
	f.call("POST", "live/models", request, 422, nil)
	request.AppendOnly = true
	f.call("PATCH", "live/models/"+m.ID, request, 422, nil)
	if !reflect.DeepEqual(f.live(), after) {
		t.Fatal("rejected write changed live state")
	}
}

func TestModelAppendConcurrentCASNoLostTargets(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { f := entitySetup(t); appendCASContract(t, f, f) })
	t.Run("postgres-two-nodes", func(t *testing.T) { a, b := failoverPGNodes(t); appendCASContract(t, a, b) })
}

func appendCASContract(t *testing.T, a, b *entityFixture) {
	ch := a.channel()
	m := a.model(ch, "append-concurrent")
	a.publish()
	before := a.live()
	requests := []domain.ModelWrite{attachment(before.Revision, m.PublicName, ch, "parallel-a"), attachment(before.Revision, m.PublicName, ch, "parallel-b")}
	type result struct{ index, status int }
	results := make(chan result, 2)
	for i, node := range []*entityFixture{a, b} {
		go func(i int, node *entityFixture) {
			raw, _ := json.Marshal(requests[i])
			req, _ := http.NewRequest("POST", node.http.URL+"/api/admin/live/models", bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+node.admin)
			res, err := node.http.Client().Do(req)
			if err != nil {
				results <- result{i, 0}
				return
			}
			res.Body.Close()
			results <- result{i, res.StatusCode}
		}(i, node)
	}
	loser, successes := -1, 0
	for range requests {
		r := <-results
		if r.status == 200 {
			successes++
		} else if r.status == 409 {
			loser = r.index
		} else {
			t.Fatal(r)
		}
	}
	if successes != 1 || loser < 0 {
		t.Fatal("CAS did not serialize", successes, loser)
	}
	requests[loser].DraftRevision = a.live().Revision
	a.call("POST", "live/models", requests[loser], 200, nil)
	after := b.live()
	if len(after.Config.Models) != 1 || after.Config.Models[0].ID != m.ID || len(after.Config.Models[0].Bindings()[0].Routes) != 4 || !reflect.DeepEqual(after.Config.Prices, before.Config.Prices) {
		t.Fatal("lost append or changed first config", after)
	}
}
