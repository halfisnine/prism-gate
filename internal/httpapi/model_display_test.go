package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// The alias is presentation metadata: old clients may omit it, an explicit empty
// value clears it, and edits must preserve the real model/routing identities.
func TestModelDisplayNameCompatibilityAndValidation(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	alias := "GPT-4o 旗舰（智能聚合）"
	req := modelRequest(t, ch, "public-display")
	req.DisplayName = &alias
	req.DraftRevision = f.draft().Revision
	var d domain.Draft
	f.call("POST", "models", req, 200, &d)
	original := d.Config.Models[0]
	if original.DisplayName != alias {
		t.Fatal("alias not persisted")
	}
	var page domain.ModelPage
	f.call("GET", "models?query="+url.QueryEscape("旗舰"), nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != original.ID {
		t.Fatal("alias search failed")
	}
	// Both the legacy and N:M inputs pass through the same persisted validation.
	for _, canonical := range []bool{false, true} {
		in := original.Input()
		if canonical {
			in.ChannelBindings = original.Bindings()
			in.ChannelID, in.RoutingStrategy, in.Routes = "", "", nil
		}
		for _, invalid := range []string{strings.Repeat("界", 81), " leading", "trailing ", "line\nbreak"} {
			bad := in
			bad.DisplayName = &invalid
			before := f.draft().Revision
			f.call("PATCH", "models/"+original.ID, domain.ModelWrite{DraftRevision: before, ModelInput: bad}, 422, nil)
			if f.draft().Revision != before {
				t.Fatal("invalid alias changed draft")
			}
		}
	}
	req.ModelInput = original.Input()
	req.DisplayName = nil
	req.DraftRevision = f.draft().Revision
	f.call("PATCH", "models/"+original.ID, req, 200, &d)
	if !reflect.DeepEqual(d.Config.Models[0], original) {
		t.Fatal("old client lost alias or identity")
	}
	empty := ""
	req.DisplayName = &empty
	req.DraftRevision = d.Revision
	d = domain.Draft{} // Decode omitempty fields into a fresh response value.
	f.call("PATCH", "models/"+original.ID, req, 200, &d)
	original.DisplayName = ""
	if !reflect.DeepEqual(d.Config.Models[0], original) {
		t.Fatal("explicit clear changed routing")
	}
}

func TestModelDisplayNamePublishAndRollback(t *testing.T) {
	f := entitySetup(t)
	ch, _ := f.toolChannel("https://never-called.example")
	m := f.model(ch, "public-stable")
	old := f.publish()
	headers := http.Header{"Authorization": {"Bearer " + f.server.config.Auth.UpstreamKeys[0].Value}}
	alias := "运营展示别名"
	req := domain.ModelWrite{DraftRevision: f.draft().Revision, ModelInput: m.Input()}
	req.DisplayName = &alias
	f.call("PATCH", "models/"+m.ID, req, 200, nil)
	live, err := activeDisplayConfig(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if live.Models[0].DisplayName != "" {
		t.Fatal("draft alias became active before publish")
	}
	current := f.publish()
	live, err = activeDisplayConfig(t, f)
	if err != nil || live.Models[0].DisplayName != alias {
		t.Fatal("published alias missing", err)
	}
	raw, _ := f.publicGet("/v1/models", headers, 200)
	pricing, _ := f.publicGet("/api/pricing", nil, 200)
	if !strings.Contains(string(raw), `"id":"public-stable"`) || strings.Contains(string(raw), alias) || strings.Contains(string(pricing), alias) {
		t.Fatal("alias replaced public billing identity")
	}
	live.Models[0].DisplayName = ""
	if !reflect.DeepEqual(live.Models[0], m) {
		t.Fatal("alias edit altered stable routing identity")
	}
	f.call("POST", "releases/rollback", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: current.VersionID, SourceVersion: old.VersionID}, 200, nil)
	live, err = activeDisplayConfig(t, f)
	if err != nil || live.Models[0].DisplayName != "" {
		t.Fatal("rollback did not restore metadata", err)
	}
}

func activeDisplayConfig(t *testing.T, f *entityFixture) (domain.BusinessConfig, error) {
	t.Helper()
	id, err := f.repo.ActiveVersion(context.Background())
	if err != nil {
		return domain.BusinessConfig{}, err
	}
	raw, err := f.repo.VersionConfig(context.Background(), domain.VersionID(id))
	if err != nil {
		return domain.BusinessConfig{}, err
	}
	return domain.DecodeConfig([]byte(raw))
}
