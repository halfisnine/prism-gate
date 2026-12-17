package httpapi

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReferenceSourceSnapshotManualFormalAndCAS(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "reference-public")
	f.publish()
	var calls atomic.Int32
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("User-Agent") != domain.BrowserUserAgent || r.Header.Get("Cookie") != "fake-price-session" || r.Header.Get("New-Api-User") != "123" {
			t.Errorf("unexpected price request headers")
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "group_ratio": map[string]int{"default": 1}, "data": []map[string]any{{"model_name": m.Routes[0].DownstreamName, "quota_type": 1, "model_price": 2.04, "enable_groups": []string{"default"}}}})
	}))
	defer downstream.Close()
	d := f.live()
	cookie := "fake-price-session"
	uid := "123"
	source := domain.PricingSource{Mode: "remote", URL: downstream.URL, Group: "default", UnitsPerCNY: *priceMoney(t, "200"), DisplayMultiplier: *priceMoney(t, "1")}
	req := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: source, Headers: map[string]*string{"Cookie": &cookie, "new-api-user": &uid}}
	body := f.call("PUT", "live/channels/"+ch+"/pricing-source", req, 200, &d)
	if strings.Contains(body, cookie) || len(d.Config.Channels[0].PricingSource.HeaderNames) != 2 {
		t.Fatal("secret leaked or header names missing")
	}
	var raw string
	f.db.QueryRow(`SELECT config_json FROM config_versions WHERE id=?`, d.BaseVersionID).Scan(&raw)
	if strings.Contains(raw, cookie) {
		t.Fatal("secret in business config")
	}
	var ciphertext []byte
	f.db.QueryRow(`SELECT ciphertext FROM pricing_secrets LIMIT 1`).Scan(&ciphertext)
	if strings.Contains(string(ciphertext), cookie) {
		t.Fatal("plaintext secret")
	}
	before := d.Revision
	var snap domain.PricingResult
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision}, 200, &snap)
	if snap.Token == "" || f.live().Revision != before || calls.Load() != 1 {
		t.Fatal("snapshot changed business version", snap)
	}
	binding := m.Bindings()[0]
	rule := domain.ReferencePricing{BillingType: domain.RequestBilling, Multiplier: *priceMoney(t, "1"), Targets: []domain.ReferenceTarget{{AssociationID: binding.ID, TargetID: binding.Routes[0].ID, Enabled: true, Weight: *priceMoney(t, "0.5")}}}
	request := domain.ReferenceWrite{DraftRevision: d.Revision, Reference: rule}
	var preview domain.ReferenceResult
	f.call("POST", "live/models/"+m.ID+"/reference/preview", request, 200, &preview)
	if preview.Suggested == nil || preview.Suggested.PerRequest.String() != "0.0102" {
		t.Fatal(preview)
	}
	manual := domain.FormalQuote{BillingType: domain.RequestBilling, QuoteAmounts: domain.QuoteAmounts{PerRequest: priceMoney(t, "0.01")}}
	request.Price = &manual
	request.Snapshots = map[string]string{ch: preview.Snapshots[ch]}
	f.call("PUT", "live/models/"+m.ID+"/reference", request, 200, &d)
	if d.Config.Prices[0].PerRequest.String() != "0.01" || d.Config.Prices[0].Currency != "CNY" {
		t.Fatal(d.Config.Prices)
	}
	public, _ := f.publicGet("/api/pricing", nil, 200)
	if !strings.Contains(string(public), `fixed(0.01)`) || !strings.Contains(string(public), `"billing_mode":"tiered_expr"`) {
		t.Fatal(string(public))
	}
	f.call("PUT", "live/pricing-export", domain.PricingExportWrite{DraftRevision: d.Revision, Export: &domain.PricingExport{Mode: "cny", CNYPerUnit: *priceMoney(t, "1")}}, 410, nil)
	if f.live().Revision != d.Revision {
		t.Fatal("retired export endpoint mutated configuration")
	}
	request.DraftRevision = d.Revision
	request.Price = nil
	request.Refresh = true
	f.call("POST", "live/models/"+m.ID+"/reference/preview", request, 200, &preview)
	if f.live().Config.Prices[0].PerRequest.String() != "0.01" {
		t.Fatal("refresh changed formal")
	}
	request.Price = &manual
	f.call("PUT", "live/models/"+m.ID+"/reference", request, 409, nil)
	request.Snapshots = preview.Snapshots
	request.DraftRevision = d.Revision
	f.call("PUT", "live/models/"+m.ID+"/reference", request, 200, &d)
	// Removing a route prunes its reference rule without affecting final money.
	edit := modelRequest(t, ch, "renamed-public")
	edit.DraftRevision = d.Revision
	edit.Routes = m.Routes[1:]
	edit.Price = nil
	f.call("PATCH", "live/models/"+m.ID, edit, 200, &d)
	if len(d.Config.Models[0].ReferencePricing.Targets) != 0 || d.Config.Prices[0].PerRequest.String() != "0.01" {
		t.Fatal("reference pruning or rename lost money")
	}
}
func TestSourceTestReadOnlyHeaderPatchAndManualImport(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.publish()
	d := f.live()
	val := "fake-token"
	req := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "import", Group: "default", UnitsPerCNY: *priceMoney(t, "1"), DisplayMultiplier: *priceMoney(t, "1")}, Headers: map[string]*string{"Authorization": &val}}
	content := `{"success":true,"group_ratio":{"default":1},"data":[{"model_name":"x","quota_type":1,"model_price":0.1,"enable_groups":["default"]}]}`
	count := f.count("config_versions")
	f.call("POST", "live/channels/"+ch+"/pricing-source/test", domain.PricingFetchRequest{DraftRevision: d.Revision, Candidate: &req, Content: content}, 200, nil)
	if f.count("config_versions") != count || f.count("pricing_secrets") != 0 {
		t.Fatal("source test wrote configuration")
	}
	f.call("PUT", "live/channels/"+ch+"/pricing-source", req, 200, &d)
	f.call("POST", "live/channels/"+ch+"/pricing-snapshots", domain.PricingFetchRequest{DraftRevision: d.Revision, Content: content}, 200, nil)
	var snapshot domain.PricingResult
	f.call("GET", "live/channels/"+ch+"/pricing-snapshots", nil, 200, &snapshot)
	if len(snapshot.Items) != 1 {
		t.Fatal(snapshot)
	}
	req.DraftRevision = d.Revision
	req.Headers = map[string]*string{"authorization": nil}
	f.call("PUT", "live/channels/"+ch+"/pricing-source", req, 200, &d)
	if f.live().Config.Channels[0].PricingSource.SecretRef != "" {
		t.Fatal("header not removed")
	}
	f.call("GET", "live/channels/"+ch+"/pricing-snapshots", nil, 404, nil)
}

func TestPricingHeadersExplicitReadOnlyReveal(t *testing.T) {
	f := entitySetup(t)
	id := f.channel()
	f.publish()
	d := f.live()
	cookie, token := "fake-reveal-cookie", "Bearer fake-reveal-token"
	req := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "remote", URL: "https://supplier.test/api/pricing", Group: "default", UnitsPerCNY: *priceMoney(t, "1"), DisplayMultiplier: *priceMoney(t, "1")}, Headers: map[string]*string{"Cookie": &cookie, "Authorization": &token}}
	f.call("PUT", "live/channels/"+id+"/pricing-source", req, 200, &d)
	count, ver, audits := f.count("pricing_secrets"), f.count("config_versions"), f.count("operation_audits")
	var revealed domain.PricingHeadersView
	f.call("POST", "live/channels/"+id+"/pricing-source/headers", domain.RevisionRequest{DraftRevision: d.Revision}, 200, &revealed)
	if revealed.Headers["Cookie"] != cookie || revealed.Headers["Authorization"] != token {
		t.Fatal("missing revealed header")
	}
	for _, path := range []string{"live/draft", "channels"} {
		body := f.call("GET", path, nil, 200, nil)
		if strings.Contains(body, cookie) || strings.Contains(body, token) {
			t.Fatal("secret leaked through ordinary config")
		}
	}
	f.call("POST", "live/channels/"+id+"/pricing-source/headers", domain.RevisionRequest{DraftRevision: d.Revision - 1}, 409, nil)
	f.call("GET", "live/channels/"+id+"/pricing-source/headers", nil, 405, nil)
	f.call("POST", "live/channels/ch_unknown/pricing-source/headers", domain.RevisionRequest{DraftRevision: d.Revision}, 404, nil)
	res, e := http.Get(f.http.URL + "/api/admin/live/channels/" + id + "/pricing-source/headers")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("reveal without admin auth")
	}
	if f.live().Revision != d.Revision || f.count("pricing_secrets") != count || f.count("config_versions") != ver || f.count("operation_audits") != audits || f.count("pricing_snapshots") != 0 {
		t.Fatal("reveal changed persistence")
	}
}
