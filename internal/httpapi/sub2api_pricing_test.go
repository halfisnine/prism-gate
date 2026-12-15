package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestSub2APISourceSnapshotReferenceAndAdapterChange(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "plaza-public")
	f.publish()
	d := f.live()
	content := fmt.Sprintf(`{"code":0,"data":{"groups":[{"id":11,"name":"Test group","rate_multiplier":0.5,"models":[{"name":%q,"pricing":{"billing_mode":"per_request","per_request_price":0.2}}]}]}}`, m.Routes[0].DownstreamName)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/model-plaza" || r.Header.Get("Authorization") != "Bearer fake-plaza-login" {
			t.Error("wrong price request")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, content)
	}))
	defer provider.Close()
	in := channelInput()
	in.Adapter, in.BaseURL = domain.Sub2API, provider.URL
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, &d)
	credential := "Bearer fake-plaza-login"
	source := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "remote", URL: provider.URL + "/api/v1/model-plaza", Group: "11", UnitsPerCNY: *priceMoney(t, "1"), DisplayMultiplier: *priceMoney(t, "1")}, Headers: map[string]*string{"Authorization": &credential}}
	var result domain.PricingResult
	before := f.count("config_versions")
	f.call("POST", "live/channels/"+ch+"/pricing-source/test", domain.PricingFetchRequest{DraftRevision: d.Revision, Candidate: &source}, 200, &result)
	if f.count("config_versions") != before || f.count("pricing_secrets") != 0 || result.Items[0].PerRequest.String() != "0.1" {
		t.Fatal("test mutated config or wrong price", result)
	}
	body := f.call("PUT", "live/channels/"+ch+"/pricing-source", source, 200, &d)
	if strings.Contains(body, credential) || d.Config.Channels[0].PricingSource.Format != "sub2api" {
		t.Fatal("format/credential storage")
	}
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision}, 200, &result)
	if result.GroupNames["11"] != "Test group" || result.Token == "" {
		t.Fatal(result)
	}
	var imported domain.PricingResult
	f.call("POST", "live/channels/"+ch+"/pricing-source/test", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, &imported)
	if imported.Items[0].PerRequest.String() != "0.1" {
		t.Fatal(imported)
	}
	b := m.Bindings()[0]
	rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "2"), Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: *priceMoney(t, "1")}}}
	var ref domain.ReferenceResult
	f.call("POST", "live/models/"+m.ID+"/reference/preview", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}, 200, &ref)
	if ref.Suggested == nil || ref.Suggested.PerRequest.String() != "0.2" {
		t.Fatal(ref)
	}
	old := source
	old.DraftRevision = d.Revision - 1
	f.call("PUT", "live/channels/"+ch+"/pricing-source", old, 409, nil)
	byName := source
	byName.DraftRevision, byName.Source.Group = d.Revision, "Test group"
	f.call("PUT", "live/channels/"+ch+"/pricing-source", byName, 422, nil)
	in.Adapter = domain.NewAPI
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, &d)
	d = f.live() // Fresh decode: omitted legacy format must not inherit the previous DTO.
	if d.Config.Channels[0].PricingSource.Format != "" {
		t.Fatal("parser fingerprint not changed")
	}
	f.call("GET", "live/channels/"+ch+"/pricing-snapshots", nil, 404, nil)
	f.call("POST", "live/channels/"+ch+"/pricing-source/test", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 422, nil)
	in.Adapter = domain.Sub2API
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, nil)
	f.call("GET", "live/channels/"+ch+"/pricing-snapshots", nil, 404, nil)
}

func TestSub2APICacheWriteDurationsSnapshotAndQuote(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "cache-public")
	f.publish()
	d := f.live()
	in := channelInput()
	in.Adapter = domain.Sub2API
	f.call("PATCH", "live/channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, &d)
	content := fmt.Sprintf(`{"code":0,"data":{"groups":[{"id":11,"name":"Max","rate_multiplier":0.5,"models":[{"name":%q,"pricing":{"billing_mode":"token","input_price":0.000005,"output_price":0.000025,"cache_read_price":0.0000005,"cache_write_price":0.00000625,"cache_write_1h_price":0.00001}}]}]}}`, m.Routes[0].DownstreamName)
	source := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "11", UnitsPerCNY: *priceMoney(t, "1"), DisplayMultiplier: *priceMoney(t, "1")}}
	f.call("PUT", "live/channels/"+ch+"/pricing-source", source, 200, &d)
	var result domain.PricingResult
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, &result)
	if result.Items[0].Input.String() != "2.5" || result.Items[0].CacheWriteChoiceRequired || result.Items[0].SelectedCacheWrite != "" || result.Items[0].CacheWrite.String() != "3.125" || result.Items[0].CacheWrite1h.String() != "5" || result.Items[0].CacheRead.String() != "0.25" {
		t.Fatal(result)
	}
	b := m.Bindings()[0]
	rule := domain.ReferencePricing{BillingType: domain.TokenBilling, Multiplier: *priceMoney(t, "2"), Targets: []domain.ReferenceTarget{{AssociationID: b.ID, TargetID: b.Routes[0].ID, Enabled: true, Weight: *priceMoney(t, "1")}}}
	var ref domain.ReferenceResult
	f.call("POST", "live/models/"+m.ID+"/reference/preview", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}, 200, &ref)
	if ref.Suggested == nil || ref.Error != "" || ref.Suggested.CacheWrite.String() != "6.25" || ref.Suggested.CacheWrite1h.String() != "10" || ref.Suggested.CacheWrite12h != nil || ref.Suggested.CacheRead.String() != "0.5" {
		t.Fatal("default cache reference did not produce quote", ref)
	}
	source.DraftRevision = d.Revision
	source.Source.CacheWriteChoices = map[string]string{m.Routes[0].DownstreamName: "1h"}
	oldToken := result.Token
	f.call("PUT", "live/channels/"+ch+"/pricing-source", source, 200, &d)
	if f.live().Config.Channels[0].PricingSource.CacheWriteChoices[m.Routes[0].DownstreamName] != "1h" {
		t.Fatal("choice not saved")
	}
	f.call("GET", "live/channels/"+ch+"/pricing-snapshots", nil, 404, nil)
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, &result)
	if result.Items[0].Error != "" || result.Items[0].CacheWrite.String() != "3.125" || result.Items[0].CacheWrite1h.String() != "5" || result.Token == oldToken {
		t.Fatal(result)
	}
	f.call("POST", "live/models/"+m.ID+"/reference/preview", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}, 200, &ref)
	if ref.Suggested == nil || ref.Suggested.Input.String() != "5" || ref.Suggested.CacheWrite.String() != "6.25" || ref.Suggested.CacheWrite1h.String() != "10" || ref.Suggested.CacheWrite12h != nil {
		t.Fatal(ref)
	}
	f.call("PUT", "live/models/"+m.ID+"/reference", domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule, Price: ref.Suggested, Snapshots: ref.Snapshots, QuoteReference: &rule, QuoteMapping: m.ReferenceMappingFingerprint()}, 200, &d)
	var quote *domain.Price
	for i := range d.Config.Prices {
		if d.Config.Prices[i].ModelID == m.ID {
			quote = &d.Config.Prices[i]
		}
	}
	if quote == nil || quote.CacheWriteMode != "duration" || quote.CacheWrite.String() != "6.25" || quote.CacheWrite1h.String() != "10" || quote.CacheWrite12h != nil || quote.Input.String() != "5" {
		t.Fatal(quote)
	}
	// Stale revision and invalid enum are rejected without changing the choice.
	source.Source.CacheWriteChoices[m.Routes[0].DownstreamName] = "standard"
	f.call("PUT", "live/channels/"+ch+"/pricing-source", source, 409, nil)
	source.DraftRevision = d.Revision
	source.Source.CacheWriteChoices[m.Routes[0].DownstreamName] = "cheapest"
	f.call("PUT", "live/channels/"+ch+"/pricing-source", source, 422, nil)
}
