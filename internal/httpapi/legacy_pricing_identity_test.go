package httpapi

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLegacyPricingIdentityAcrossReadsAndCanonicalEdit(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	req := modelRequest(t, ch, "legacy-pricing-identity")
	req.DraftRevision = d.Revision
	f.call("POST", "live/models", req, 200, &d)
	m := d.Config.Models[0]
	want := domain.LegacyAssociationID(m.ID, ch)
	if m.LegacyAssociationID != want || len(m.ChannelBindings) != 0 || f.live().Config.Models[0].LegacyAssociationID != want {
		t.Fatal("create/read did not expose the canonical legacy identity")
	}
	rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "2"), Targets: []domain.ReferenceTarget{{AssociationID: m.LegacyAssociationID, TargetID: m.Routes[0].ID, Enabled: true, Weight: *priceMoney(t, "0.123456")}}}
	pricing := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}
	f.call("PUT", "live/models/"+m.ID+"/reference", pricing, 200, &d)
	if d.Config.Models[0].LegacyAssociationID != want || !reflect.DeepEqual(d.Config.Models[0].ReferencePricing, &rule) {
		t.Fatal("reference save lost legacy identity or rule")
	}
	before := f.live()
	invalid := pricing
	invalid.DraftRevision = d.Revision
	invalid.Reference.Targets = append([]domain.ReferenceTarget{}, rule.Targets...)
	invalid.Reference.Targets[0].AssociationID = ""
	f.call("POST", "live/models/"+m.ID+"/reference/preview", invalid, 422, nil)
	invalid.Reference.Targets[0].AssociationID = "assoc_foreign"
	f.call("PUT", "live/models/"+m.ID+"/reference", invalid, 422, nil)
	if !reflect.DeepEqual(before, f.live()) {
		t.Fatal("invalid identity changed configuration")
	}
	// Read-only metadata cannot be supplied through model writes.
	raw, _ := json.Marshal(req)
	var write map[string]any
	json.Unmarshal(raw, &write)
	write["draft_revision"] = d.Revision
	write["legacy_association_id"] = "assoc_forged"
	f.call("PATCH", "live/models/"+m.ID, write, 400, nil)
	// Editing a legacy model in the canonical UI must preserve all reference IDs.
	edit := domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: m.Input()}
	edit.ChannelID = ""
	edit.RoutingStrategy = ""
	edit.Routes = []domain.TargetRoute{}
	edit.ChannelBindings = m.Bindings()
	d = domain.Draft{}
	f.call("PATCH", "live/models/"+m.ID, edit, 200, &d)
	next := d.Config.Models[0]
	if next.LegacyAssociationID != "" || next.ChannelBindings[0].ID != want || next.RepricingRequired || !reflect.DeepEqual(next.ReferencePricing, &rule) {
		t.Fatal("canonical edit changed stable identity or reference rule")
	}
	if !reflect.DeepEqual(before.Config.Prices, d.Config.Prices) {
		t.Fatal("mapping edit changed formal prices")
	}
}
