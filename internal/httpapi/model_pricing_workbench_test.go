package httpapi

import (
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"strings"
	"testing"
)

func TestModelPricingTabsScopesAndPersistentReview(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	model := f.model(ch, "tab-model")
	f.publish()
	d := f.live()
	b := model.Bindings()[0]
	rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "2"), Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: *priceMoney(t, "0.123456")}}}
	enabled := true
	pricing := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, PricingEnabled: &enabled, Price: &domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.19")}}}
	f.call("PUT", "live/models/"+model.ID+"/reference", pricing, 200, &d)
	if !reflect.DeepEqual(d.Config.Models[0].Input(), model.Input()) {
		t.Fatal("pricing changed mapping")
	}
	baselinePrice := d.Config.Prices[0]
	oldFingerprint := d.Config.Models[0].PricingMappingFingerprint
	mapping := domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: d.Config.Models[0].Input(), Price: &domain.PriceInput{Currency: "CNY", BillingType: domain.RequestBilling, PerRequest: priceMoney(t, "99")}}
	f.call("PATCH", "live/models/"+model.ID, mapping, 422, nil)
	if !reflect.DeepEqual(f.live(), d) {
		t.Fatal("invalid scoped save partially applied")
	}
	mapping.Price = nil
	mapping.Routes = append([]domain.TargetRoute{}, mapping.Routes...)
	mapping.Routes[0].Weight = 9
	alias := "friendly"
	mapping.DisplayName = &alias
	f.call("PATCH", "live/models/"+model.ID, mapping, 200, &d)
	if d.Config.Models[0].RepricingRequired {
		t.Fatal("alias marked repricing")
	}
	mapping.ModelInput = d.Config.Models[0].Input()
	mapping.DraftRevision = d.Revision
	mapping.Routes = append([]domain.TargetRoute{}, mapping.Routes...)
	mapping.Routes[0].DownstreamName = "new-target"
	f.call("PATCH", "live/models/"+model.ID, mapping, 200, &d)
	if !d.Config.Models[0].RepricingRequired || !reflect.DeepEqual(d.Config.Prices[0], baselinePrice) {
		t.Fatal("mapping lost price or review marker")
	}
	fresh := f.live()
	if !fresh.Config.Models[0].RepricingRequired {
		t.Fatal("reminder not durable")
	}
	// Even a client that replaces the CAS revision cannot clear a newer mapping
	// with an old acknowledgment. Neither its new formal price nor rule can leak.
	pricing.DraftRevision = d.Revision
	pricing.ReviewMode = "manual"
	pricing.ReviewedMapping = oldFingerprint
	f.call("PUT", "live/models/"+model.ID+"/reference", pricing, 409, nil)
	if !reflect.DeepEqual(f.live(), fresh) {
		t.Fatal("stale acknowledgment partially saved")
	}
	pricing.ReviewMode = "calculated"
	pricing.ReviewedMapping = d.Config.Models[0].PricingMappingFingerprint
	f.call("PUT", "live/models/"+model.ID+"/reference", pricing, 422, nil)
	if !f.live().Config.Models[0].RepricingRequired {
		t.Fatal("invalid calculation cleared reminder")
	}
	pricing.ReviewMode = "manual"
	f.call("PUT", "live/models/"+model.ID+"/reference", pricing, 200, &d)
	if f.live().Config.Models[0].RepricingRequired {
		t.Fatal("manual acknowledgment failed")
	}
	f.call("PUT", "live/models/"+model.ID+"/reference", pricing, 409, nil)
	mapping.ModelInput = d.Config.Models[0].Input()
	mapping.DraftRevision = d.Revision
	mapping.Routes = append(mapping.Routes, domain.TargetRoute{DownstreamName: "additional", Enabled: true, Weight: 1})
	f.call("PATCH", "live/models/"+model.ID, mapping, 200, &d)
	if !d.Config.Models[0].RepricingRequired {
		t.Fatal("addition not pending")
	}
	// Disabling pricing is still allowed, without silently acknowledging mapping.
	disabled := false
	pricing = domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, PricingEnabled: &disabled}
	f.call("PUT", "live/models/"+model.ID+"/reference", pricing, 200, &d)
	if len(d.Config.Prices) != 0 || !d.Config.Models[0].RepricingRequired {
		t.Fatal("disable quote scope or reminder")
	}
}

func TestPricingWorkbenchFourTopologiesAndCurrentCalculationReview(t *testing.T) {
	for _, shape := range []struct{ channels, targets int }{{1, 1}, {1, 2}, {2, 1}, {2, 2}} {
		t.Run(fmt.Sprintf("%dx%d", shape.channels, shape.targets), func(t *testing.T) {
			f := entitySetup(t)
			channels := []string{}
			for i := 0; i < shape.channels; i++ {
				channels = append(channels, f.channel())
			}
			f.publish()
			d := f.live()
			bindings := []domain.ModelChannel{}
			for _, ch := range channels {
				routes := []domain.TargetRoute{}
				for j := 0; j < shape.targets; j++ {
					routes = append(routes, domain.TargetRoute{DownstreamName: fmt.Sprintf("native-%d", j), Enabled: true, Weight: 7})
				}
				bindings = append(bindings, domain.ModelChannel{ChannelID: ch, Enabled: true, Weight: 5, RoutingStrategy: domain.Weighted, Routes: routes})
			}
			f.call("POST", "live/models", domain.ModelWrite{DraftRevision: d.Revision, MappingOnly: true, ModelInput: domain.ModelInput{PublicName: "topology", Protocols: []domain.Protocol{domain.Chat}, ChannelStrategy: domain.Weighted, ChannelBindings: bindings}}, 200, &d)
			m := d.Config.Models[0]
			one := *priceMoney(t, "1")
			for i, ch := range channels {
				f.call("PUT", "live/channels/"+ch+"/pricing-source", domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: one, DisplayMultiplier: one}}, 200, &d)
				data := []string{}
				for j := 0; j < shape.targets; j++ {
					data = append(data, fmt.Sprintf(`{"model_name":"native-%d","quota_type":1,"model_price":%d,"enable_groups":["default"]}`, j, 1+i*4+j*2))
				}
				f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: `{"success":true,"group_ratio":{"default":1},"data":[` + strings.Join(data, ",") + `]}`}, 200, nil)
			}
			rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "2")}
			for _, b := range m.Bindings() {
				for _, r := range b.Routes {
					rule.Targets = append(rule.Targets, domain.ReferenceTarget{AssociationID: b.ID, TargetID: r.ID, Enabled: true, Weight: one})
				}
			}
			var result domain.ReferenceResult
			req := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}
			f.call("POST", "live/models/"+m.ID+"/reference/preview", req, 200, &result)
			expected := fmt.Sprint(2 + 4*(shape.channels-1) + 2*(shape.targets-1))
			if result.Suggested == nil || result.Suggested.PerRequest.String() != expected {
				t.Fatal("whole-model weighting", result)
			}
			req.Price = result.Suggested
			req.ReviewMode = "calculated"
			req.ReviewedMapping = result.MappingFingerprint
			req.ReviewSnapshots = result.Snapshots
			req.Snapshots = result.Snapshots
			req.QuoteReference = &rule
			req.QuoteMapping = result.MappingFingerprint
			f.call("PUT", "live/models/"+m.ID+"/reference", req, 200, &d)
			if f.live().Config.Models[0].RepricingRequired || !reflect.DeepEqual(f.live().Config.Models[0].Input(), m.Input()) {
				t.Fatal("pricing changed request distribution")
			}
			req.DraftRevision = d.Revision
			req.QuoteMapping = "stale"
			f.call("PUT", "live/models/"+m.ID+"/reference", req, 409, nil)
			// Excluded rows still show their known source prices, but do not bind
			// unused snapshots or become participants in reference arithmetic.
			for i := range req.Reference.Targets {
				req.Reference.Targets[i].Enabled = false
			}
			result = domain.ReferenceResult{}
			f.call("POST", "live/models/"+m.ID+"/reference/preview", req, 200, &result)
			if result.Suggested != nil || len(result.Snapshots) != 0 || len(result.Items) != shape.channels*shape.targets || result.Items[0].Price == nil {
				t.Fatal("excluded price ledger", result)
			}
		})
	}
}
