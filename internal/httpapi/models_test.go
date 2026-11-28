package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
)

func priceMoney(t *testing.T, s string) *domain.Money {
	t.Helper()
	v, e := domain.ParseMoney(s)
	if e != nil {
		t.Fatal(e)
	}
	return &v
}
func modelRequest(t *testing.T, ch, name string) domain.ModelWrite {
	return domain.ModelWrite{ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: name, ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.Weighted, Routes: []domain.TargetRoute{{DownstreamName: name + "-one", Enabled: true, Weight: 3}, {DownstreamName: name + "-two", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{BillingType: domain.TokenBilling, Input: priceMoney(t, "2"), Output: priceMoney(t, "10"), CacheRead: priceMoney(t, "0.2"), CacheWrite: priceMoney(t, "2.5")}}
}
func (f *entityFixture) model(ch, name string) domain.Model {
	f.t.Helper()
	req := modelRequest(f.t, ch, name)
	req.DraftRevision = f.draft().Revision
	var d domain.Draft
	f.call("POST", "models", req, 200, &d)
	return d.Config.Models[len(d.Config.Models)-1]
}
func TestModelMappingIdentityValidationAndPagination(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "public-a")
	other := f.model(ch, "public-b")
	if m.Routes[0].ID == "" || m.Routes[0].ID == m.Routes[1].ID {
		t.Fatal("target identity missing")
	}
	var page domain.ModelPage
	f.call("GET", "models?limit=1", nil, 200, &page)
	if len(page.Items) != 1 || page.Total != 2 || page.NextCursor == nil {
		t.Fatal("bad first model page")
	}
	cursor := *page.NextCursor
	f.call("GET", "models?limit=1&cursor="+cursor, nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != other.ID || page.NextCursor != nil {
		t.Fatal("bad last model page")
	}
	before := f.draft()
	active, _ := json.Marshal(before.Config)
	f.exec(`UPDATE config_versions SET config_json=? WHERE id=1`, string(active))
	f.call("GET", "models?query=public-a", nil, 200, &page)
	if len(page.Items) != 1 || !page.Items[0].Published {
		t.Fatal("published membership not detected")
	}
	for _, kind := range []string{"duplicate_name", "duplicate_target", "foreign_route", "duplicate_id", "disabled_all", "zero_weight", "protocol", "missing_channel"} {
		req := modelRequest(t, ch, "public-a")
		req.DraftRevision = f.draft().Revision
		req.Routes = append([]domain.TargetRoute{}, m.Routes...)
		switch kind {
		case "duplicate_name":
			req.PublicName = other.PublicName
		case "duplicate_target":
			req.Routes[1].DownstreamName = req.Routes[0].DownstreamName
		case "foreign_route":
			req.Routes[0].ID = other.Routes[0].ID
		case "duplicate_id":
			req.Routes[1].ID = req.Routes[0].ID
		case "disabled_all":
			for i := range req.Routes {
				req.Routes[i].Enabled = false
			}
		case "zero_weight":
			req.Routes[0].Weight = 0
		case "protocol":
			req.Protocols = []domain.Protocol{domain.Gemini}
		case "missing_channel":
			req.ChannelID = "other-channel"
		}
		f.call("PATCH", "models/"+m.ID, req, 422, nil)
	}
	req := modelRequest(t, ch, "renamed")
	req.DraftRevision = f.draft().Revision
	req.Routes = append([]domain.TargetRoute{}, m.Routes...)
	req.Routes[0].DownstreamName = "new-target"
	req.Routes[1].Enabled = false
	var updated domain.Draft
	f.call("PATCH", "models/"+m.ID, req, 200, &updated)
	if updated.Config.Models[0].Routes[0].ID != m.Routes[0].ID || len(updated.Config.Prices) != 2 {
		t.Fatal("model edit lost stable identity or single price")
	}
	f.call("GET", "models?cursor="+cursor, nil, 409, nil)
	f.call("PATCH", "models/"+m.ID, req, 409, nil)
	var raw string
	f.db.QueryRow(`SELECT config_json FROM config_versions WHERE id=1`).Scan(&raw)
	if raw != string(active) {
		t.Fatal("model editing affected active version")
	}
	f.call("DELETE", "models/"+m.ID, domain.RevisionRequest{DraftRevision: f.draft().Revision}, 200, &updated)
	if len(updated.Config.Models) != 1 || len(updated.Config.Prices) != 1 || updated.Config.Prices[0].ModelID != other.ID {
		t.Fatal("model delete did not remove its price")
	}
}
func TestPricePresenceExactBatchPreviewAndAtomicSave(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	a := f.model(ch, "a")
	b := f.model(ch, "b")
	c := f.model(ch, "call")
	requestBilling := domain.RequestBilling
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: f.draft().Revision, Items: []domain.PricePatch{{ModelID: c.ID, BillingType: &requestBilling, Values: map[string]*domain.Money{domain.RequestPriceField: priceMoney(t, "0.1")}}}}, 200, nil)
	rev := f.draft().Revision
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: rev, Items: []domain.PricePatch{{ModelID: a.ID, Values: map[string]*domain.Money{domain.TokenPriceFields[0]: priceMoney(t, "0.1"), domain.TokenPriceFields[2]: nil}}}}, 200, nil)
	d := f.draft()
	p := d.Config.Prices[0]
	if p.Input.String() != "0.1" || p.Output.String() != "10" || p.CacheRead != nil {
		t.Fatal("presence rules lost")
	}
	req := domain.BatchPriceRequest{DraftRevision: d.Revision, ModelIDs: []string{a.ID, b.ID, c.ID}, Fields: []string{domain.TokenPriceFields[0], domain.TokenPriceFields[2]}, Operation: "multiply", Value: priceMoney(t, "3")}
	audits := f.count("operation_audits")
	var preview domain.BatchPriceResult
	f.call("POST", "prices/preview", req, 200, &preview)
	if f.draft().Revision != d.Revision || f.count("operation_audits") != audits {
		t.Fatal("preview mutated storage")
	}
	if preview.Items[0].Changes[0].After.String() != "0.3" || preview.Items[0].Changes[1].Skipped != "missing_price" || preview.Items[2].Skipped != "billing_not_applicable" {
		t.Fatal("batch math/applicability invalid")
	}
	var applied domain.BatchPriceResult
	f.call("POST", "prices/apply", req, 200, &applied)
	beforeItems, _ := json.Marshal(preview.Items)
	afterItems, _ := json.Marshal(applied.Items)
	if string(beforeItems) != string(afterItems) || applied.DraftRevision != d.Revision+1 {
		t.Fatal("saved result differs from preview")
	}
	f.call("POST", "prices/apply", req, 409, nil)
	req.DraftRevision = f.draft().Revision
	req.Value = priceMoney(t, "1")
	rev = req.DraftRevision
	audits = f.count("operation_audits")
	f.call("POST", "prices/apply", req, 200, &applied)
	if !applied.NoChanges || applied.DraftRevision != rev || f.count("operation_audits") != audits {
		t.Fatal("no-op created version/audit")
	}
	// Deselection is represented by the server's exact model_ids scope.
	req.ModelIDs = []string{a.ID}
	req.Operation = "set"
	req.Value = priceMoney(t, "0")
	req.Fields = domain.TokenPriceFields
	req.ConfirmFree = true
	f.call("POST", "prices/apply", req, 200, &applied)
	d = f.draft()
	if err := d.Config.Prices[0].ValidatePublish(); err != nil {
		t.Fatal(err)
	}
	if d.Config.Prices[1].Input.String() != "6" || d.Config.Prices[2].PerRequest.String() != "0.1" {
		t.Fatal("unselected/other billing changed")
	}
	max := priceMoney(t, "9223372036.854775807")
	f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: b.ID, Values: map[string]*domain.Money{domain.TokenPriceFields[0]: max}}}}, 200, nil)
	d = f.draft()
	raw, _ := json.Marshal(d)
	audits = f.count("operation_audits")
	req = domain.BatchPriceRequest{DraftRevision: d.Revision, ModelIDs: []string{a.ID, b.ID}, Fields: []string{domain.TokenPriceFields[0]}, Operation: "add", Value: priceMoney(t, "1")}
	f.call("POST", "prices/apply", req, 422, nil)
	now, _ := json.Marshal(f.draft())
	if string(now) != string(raw) || f.count("operation_audits") != audits {
		t.Fatal("overflow partially persisted")
	}
	for _, value := range []any{"-1", "0.1234567891", 0.1} {
		f.call("POST", "prices/apply", map[string]any{"draft_revision": d.Revision, "model_ids": []string{a.ID}, "fields": []string{domain.TokenPriceFields[0]}, "operation": "set", "value": value, "confirm_free": false}, 400, nil)
	}
}
func TestModelAndPriceProducersRollBackOnAuditFailure(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	m := f.model(ch, "original")
	f.exec(`CREATE TRIGGER reject_model_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'injected'); END`)
	for _, op := range []string{"create", "edit", "delete", "price", "batch"} {
		d := f.draft()
		raw, _ := json.Marshal(d)
		audits := f.count("operation_audits")
		switch op {
		case "create":
			req := modelRequest(t, ch, "new")
			req.DraftRevision = d.Revision
			f.call("POST", "models", req, 503, nil)
		case "edit":
			req := modelRequest(t, ch, "edited")
			req.DraftRevision = d.Revision
			req.Routes = m.Routes
			f.call("PATCH", "models/"+m.ID, req, 503, nil)
		case "delete":
			f.call("DELETE", "models/"+m.ID, domain.RevisionRequest{DraftRevision: d.Revision}, 503, nil)
		case "price":
			f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: d.Revision, Items: []domain.PricePatch{{ModelID: m.ID, Values: map[string]*domain.Money{domain.TokenPriceFields[0]: priceMoney(t, "4")}}}}, 503, nil)
		case "batch":
			f.call("POST", "prices/apply", domain.BatchPriceRequest{DraftRevision: d.Revision, ModelIDs: []string{m.ID}, Fields: []string{domain.TokenPriceFields[0]}, Operation: "multiply", Value: priceMoney(t, "2")}, 503, nil)
		}
		now, _ := json.Marshal(f.draft())
		if string(now) != string(raw) || f.count("operation_audits") != audits {
			t.Fatal("partial write after audit failure " + op)
		}
	}
}
func TestModelUnknownRouteFieldsRejected(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	req := modelRequest(t, ch, "x")
	raw, _ := json.Marshal(req)
	var value map[string]any
	json.Unmarshal(raw, &value)
	value["draft_revision"] = f.draft().Revision
	value["routes"].([]any)[0].(map[string]any)["channel_id"] = "another"
	f.call("POST", "models", value, 400, nil)
	for _, mode := range []string{"bad", "weighted"} {
		req := modelRequest(t, ch, fmt.Sprint(mode))
		req.DraftRevision = f.draft().Revision
		if mode == "bad" {
			req.RoutingStrategy = domain.RoutingStrategy(mode)
			f.call("POST", "models", req, 400, nil)
		} else {
			req.Protocols = []domain.Protocol{domain.Chat, domain.Chat}
			f.call("POST", "models", req, 422, nil)
		}
	}
}
