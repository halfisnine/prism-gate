package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestPriorityTargetsImmediateCandidatePersistenceLogsAndRestore(t *testing.T) {
	calls := []string{}
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var b map[string]json.RawMessage
		json.Unmarshal(raw, &b)
		var name string
		json.Unmarshal(b["model"], &name)
		calls = append(calls, name)
		if strings.HasPrefix(name, "edited-") && b["max_tokens"] != nil {
			t.Error("candidate limits retained", string(raw))
		}
		if strings.HasSuffix(name, "-one") {
			w.WriteHeader(418)
			io.WriteString(w, `{"error":{"message":"raw teapot"}}`)
			return
		}
		io.WriteString(w, `{"model":"private-model","choices":[{"message":{"content":"真实回答"}}]}`)
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, _ := f.toolChannel(ds.URL)
	m := f.model(ch, "priority-api")
	f.publish()
	before := f.live()
	n := f.count("config_versions")
	statuses := []int{418, 418}
	b := m.Bindings()[0].Clone()
	b.RoutingStrategy = domain.Priority
	b.TargetFailoverStatuses = &statuses
	b.RemoveOutputTokenLimit = true
	for i := range b.Routes {
		b.Routes[i].DownstreamName = "edited-" + b.Routes[i].DownstreamName
	}
	candidate := domain.ModelWrite{DraftRevision: before.Revision, ModelInput: domain.ModelInput{PublicName: m.PublicName, Protocols: m.Protocols, RoutingPolicy: domain.DefaultRoutingPolicy(), ChannelStrategy: domain.RoundRobin, ChannelBindings: []domain.ModelChannel{b}}}
	candidate.RoutingPolicy.MaxKeysPerChannel.Max = 1
	var result domain.ProbeResult
	f.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: before.BaseVersionID, Candidate: &candidate, Protocol: domain.Chat, Prompt: "test", MaxOutputTokens: 64}, 200, &result)
	if !result.Success || result.Attempts != 2 || result.Text != "真实回答" || len(calls) != 2 {
		t.Fatal(result, calls)
	}
	log := waitManagementLog(t, f, result.RequestID)
	if len(log.Attempts) != 2 || log.Attempts[0].RoutingAction != "next_target" || log.Attempts[0].Status != 418 || log.Attempts[0].TargetID == log.Attempts[1].TargetID || log.Attempts[0].KeyID != log.Attempts[1].KeyID {
		t.Fatal(log)
	}
	if !reflect.DeepEqual(before, f.live()) || f.count("config_versions") != n {
		t.Fatal("candidate persisted")
	}
	f.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "published", ExpectedActiveVersion: before.BaseVersionID, Protocol: domain.Chat, Prompt: "test"}, 200, &result)
	if result.Success || result.Attempts != 1 {
		t.Fatal("published used candidate", result)
	}
	// Saving normalizes duplicates and immediately activates the association options.
	var saved domain.Draft
	f.call("PATCH", "live/models/"+m.ID, candidate, 200, &saved)
	binding := saved.Config.Models[0].ChannelBindings[0]
	if binding.TargetFailoverStatuses == nil || !reflect.DeepEqual(*binding.TargetFailoverStatuses, []int{418}) || !binding.RemoveOutputTokenLimit || binding.ID != b.ID {
		t.Fatal(binding)
	}
	f.call("PATCH", "live/models/"+m.ID, candidate, 409, nil)
	// Invalid status does not create a version or overwrite the saved association.
	invalid := []int{200}
	candidate.DraftRevision = saved.Revision
	candidate.ChannelBindings[0].TargetFailoverStatuses = &invalid
	f.call("PATCH", "live/models/"+m.ID, candidate, 422, nil)
	if !reflect.DeepEqual(saved, f.live()) {
		t.Fatal("invalid config persisted")
	}
	// Explicit empty survives persistence and disables target status switching.
	empty := []int{}
	candidate.ChannelBindings[0].TargetFailoverStatuses = &empty
	var cleared domain.Draft
	f.call("PATCH", "live/models/"+m.ID, candidate, 200, &cleared)
	if cleared.Config.Models[0].ChannelBindings[0].TargetFailoverStatuses == nil || len(*cleared.Config.Models[0].ChannelBindings[0].TargetFailoverStatuses) != 0 {
		t.Fatal("empty lost")
	}
	f.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "published", ExpectedActiveVersion: cleared.BaseVersionID, Protocol: domain.Chat, Prompt: "test"}, 200, &result)
	if result.Success || result.Attempts != 1 {
		t.Fatal(result)
	}
	var restored domain.Draft
	f.call("POST", "live/history/restore", map[string]any{"expected_version": cleared.Revision, "source_version": saved.BaseVersionID}, 200, &restored)
	if !reflect.DeepEqual(restored.Config.Models[0].ChannelBindings, saved.Config.Models[0].ChannelBindings) {
		t.Fatal("restore lost association options", restored)
	}
}

func TestPriorityTargetsPostgresSharedActivationAndStaleCandidate(t *testing.T) {
	calls := 0
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var b struct{ Model string }
		json.NewDecoder(r.Body).Decode(&b)
		if strings.HasSuffix(b.Model, "-one") {
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, `{"model":"private","choices":[{"message":{"content":"shared"}}]}`)
	}))
	defer ds.Close()
	a, b := failoverPGNodes(t)
	ch, _ := a.toolChannel(ds.URL)
	m := a.model(ch, "shared-priority")
	a.publish()
	before := a.live()
	binding := m.Bindings()[0].Clone()
	binding.RoutingStrategy = domain.Priority
	binding.RemoveOutputTokenLimit = true
	in := domain.ModelWrite{DraftRevision: before.Revision, ModelInput: domain.ModelInput{PublicName: m.PublicName, Protocols: m.Protocols, RoutingPolicy: domain.DefaultRoutingPolicy(), ChannelStrategy: domain.RoundRobin, ChannelBindings: []domain.ModelChannel{binding}}}
	in.RoutingPolicy.MaxKeysPerChannel.Max = 1
	var saved domain.Draft
	a.call("PATCH", "live/models/"+m.ID, in, 200, &saved)
	var observed domain.Draft
	b.call("GET", "live/draft", nil, 200, &observed)
	if !reflect.DeepEqual(saved, observed) {
		t.Fatal("shared config mismatch")
	}
	var result domain.ProbeResult
	b.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "published", ExpectedActiveVersion: saved.BaseVersionID, Protocol: domain.Chat, Prompt: "test"}, 200, &result)
	if !result.Success || result.Attempts != 2 || calls != 2 {
		t.Fatal(result, calls)
	}
	detail := waitManagementLog(t, a, result.RequestID)
	if len(detail.Attempts) != 2 || detail.Attempts[0].RoutingAction != "next_target" {
		t.Fatal(detail)
	}
	b.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: before.BaseVersionID, Candidate: &in, Protocol: domain.Chat, Prompt: "test"}, 409, nil)
	if calls != 2 {
		t.Fatal("stale candidate called provider")
	}
}
