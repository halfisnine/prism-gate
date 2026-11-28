package httpapi

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
)

func TestRoutingPolicyRealManagementDefaultsConflictsAndActivationGuard(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	req := modelRequest(t, ch, "routing-new")
	req.RoutingPolicy = nil
	req.DraftRevision = f.draft().Revision
	var d domain.Draft
	f.call("POST", "models", req, 200, &d)
	m := d.Config.Models[0]
	if !reflect.DeepEqual(m.RoutingPolicy, domain.DefaultRoutingPolicy()) {
		t.Fatal("missing new model defaults")
	}
	policy := m.RoutingPolicy.Clone()
	policy.MaxCalls.Max = 4
	policy.TotalSeconds = 1200
	in := m.Input()
	in.RoutingPolicy = policy
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in}, 200, &d)
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision - 1, ModelInput: in}, 409, nil)
	in = d.Config.Models[0].Input()
	in.RoutingPolicy = nil
	in.PublicName = "renamed-policy"
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in}, 200, &d)
	if !reflect.DeepEqual(d.Config.Models[0].RoutingPolicy, policy) {
		t.Fatal("old client reset budget")
	}
	if active, err := f.repo.ActiveVersion(context.Background()); err != nil || active != 1 {
		t.Fatal("draft reached traffic")
	}
	pub := domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1}
	if body := f.call("POST", "draft/publish", pub, 503, nil); !strings.Contains(body, "failover_not_supported") {
		t.Fatal(body)
	}
	if f.draft().Revision != d.Revision {
		t.Fatal("failed publish changed draft")
	}
	var diff domain.DraftDifference
	f.call("GET", "draft/diff?values=1", nil, 200, &diff)
	found := false
	for _, item := range diff.Changes {
		for _, field := range item.Fields {
			found = found || field == "routing_policy"
		}
	}
	if !found {
		t.Fatal("policy absent from diff")
	}
	var wire map[string]any
	b, _ := json.Marshal(domain.ModelWrite{DraftRevision: d.Revision, ModelInput: d.Config.Models[0].Input()})
	_ = json.Unmarshal(b, &wire)
	for _, bad := range []any{nil, map[string]any{"mode": "legacy", "total_seconds": 0}, map[string]any{"mode": "failover"}} {
		wire["routing_policy"] = bad
		f.call("PATCH", "models/"+m.ID, wire, 422, nil)
		if f.draft().Revision != d.Revision {
			t.Fatal("invalid request wrote draft")
		}
	}
	policy.TotalSeconds = 3601
	in.RoutingPolicy = policy
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in}, 422, nil)
	in.RoutingPolicy = domain.LegacyRoutingPolicy()
	in.PublicName = "legacy-policy"
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: in}, 200, &d)
	f.publish()
}

func TestRoutingExhaustionPreviewIgnoresChannelRules(t *testing.T) {
	f := entitySetup(t)
	for _, enabled := range []bool{true, false} {
		global := domain.DefaultErrorRules()
		global[len(global)-1].Enabled = enabled
		global[len(global)-1].Response.Message = "global exhaustion"
		channel := []domain.ErrorRule{domain.RoutingExhaustedRule("channel_exhaustion")}
		channel[0].Response.Message = "wrong channel message"
		var result finalerror.Result
		f.call("POST", "error-rules/preview", finalerror.PreviewRequest{Protocol: domain.Chat, Global: global, Channel: channel, Error: finalerror.Error{Source: "local", LocalReason: "routing_exhausted"}}, 200, &result)
		if result.Status != 503 || !strings.Contains(result.Body, "model_unavailable") || strings.Contains(result.Body, "wrong channel") {
			t.Fatal(result)
		}
		if enabled && !strings.Contains(result.Body, "global exhaustion") || !enabled && !strings.Contains(result.Body, "当前模型暂时不可用") {
			t.Fatal(result)
		}
	}
}
