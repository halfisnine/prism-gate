package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func TestBatchGroupsMergeAllTargetsBeforePricingAndKeepSkippedReferences(t *testing.T) {
	f := entitySetup(t)
	a, b := f.channel(), f.channel()
	f.publish()
	d := f.live()
	one := *priceMoney(t, "1")
	billing := domain.RequestBilling
	for _, ch := range []string{a, b} {
		f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}}, 200, &d)
		f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"native-a","quota_type":1,"model_price":1,"enable_groups":["default"]},{"model_name":"native-b","quota_type":1,"model_price":3,"enable_groups":["default"]},{"model_name":"hidden","quota_type":1,"model_price":5,"enable_groups":["default"]}]}`}, 200, nil)
	}
	f.call("POST", "live/models", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: "shared", Protocols: []domain.Protocol{domain.Chat}, ChannelBindings: []domain.ModelChannel{{ChannelID: a, Enabled: false, Weight: 7, RoutingStrategy: domain.Weighted, Routes: []domain.TargetRoute{{DownstreamName: "native-a", Enabled: true, Weight: 9}}}, {ChannelID: b, Enabled: true, Weight: 3, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "hidden", Enabled: true, Weight: 1}}}}}}, 200, &d)
	m := freezeBatchModel(t, d.Config.Models[0])
	rule := domain.ReferencePricing{BillingType: billing, Multiplier: *priceMoney(t, "7")}
	for _, binding := range m.Bindings() {
		for _, target := range binding.Routes {
			rule.Targets = append(rule.Targets, domain.ReferenceTarget{AssociationID: binding.ID, TargetID: target.ID, Enabled: true, Weight: one})
		}
	}
	f.call("PUT", "live/models/"+m.ID+"/reference", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, Price: &domain.FormalQuote{BillingType: billing, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.2")}}}, 200, &d)
	name := "shared"
	enabled := true
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: a, FindText: "native", ReplaceText: "public", BillingType: billing, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native-a", PublicName: &name, Action: "skip", ReferenceEnabled: new(bool), ReferenceWeight: priceMoney(t, "0")}, {DownstreamName: "native-b", PublicName: &name, Action: "append", Protocols: []domain.Protocol{domain.Chat}, ReferenceEnabled: &enabled, ReferenceWeight: priceMoney(t, "2")}}, Groups: []domain.MappingGroup{{PublicName: name, BillingType: &billing, Multiplier: priceMoney(t, "2")}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || len(preview.Groups) != 1 || preview.Groups[0].TargetCount != 3 || preview.Items[1].Suggested.PerRequest.String() != "6" || len(preview.Snapshots) != 2 {
		t.Fatal(preview)
	}
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("preview changed config")
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	req.Groups[0].Price = preview.Groups[0].Suggested
	req.Groups[0].QuoteBasis = preview.Groups[0].Basis
	// Changing current rule after adoption keeps the original quote rule intact.
	req.Groups[0].Multiplier = priceMoney(t, "3")
	preview = domain.MappingBatchResult{}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	saved := d.Config.Models[0]
	bindings := saved.Bindings()
	if bindings[0].ID != m.Bindings()[0].ID || bindings[0].Weight != 7 || bindings[0].Routes[0].ID != m.Bindings()[0].Routes[0].ID || bindings[0].Enabled || !bindings[0].Routes[0].Enabled || bindings[0].Routes[0].Weight != 9 {
		t.Fatal("mapping identity or routing changed", saved)
	}
	if len(d.Config.Prices) != 1 || d.Config.Prices[0].PerRequest.String() != "6" || saved.ReferencePricing.Multiplier.String() != "3" || d.Config.Prices[0].ReferenceEvidence.Rule.Multiplier.String() != "2" || len(d.Config.Prices[0].ReferenceEvidence.Items) != 3 || saved.RepricingRequired {
		t.Fatal(d)
	}
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
}

func TestBatchGroupsActionsSameNameNewTargetsAndConflicts(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	one := *priceMoney(t, "1")
	name := "new-group"
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: domain.RequestBilling, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native-a", PublicName: &name, Action: "create", Protocols: []domain.Protocol{domain.Chat}}, {DownstreamName: "native-b", PublicName: &name, Action: "create", Protocols: []domain.Protocol{domain.Chat}}}, Groups: []domain.MappingGroup{{PublicName: name, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: &one}}}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || len(preview.Groups) != 1 || preview.Groups[0].TargetCount != 2 || preview.Items[0].Action != "create" || preview.Items[1].Action != "create" {
		t.Fatal(preview)
	}
	for _, kind := range []string{"target", "price", "protocol"} {
		bad := req
		bad.Rows = append([]domain.MappingRow{}, req.Rows...)
		switch kind {
		case "target":
			bad.Rows[1].DownstreamName = bad.Rows[0].DownstreamName
		case "price":
			bad.Rows[1].Price = &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "2")}}
		case "protocol":
			bad.Rows[1].Protocols = []domain.Protocol{domain.Messages}
		}
		f.call("POST", "live/models/batch-mapping/preview", bad, 422, nil)
		if !reflect.DeepEqual(f.live(), d) {
			t.Fatal(kind, "partially wrote")
		}
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	bad := req
	bad.Groups = append([]domain.MappingGroup{}, req.Groups...)
	bad.Groups[0].Price = &domain.FormalQuote{BillingType: domain.RequestBilling}
	f.call("POST", "live/models/batch-mapping/apply", bad, 422, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("invalid price partially wrote mappings")
	}
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if len(d.Config.Models) != 1 || len(d.Config.Models[0].Bindings()[0].Routes) != 2 || len(d.Config.Prices) != 1 {
		t.Fatal(d)
	}
	// Existing mappings classify against whole final model, without adding duplicates.
	req.DraftRevision = d.Revision
	req.Groups = nil
	for i := range req.Rows {
		req.Rows[i].Action = "weighted"
	}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if preview.Items[0].Action != "weighted" || preview.Items[1].Action != "weighted" {
		t.Fatal(preview)
	}
	// Remove one candidate from a single-target model then add a sibling in the same batch.
	single := "single"
	f.call("POST", "live/models", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: single, ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native-a", Enabled: true, Weight: 1}}}}, 200, &d)
	req.DraftRevision = d.Revision
	req.Rows = []domain.MappingRow{{DownstreamName: "native-a", PublicName: &single, Action: "modify"}}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if preview.Items[0].Action != "modify" {
		t.Fatal(preview)
	}
	req.Rows[0].Action = "weighted"
	req.Rows = append(req.Rows, domain.MappingRow{DownstreamName: "native-b", PublicName: &single, Action: "append", Protocols: []domain.Protocol{domain.Chat}})
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if preview.Items[0].Action != "weighted" || preview.Groups[0].TargetCount != 2 {
		t.Fatal(preview)
	}
}

func TestBatchGroupsSourceConflictAndLateValidationRollback(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	one := *priceMoney(t, "1")
	billing := domain.RequestBilling
	f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}}, 200, &d)
	content := `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"native-a","quota_type":1,"model_price":2,"enable_groups":["default"]}]}`
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, nil)
	enabled := true
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: billing, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native-a", Action: "create", Protocols: []domain.Protocol{domain.Chat}, ReferenceEnabled: &enabled, ReferenceWeight: &one}}, Groups: []domain.MappingGroup{{PublicName: "public-a", BillingType: &billing, Multiplier: &one}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	basis := preview.Groups[0].Basis
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	req.Groups[0].Price = preview.Groups[0].Suggested
	req.Groups[0].QuoteBasis = basis
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, nil)
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("stale source partially saved")
	}
	// Even obtaining a fresh preview cannot authorize the old adopted source basis.
	preview = domain.MappingBatchResult{}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("old adopted basis cleared")
	}
	req.Groups[0].QuoteBasis = preview.Groups[0].Basis
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	// Formal-only batch applies explicitly edited coefficient without changing routes.
	model := freezeBatchModel(t, d.Config.Models[0])
	formal := domain.FormalBatchRequest{DraftRevision: d.Revision, Rows: []domain.FormalBatchRow{{ModelID: model.ID, Multiplier: priceMoney(t, "4"), BillingType: &billing}}}
	f.call("POST", "live/prices/reference-batch/preview", formal, 200, &preview)
	if preview.Items[0].Suggested.PerRequest.String() != "8" {
		t.Fatal(fmt.Sprint(preview))
	}
	formal.Snapshots = preview.Snapshots
	formal.PreviewToken = preview.PreviewToken
	formal.Rows[0].Price = preview.Items[0].Suggested
	formal.Rows[0].QuoteBasis = preview.Groups[0].Basis
	f.call("POST", "live/prices/reference-batch/apply", formal, 200, &d)
	if d.Config.Models[0].ReferencePricing.Multiplier.String() != "4" || d.Config.Prices[0].PerRequest.String() != "8" || !reflect.DeepEqual(d.Config.Models[0].Input(), model.Input()) {
		t.Fatal(d)
	}
	// Turning off a source in the new rule does not discard or invalidate an
	// adopted quote's separate, unchanged source basis.
	req.Groups[0].QuoteBasis = formal.Rows[0].QuoteBasis
	req.DraftRevision = d.Revision
	req.Rows[0].Action = "modify"
	excluded := false
	req.Rows[0].ReferenceEnabled = &excluded
	preview = domain.MappingBatchResult{}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	if len(preview.Snapshots) != 0 {
		t.Fatal("excluded source still used for current calculation")
	}
	bad := req
	bad.Groups = append([]domain.MappingGroup{}, req.Groups...)
	empty := *req.Groups[0].QuoteBasis
	empty.Snapshots = map[string]string{}
	bad.Groups[0].QuoteBasis = &empty
	f.call("POST", "live/models/batch-mapping/apply", bad, 422, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("invalid empty adopted basis saved")
	}
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if d.Config.Models[0].ReferencePricing.Targets[0].Enabled || len(d.Config.Prices[0].ReferenceEvidence.Items) != 1 {
		t.Fatal("old quote basis lost", d)
	}

}

func TestBatchQuoteBasisRejectsReplacedStableTargetAndStaleCandidate(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	one := *priceMoney(t, "1")
	billing := domain.RequestBilling
	enabled := true
	f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}}, 200, &d)
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"native-a","quota_type":1,"model_price":2,"enable_groups":["default"]}]}`}, 200, nil)
	f.call("POST", "live/models", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: "public-a", ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native-a", Enabled: true, Weight: 1}}}}, 200, &d)
	model := freezeBatchModel(t, d.Config.Models[0])
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: billing, Multiplier: one, Rows: []domain.MappingRow{{DownstreamName: "native-a", Action: "modify", ReferenceEnabled: &enabled, ReferenceWeight: &one}}, Groups: []domain.MappingGroup{{PublicName: "public-a", BillingType: &billing, Multiplier: &one}}}
	var p domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &p)
	req.Groups[0].Price = p.Groups[0].Suggested
	req.Groups[0].QuoteBasis = p.Groups[0].Basis
	if req.Groups[0].QuoteBasis.ModelID != model.ID || req.Groups[0].QuoteBasis.Targets[0].TargetID != model.Routes[0].ID || req.Groups[0].QuoteBasis.Targets[0].Candidate {
		t.Fatal("persisted identity missing", p)
	}
	edit := model.Input()
	edit.Routes = append([]domain.TargetRoute{}, edit.Routes...)
	edit.Routes[0].ID = ""
	f.call("PATCH", "live/models/"+model.ID, domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: edit}, 200, &d)
	if d.Config.Models[0].Routes[0].ID == model.Routes[0].ID {
		t.Fatal("fixture did not replace target")
	}
	req.DraftRevision = d.Revision
	p = domain.MappingBatchResult{}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &p)
	req.PreviewToken = p.PreviewToken
	req.Snapshots = p.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("old basis rebound to replacement target")
	}
	req.Groups[0].QuoteBasis = p.Groups[0].Basis
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if d.Config.Prices[0].ReferenceEvidence.Rule.Targets[0].TargetID != d.Config.Models[0].Routes[0].ID {
		t.Fatal("new adoption did not use new identity")
	}
	// A candidate uses names only for this exact base revision; it cannot turn
	// into a different persisted model through a later configuration refresh.
	name := "candidate-group"
	req.DraftRevision = d.Revision
	req.Rows = []domain.MappingRow{{DownstreamName: "native-a", PublicName: &name, Action: "create", Protocols: []domain.Protocol{domain.Chat}, ReferenceEnabled: &enabled, ReferenceWeight: &one}}
	req.Groups = []domain.MappingGroup{{PublicName: name, BillingType: &billing, Multiplier: &one}}
	p = domain.MappingBatchResult{}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &p)
	req.Groups[0].Price = p.Groups[0].Suggested
	req.Groups[0].QuoteBasis = p.Groups[0].Basis
	if !p.Groups[0].Basis.Targets[0].Candidate || p.Groups[0].Basis.Targets[0].TargetID != "" || p.Groups[0].Basis.CandidateRevision != d.Revision {
		t.Fatal("candidate pretended to be persisted", p)
	}
	f.call("POST", "live/models", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: name, ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native-a", Enabled: true, Weight: 1}}}}, 200, &d)
	req.Rows[0].Action = "modify"

	req.DraftRevision = d.Revision
	p = domain.MappingBatchResult{}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &p)
	req.PreviewToken = p.PreviewToken
	req.Snapshots = p.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("stale candidate basis saved")
	}
	req.Groups[0].QuoteBasis = p.Groups[0].Basis
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
}

func freezeBatchModel(t *testing.T, m domain.Model) domain.Model {
	t.Helper()
	raw, e := json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	var frozen domain.Model
	if e = json.Unmarshal(raw, &frozen); e != nil {
		t.Fatal(e)
	}
	return frozen
}
