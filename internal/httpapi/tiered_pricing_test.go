package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestFormalTieredSaveReadCASAndFixedPatchProtection(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "formal-tiered")
	f.publish()
	d := f.live()
	upper := int64(200000)
	quote := &domain.FormalQuote{BillingType: domain.TokenBilling, Tiered: &domain.TieredQuote{Basis: "context_length", Tiers: []domain.QuoteTier{
		{UpTo: &upper, QuoteAmounts: domain.QuoteAmounts{Input: priceMoney(t, "1.5"), Output: priceMoney(t, "3")}},
		{QuoteAmounts: domain.QuoteAmounts{Input: priceMoney(t, "2"), Output: priceMoney(t, "5")}},
	}}}
	rule := domain.ReferencePricing{BillingType: domain.TokenBilling, Multiplier: *priceMoney(t, "1"), Targets: []domain.ReferenceTarget{}}
	req := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, Price: quote}
	f.call("PUT", "live/models/"+m.ID+"/reference", req, 200, &d)
	loaded := f.live()
	if loaded.Config.Prices[0].Tiered == nil || loaded.Config.Prices[0].Tiered.At(200001).Input.String() != "2" {
		t.Fatal(loaded.Config.Prices)
	}
	f.call("PUT", "live/models/"+m.ID+"/reference", req, 409, nil)
	f.call("PATCH", "live/prices", domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: m.ID, Values: map[string]*domain.Money{domain.TokenPriceFields[0]: priceMoney(t, "999")}}}}, 422, nil)
	var batch domain.BatchPriceResult
	f.call("POST", "live/prices/preview", domain.BatchPriceRequest{DraftRevision: d.Revision, ModelIDs: []string{m.ID}, Fields: []string{domain.TokenPriceFields[0]}, Operation: "multiply", Value: priceMoney(t, "2")}, 200, &batch)
	if len(batch.Items) != 1 || batch.Items[0].Skipped != "tiered_requires_full_quote" || !batch.NoChanges {
		t.Fatal(batch)
	}
	quote.Tiered.Tiers[0].Input = nil
	req.DraftRevision = d.Revision
	f.call("PUT", "live/models/"+m.ID+"/reference", req, 422, nil)
	if f.live().Revision != d.Revision {
		t.Fatal("failed request changed config")
	}
	raw, _ := f.publicGet("/api/pricing", nil, 200)
	var doc struct {
		Data []struct {
			Expr string `json:"billing_expr"`
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Data) != 1 || !strings.Contains(doc.Data[0].Expr, `len <= 200000`) {
		t.Fatal(raw)
	}
}

func TestTieredSourcesSnapshotGenerateSaveAndPublicSync(t *testing.T) {
	for _, kind := range []domain.Adapter{domain.NewAPI, domain.Sub2API} {
		t.Run(string(kind), func(t *testing.T) {
			f := entitySetup(t)
			ch := f.channel()
			m := f.model(ch, "tiered-source")
			f.publish()
			d := f.live()
			if kind == domain.Sub2API {
				in := channelInput()
				in.Adapter = kind
				f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, &d)
			}
			group := "default"
			content := fmt.Sprintf(`{"success":true,"group_ratio":{"default":0.5},"data":[{"model_name":%q,"billing_mode":"tiered_expr","billing_expr":"len <= 100000 ? p*1+c*2 : p*2+c*4","enable_groups":["default"]}]}`, m.Routes[0].DownstreamName)
			if kind == domain.Sub2API {
				group = "11"
				content = fmt.Sprintf(`{"code":0,"data":{"groups":[{"id":11,"name":"test","rate_multiplier":0.5,"models":[{"name":%q,"long_context_basis":"whole_request","pricing":{"billing_mode":"token","image_input_price":0,"intervals":[{"min_tokens":0,"max_tokens":100000,"input_price":0.000001,"output_price":0.000002},{"min_tokens":100000,"max_tokens":null,"input_price":0.000002,"output_price":0.000004}]}}]}]}}`, m.Routes[0].DownstreamName)
			}
			f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: group, UnitsPerCNY: *priceMoney(t, "1"), DisplayMultiplier: *priceMoney(t, "1")}}, 200, &d)
			var snap domain.PricingResult
			f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, &snap)
			if snap.Items[0].Tiered == nil || snap.Items[0].Error != "" {
				t.Fatal(snap)
			}
			b := m.Bindings()[0]
			rule := domain.ReferencePricing{BillingType: domain.TokenBilling, Multiplier: *priceMoney(t, "2"), Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: *priceMoney(t, "1")}}}
			var preview domain.ReferenceResult
			f.call("POST", "live/models/"+m.ID+"/reference/preview", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}, 200, &preview)
			if preview.Error != "" || preview.Suggested == nil || preview.Suggested.Tiered == nil || preview.Suggested.Tiered.At(100000).Input.String() != "1" || preview.Suggested.Tiered.At(100001).Input.String() != "2" {
				t.Fatal(preview)
			}
			f.call("PUT", "live/models/"+m.ID+"/reference", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, Price: preview.Suggested, Snapshots: preview.Snapshots, QuoteReference: &rule, QuoteMapping: preview.MappingFingerprint}, 200, &d)
			p := f.live().Config.Prices[0]
			if p.Tiered == nil || p.ReferenceEvidence == nil || p.ReferenceEvidence.Suggested.Tiered == nil || p.ReferenceEvidence.Items[0].Price.Tiered == nil {
				t.Fatal("tiered evidence lost", p)
			}
			raw, _ := f.publicGet("/api/pricing", nil, 200)
			var doc struct {
				Data []struct {
					Expr string `json:"billing_expr"`
				}
			}
			json.Unmarshal(raw, &doc)
			if len(doc.Data) != 1 || !strings.Contains(doc.Data[0].Expr, `len <= 100000`) {
				t.Fatal(string(raw))
			}
		})
	}
}
