package httpapi

import (
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"strings"
	"testing"
)

func TestBatchMappingAtomicManualPricesAndAppendIdentity(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	existing := f.model(ch, "existing-public")
	f.publish()
	d := f.live()
	before := d.Revision
	nameA := "existing-public"
	nameB := "new-public"
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "1"), Rows: []domain.MappingRow{{DownstreamName: "native-extra", PublicName: &nameA, Action: "append", Protocols: []domain.Protocol{domain.Chat}}, {DownstreamName: "native-new", PublicName: &nameB, Action: "create", Protocols: []domain.Protocol{domain.Chat}, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.01")}}}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || f.live().Revision != before {
		t.Fatal(preview)
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	bad := req
	bad.Rows = append([]domain.MappingRow{}, req.Rows...)
	invalid := *req.Rows[1].Price
	invalid.PerRequest = nil
	bad.Rows[1].Price = &invalid
	f.call("POST", "live/models/batch-mapping/apply", bad, 422, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("partial batch save")
	}
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if len(d.Config.Models) != 2 || d.Config.Models[0].ID != existing.ID || len(d.Config.Models[0].Bindings()[0].Routes) != 3 || d.Config.Models[0].Bindings()[0].Routes[0].ID != existing.Routes[0].ID || d.Config.Prices[0].Input.String() != "2" || d.Config.Prices[1].PerRequest.String() != "0.01" {
		t.Fatal(d)
	}
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
	req.DraftRevision = d.Revision
	req.Rows = req.Rows[:1]
	req.Rows[0].Action = "weighted"
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if len(d.Config.Models[0].Bindings()[0].Routes) != 3 {
		t.Fatal("duplicate target")
	}
}
func TestBatchMappingSuggestedPriceSourceConflictAndFormalBatch(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	source := domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: *priceMoney(t, "200"), DisplayMultiplier: *priceMoney(t, "1")}
	f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: source}, 200, &d)
	content := `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"[test]a-preview","quota_type":1,"model_price":2.04,"enable_groups":["default"]}]}`
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, nil)
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "preview", ReplaceText: "standard", BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "1"), Rows: []domain.MappingRow{{DownstreamName: "[test]a-preview", Action: "create", Protocols: []domain.Protocol{domain.Chat}, AddReference: true}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || preview.Items[0].PublicName != "[test]a-standard" || preview.Items[0].Suggested.PerRequest.String() != "0.0102" {
		t.Fatal(preview)
	}
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = map[string]string{ch: preview.Snapshots[ch]}
	req.Rows[0].Price = &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.01")}}
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, nil)
	f.call("POST", "live/models/batch-mapping/apply", req, 409, nil)
	if len(f.live().Config.Models) != 0 {
		t.Fatal("stale snapshot wrote models")
	}
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	req.PreviewToken = preview.PreviewToken
	req.Snapshots = preview.Snapshots
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if d.Config.Prices[0].ReferenceEvidence == nil || d.Config.Prices[0].PerRequest.String() != "0.01" {
		t.Fatal(d)
	}
	m := d.Config.Models[0]
	batch := domain.FormalBatchRequest{DraftRevision: d.Revision, Rows: []domain.FormalBatchRow{{ModelID: m.ID}}}
	f.call("POST", "live/prices/reference-batch/preview", batch, 200, &preview)
	if preview.Items[0].Suggested.PerRequest.String() != "0.0102" {
		t.Fatal(preview)
	}
	batch.Snapshots = preview.Snapshots
	batch.PreviewToken = preview.PreviewToken
	batch.Rows[0].Price = &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.009")}}
	f.call("POST", "live/prices/reference-batch/apply", batch, 200, &d)
	if d.Config.Prices[0].PerRequest.String() != "0.009" || !strings.Contains(d.Config.Models[0].PublicName, "standard") {
		t.Fatal(d)
	}
}

func TestBatchReferenceOverflowStillSavesManualFormal(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	source := domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: *priceMoney(t, "1"), DisplayMultiplier: *priceMoney(t, "1")}
	f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: source}, 200, &d)
	content := `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"native-large","quota_type":1,"model_price":1000000000,"enable_groups":["default"]}]}`
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, nil)
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "10"), Rows: []domain.MappingRow{{DownstreamName: "native-large", Action: "create", Protocols: []domain.Protocol{domain.Chat}, AddReference: true, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.01")}}}}}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || preview.Items[0].Suggested != nil || !strings.Contains(preview.Items[0].ReferenceStatus, "超出范围") {
		t.Fatal(preview)
	}
	req.Snapshots = preview.Snapshots
	req.PreviewToken = preview.PreviewToken
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if d.Config.Prices[0].PerRequest.String() != "0.01" || d.Config.Prices[0].ReferenceEvidence.Error == "" {
		t.Fatal(d.Config.Prices)
	}
	beforeRename := d.Config.Prices[0].ReferenceEvidence
	renamed := d.Config.Models[0].Input()
	renamed.PublicName = "renamed-large"
	f.call("PATCH", "live/models/"+d.Config.Models[0].ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: renamed, Price: &domain.PriceInput{Currency: "CNY", BillingType: domain.RequestBilling, PerRequest: priceMoney(t, "0.01")}}, 200, &d)
	if d.Config.Prices[0].ReferenceEvidence == nil || !reflect.DeepEqual(d.Config.Prices[0].ReferenceEvidence, beforeRename) {
		t.Fatal("rename lost unchanged pricing evidence")
	}
	formal := domain.FormalBatchRequest{DraftRevision: d.Revision, Rows: []domain.FormalBatchRow{{ModelID: d.Config.Models[0].ID, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.02")}}}}}
	f.call("POST", "live/prices/reference-batch/preview", formal, 200, &preview)
	if !preview.CanApply || !strings.Contains(preview.Items[0].ReferenceStatus, "超出范围") {
		t.Fatal(preview)
	}
	formal.Snapshots = preview.Snapshots
	formal.PreviewToken = preview.PreviewToken
	f.call("POST", "live/prices/reference-batch/apply", formal, 200, &d)
	if d.Config.Prices[0].PerRequest.String() != "0.02" {
		t.Fatal(d.Config.Prices)
	}
}

func TestBatchMappingLargeCandidateListCountsSelectedRows(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	req := domain.MappingBatchRequest{DraftRevision: d.Revision, ChannelID: ch, FindText: "native", ReplaceText: "public", BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "1"), Rows: []domain.MappingRow{}}
	for i := 0; i < 284; i++ {
		action := "skip"
		if i < 2 {
			action = "create"
		}
		req.Rows = append(req.Rows, domain.MappingRow{DownstreamName: fmt.Sprintf("native-%03d", i), Action: action, Protocols: []domain.Protocol{domain.Chat}})
	}
	var preview domain.MappingBatchResult
	f.call("POST", "live/models/batch-mapping/preview", req, 200, &preview)
	if !preview.CanApply || len(preview.Items) != 284 {
		t.Fatal(preview)
	}
	req.Snapshots = preview.Snapshots
	req.PreviewToken = preview.PreviewToken
	f.call("POST", "live/models/batch-mapping/apply", req, 200, &d)
	if len(d.Config.Models) != 2 {
		t.Fatal(len(d.Config.Models))
	}
}
