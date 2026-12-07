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

func TestOptionalPricingLiveCatalogInferenceCandidateAndRestore(t *testing.T) {
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"model":"native","choices":[{"message":{"content":"unpriced response"}}]}`)
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, _ := f.toolChannel(ds.URL)
	f.publish()
	req := modelRequest(t, ch, "optional-price")
	req.DraftRevision = f.live().Revision
	req.Price = nil // Missing price is deliberately not a free quote.
	var unpriced domain.Draft
	f.call("POST", "live/models", req, 200, &unpriced)
	m := unpriced.Config.Models[0]
	if len(unpriced.Config.Prices) != 0 {
		t.Fatal("invented price")
	}
	var page domain.ModelPage
	f.call("GET", "live/models", nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].PricingEnabled || !page.Items[0].Published || len(page.Items[0].PublishErrors) != 0 {
		t.Fatal(page)
	}
	headers := http.Header{"Authorization": {"Bearer " + f.server.config.Auth.UpstreamKeys[0].Value}}
	raw, _ := f.publicGet("/v1/models", headers, 200)
	if !strings.Contains(string(raw), m.PublicName) {
		t.Fatal("unpriced model hidden", string(raw))
	}
	raw, _ = f.publicGet("/api/pricing", nil, 200)
	if strings.Contains(string(raw), m.PublicName) {
		t.Fatal("unpriced model exported", string(raw))
	}
	inference, _ := http.NewRequest("POST", f.http.URL+"/v1/chat/completions", strings.NewReader(`{"model":"optional-price","messages":[{"role":"user","content":"test"}]}`))
	inference.Header.Set("Authorization", headers.Get("Authorization"))
	response, err := f.http.Client().Do(inference)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || !strings.Contains(string(body), "unpriced response") {
		t.Fatal(response.StatusCode, string(body))
	}
	on, off := true, false
	req.ModelInput = m.Input()
	req.DraftRevision = unpriced.Revision
	req.PricingEnabled = &on
	req.Price = &domain.PriceInput{BillingType: domain.TokenBilling}
	f.call("PATCH", "live/models/"+m.ID, req, 422, nil)
	if !reflect.DeepEqual(f.live(), unpriced) {
		t.Fatal("partial price activated")
	}
	one := domain.Money(domain.MoneyScale)
	req.Price.Input, req.Price.Output = &one, &one
	var priced domain.Draft
	f.call("PATCH", "live/models/"+m.ID, req, 200, &priced)
	raw, _ = f.publicGet("/api/pricing", nil, 200)
	if !strings.Contains(string(raw), m.PublicName) {
		t.Fatal("enabled price omitted")
	}
	// Omitted switch and price preserve an existing quote for old clients.
	req.PricingEnabled, req.Price = nil, nil
	req.DraftRevision = priced.Revision
	name := "display only"
	req.DisplayName = &name
	var retained domain.Draft
	f.call("PATCH", "live/models/"+m.ID, req, 200, &retained)
	if !reflect.DeepEqual(retained.Config.Prices, priced.Config.Prices) {
		t.Fatal("legacy edit removed quote")
	}
	req.DraftRevision = retained.Revision
	req.PricingEnabled = &off
	var result domain.ProbeResult
	f.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: retained.BaseVersionID, Candidate: &req, Protocol: domain.Chat, Prompt: "test"}, 200, &result)
	if !result.Success || !reflect.DeepEqual(f.live(), retained) {
		t.Fatal("candidate failed or persisted", result)
	}
	var disabled domain.Draft
	f.call("PATCH", "live/models/"+m.ID, req, 200, &disabled)
	if len(disabled.Config.Prices) != 0 || !reflect.DeepEqual(disabled.Config.Models[0].Bindings(), m.Bindings()) {
		t.Fatal("disable changed routes or kept price")
	}
	f.call("PATCH", "live/models/"+m.ID, req, 409, nil)
	var batch domain.BatchPriceResult
	f.call("POST", "live/prices/preview", domain.BatchPriceRequest{DraftRevision: disabled.Revision, ModelIDs: []string{m.ID}, Fields: []string{domain.RequestPriceField}, Operation: "set", Value: &one}, 200, &batch)
	if batch.ChangedModels != 0 || batch.Items[0].Skipped != "pricing_disabled" {
		t.Fatal(batch)
	}
	var restored domain.Draft
	f.call("POST", "live/history/restore", map[string]any{"expected_version": disabled.Revision, "source_version": priced.BaseVersionID}, 200, &restored)
	if len(restored.Config.Prices) != 1 {
		t.Fatal("priced restore failed")
	}
	f.call("POST", "live/history/restore", map[string]any{"expected_version": restored.Revision, "source_version": unpriced.BaseVersionID}, 200, &restored)
	if len(restored.Config.Prices) != 0 {
		t.Fatal("unpriced restore failed")
	}
	raw, _ = f.publicGet("/api/pricing", nil, 200)
	var exported struct{ Data []json.RawMessage }
	if json.Unmarshal(raw, &exported) != nil || len(exported.Data) != 0 {
		t.Fatal(string(raw))
	}
}
