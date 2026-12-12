package httpapi

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func TestOriginalNameBatchDefaultsUnpricedAndNoReference(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "1"), Rows: []domain.MappingRow{{DownstreamName: "original", Action: "create", Protocols: []domain.Protocol{domain.Chat}}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || preview.Items[0].PublicName != "original" || preview.Items[0].Replacements != 0 || !reflect.DeepEqual(f.live(), d) {
		t.Fatal(preview)
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if len(d.Config.Prices) != 0 || d.Config.Models[0].ReferencePricing != nil {
		t.Fatal("default mapping enabled pricing or reference", d)
	}
}

func TestBatchFullModelReferenceEditsUseCASAndKeepSkippedTargets(t *testing.T) {
	f := entitySetup(t)
	a, b := f.channel(), f.channel()
	f.publish()
	d := f.live()
	one := *priceMoney(t, "1")
	name := "shared"
	for _, ch := range []string{a, b} {
		f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}}, 200, &d)
		f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"native","quota_type":1,"model_price":2,"enable_groups":["default"]}]}`}, 200, nil)
	}
	f.call("POST", "live/models", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: name, Protocols: []domain.Protocol{domain.Chat}, ChannelBindings: []domain.ModelChannel{{ChannelID: a, Enabled: true, Weight: 3, RoutingStrategy: domain.Weighted, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 7}}}, {ChannelID: b, Enabled: true, Weight: 4, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 9}}}}}}, 200, &d)
	m := freezeBatchModel(t, d.Config.Models[0])
	ref := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: one, Targets: []domain.ReferenceTarget{}}
	for _, binding := range m.Bindings() {
		ref.Targets = append(ref.Targets, domain.ReferenceTarget{AssociationID: binding.ID, TargetID: binding.Routes[0].ID, Enabled: true, Weight: one})
	}
	f.call("PUT", "live/models/"+m.ID+"/reference", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: ref}, 200, &d)
	edits := []domain.ReferenceTargetEdit{{ChannelID: b, DownstreamName: "native", Enabled: true, Weight: *priceMoney(t, "0.5")}}
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: a, BillingType: domain.RequestBilling, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native", PublicName: &name, Action: "skip"}, {DownstreamName: "added", PublicName: &name, Action: "append", Protocols: []domain.Protocol{domain.Chat}}}, Groups: []domain.MappingGroup{{PublicName: name, ReferenceTargets: edits}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if preview.Groups[0].Basis.Targets[2].Weight.String() != "0.5" {
		t.Fatal(preview)
	}
	for _, invalid := range []domain.ReferenceTargetEdit{{ChannelID: a, DownstreamName: "native", Weight: one}, {ChannelID: b, DownstreamName: "absent", Weight: one}, {ChannelID: b, DownstreamName: "native", Weight: domain.Money(1)}} {
		bad := req
		bad.Groups = []domain.MappingGroup{{PublicName: name, ReferenceTargets: []domain.ReferenceTargetEdit{invalid}}}
		f.call("POST", "live/models/batch-mapping/preview", bad, 422, nil)
		if !reflect.DeepEqual(f.live(), d) {
			t.Fatal("invalid edit partially persisted")
		}
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	// Reference edits participate in the preview digest, like mappings and rules.
	bad := req
	bad.Groups = []domain.MappingGroup{{PublicName: name, ReferenceTargets: []domain.ReferenceTargetEdit{{ChannelID: b, DownstreamName: "native", Enabled: false, Weight: one}}}}
	f.call("POST", "live/models/batch-mapping/apply", bad, 409, nil)
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	got := d.Config.Models[0]
	if !reflect.DeepEqual(got.Bindings()[0].Routes[0], m.Bindings()[0].Routes[0]) || got.Bindings()[0].ID != m.Bindings()[0].ID || got.Bindings()[0].Weight != 3 || !reflect.DeepEqual(got.Bindings()[1], m.Bindings()[1]) {
		t.Fatal("price reference edit changed routing", got)
	}
	if got.ReferencePricing.Targets[0].Weight != one || !got.ReferencePricing.Targets[0].Enabled || got.ReferencePricing.Targets[1].Weight.String() != "0.5" {
		t.Fatal("skipped or other-channel reference wrong", got)
	}
	// Existing-model batch supports full target selection without a mapping write.
	formal := domain.FormalBatchRequest{DraftRevision: d.Revision, Rows: []domain.FormalBatchRow{{ModelID: m.ID, ReferenceTargets: []domain.ReferenceTargetEdit{{ChannelID: a, DownstreamName: "native", Enabled: false, Weight: one}}}}}
	preview = domain.MappingBatchResult{}
	f.call("POST", "live/prices/reference-batch/preview", formal, 200, &preview)
	formal.Snapshots = preview.Snapshots
	formal.PreviewToken = preview.PreviewToken
	modified := formal
	modified.Rows = []domain.FormalBatchRow{{ModelID: m.ID, ReferenceTargets: edits}}
	f.call("POST", "live/prices/reference-batch/apply", modified, 409, nil)
	f.call("POST", "live/prices/reference-batch/apply", formal, 200, &d)
	if d.Config.Models[0].ReferencePricing.Targets[0].Enabled || d.Config.Models[0].ReferencePricing.Targets[1].Weight.String() != "0.5" {
		t.Fatal(d.Config.Models[0])
	}
}
