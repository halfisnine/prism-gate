package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/testcontract"
)

func (f *entityFixture) toolChannel(base string) (string, []string) {
	ch := f.channel()
	keys := f.importKey(ch, "lines", "tool-a\ntool-b")
	in := channelInput()
	in.BaseURL = base
	in.Protocols = []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	ids := []string{}
	for _, item := range keys.Items {
		ids = append(ids, item.KeyID)
	}
	return ch, ids
}
func (f *entityFixture) publicGet(path string, headers http.Header, want int) ([]byte, http.Header) {
	f.t.Helper()
	r, _ := http.NewRequest("GET", f.http.URL+path, nil)
	r.Header = headers.Clone()
	res, err := f.http.Client().Do(r)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		f.t.Fatalf("%s got %d want %d %s", path, res.StatusCode, want, raw)
	}
	return raw, res.Header
}
func TestPublishedCatalogNativePaginationVersionsAndStoppedKeys(t *testing.T) {
	f := entitySetup(t)
	ch, keys := f.toolChannel("https://downstream-private.example")
	for _, name := range []string{"alpha", "beta", "gamma"} {
		m := f.model(ch, name)
		f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: f.draft().Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: name, ChannelID: ch, Protocols: []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini}, RoutingStrategy: m.RoutingStrategy, Routes: m.Routes}}, 200, nil)
	}
	f.publish()
	headers := http.Header{"Authorization": {"Bearer " + f.server.config.Auth.UpstreamKeys[0].Value}}
	raw, h := f.publicGet("/v1/models", headers, 200)
	if strings.Contains(string(raw), "target-") || strings.Contains(string(raw), "downstream-private") || !strings.Contains(string(raw), "openai-response") {
		t.Fatal(string(raw))
	}
	var open struct {
		Data    []struct{ ID string }
		Version int `json:"config_version"`
	}
	if json.Unmarshal(raw, &open) != nil || len(open.Data) != 3 {
		t.Fatal(string(raw))
	}
	_, singleHeaders := f.publicGet("/v1/models/beta", headers, 200)
	if singleHeaders.Get("ETag") == h.Get("ETag") {
		t.Fatal("list/single etag collision")
	}
	f.publicGet("/v1/models/missing", headers, 404)
	conditional := headers.Clone()
	conditional.Set("If-None-Match", h.Get("ETag"))
	f.publicGet("/v1/models", conditional, 304)
	for _, key := range keys {
		state, _ := f.server.states.Read(context.Background(), key)
		f.server.states.Change(context.Background(), key, state.Revision, false, "manual", false)
	}
	stopped, _ := f.publicGet("/v1/models", headers, 200)
	if string(raw) != string(stopped) {
		t.Fatal("stopped keys removed model")
	}
	messages := headers.Clone()
	messages.Set("Anthropic-Version", "2023-06-01")
	raw, _ = f.publicGet("/v1/models?limit=1", messages, 200)
	var msg struct {
		Data    []struct{ ID string }
		HasMore bool   `json:"has_more"`
		LastID  string `json:"last_id"`
	}
	if json.Unmarshal(raw, &msg) != nil || len(msg.Data) != 1 || !msg.HasMore || msg.LastID != "alpha" {
		t.Fatal(string(raw))
	}
	raw, _ = f.publicGet("/v1/models?limit=1&after_id=alpha", messages, 200)
	if !strings.Contains(string(raw), `"id":"beta"`) {
		t.Fatal(string(raw))
	}
	raw, _ = f.publicGet("/v1/models?limit=1&before_id=gamma", messages, 200)
	if !strings.Contains(string(raw), `"id":"beta"`) || !strings.Contains(string(raw), `"has_more":true`) {
		t.Fatal(string(raw))
	}
	raw, _ = f.publicGet("/v1beta/models?pageSize=1", headers, 200)
	var gem struct {
		Models []struct{ Name string }
		Next   string `json:"nextPageToken"`
	}
	if json.Unmarshal(raw, &gem) != nil || len(gem.Models) != 1 || gem.Next == "" || gem.Models[0].Name != "models/alpha" {
		t.Fatal(string(raw))
	}
	f.publicGet("/v1beta/models?pageSize=1&pageToken="+url.QueryEscape(gem.Next), headers, 200)
	f.publicGet("/v1/models?limit=0", headers, 400)
	f.publicGet("/v1/models?limit=1&limit=2", headers, 400)
	f.publicGet("/v1/models?limit=1001", messages, 400)
	f.publicGet("/v1/models?limit=1&after_id=alpha&before_id=gamma", messages, 400)
	f.model(ch, "unpublished")
	unpublished, _ := f.publicGet("/v1/models", headers, 200)
	if strings.Contains(string(unpublished), "unpublished") {
		t.Fatal("draft leaked")
	}
	f.publish()
	_, newH := f.publicGet("/api/pricing", nil, 200)
	if h.Get("X-PrismGate-Config-Version") == newH.Get("X-PrismGate-Config-Version") {
		t.Fatal("cross publication versions not identifiable")
	}
	f.publicGet("/v1beta/models?pageSize=1&pageToken="+url.QueryEscape(gem.Next), headers, 400)
}
func TestActualPublicPricingUsesFixedSilvermoonParser(t *testing.T) {
	f := entitySetup(t)
	ch, _ := f.toolChannel("https://never-called.example")
	for _, name := range []string{"priced", "per-call", "free"} {
		f.model(ch, name)
	}
	d := f.draft()
	_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for i := range c.Prices {
			p := &c.Prices[i]
			switch c.Models[i].PublicName {
			case "priced":
				p.Input = priceMoney(t, "2")
				p.Output = priceMoney(t, "10")
				p.CacheRead = priceMoney(t, "0.2")
				p.CacheWrite = priceMoney(t, "2.5")
			case "per-call":
				p.BillingType = domain.RequestBilling
				p.PerRequest = priceMoney(t, "0.012345678")
			case "free":
				z := domain.Money(0)
				p.Input = &z
				p.Output = &z
				p.CacheRead = &z
				p.CacheWrite = &z
				p.FreeConfirmed = true
			}
		}
		return []domain.AuditEvent{{Action: domain.AuditPrice, EntityID: "prices"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.publish()
	raw, h := f.publicGet("/api/pricing", nil, 200)
	var body struct{ Data json.RawMessage }
	json.Unmarshal(raw, &body)
	converted, err := testcontract.ParseSilvermoonPricing(body.Data)
	if err != nil {
		t.Fatal(err)
	}
	expressions := converted["billing_expr"].(map[string]any)
	want := map[string]string{"priced": `tier("base", p * 2 + c * 10 + cr * 0.2 + cc * 2.5 + cc1h * 2.5 + cc12h * 2.5)`, "per-call": `tier("request", fixed(0.012345678))`, "free": `tier("base", p * 0 + c * 0 + cr * 0 + cc * 0 + cc1h * 0 + cc12h * 0)`}
	for name, expr := range want {
		if expressions[name] != expr {
			t.Fatal(name, converted)
		}
	}
	if len(converted) != 2 {
		t.Fatal("legacy pricing leaked", converted)
	}
	if strings.Contains(string(raw), "never-called") || strings.Contains(string(raw), "target-") {
		t.Fatal(string(raw))
	}
	conditional := http.Header{"If-None-Match": {h.Get("ETag")}}
	f.publicGet("/api/pricing", conditional, 304)
	var preview struct {
		Version domain.VersionID `json:"config_version"`
		Pricing json.RawMessage  `json:"pricing"`
		Models  json.RawMessage  `json:"models"`
	}
	f.call("GET", "catalog-preview", nil, 200, &preview)
	var a, b any
	json.Unmarshal(raw, &a)
	json.Unmarshal(preview.Pricing, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("preview differs from actual public exporter")
	}
	d = f.draft()
	_, err = f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Prices[0].Output = nil
		return []domain.AuditEvent{{Action: domain.AuditPrice, EntityID: "prices"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	active, _ := f.repo.ActiveVersion(context.Background())
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: domain.VersionID(active)}, 422, nil)
	same, _ := f.publicGet("/api/pricing", nil, 200)
	if string(same) != string(raw) {
		t.Fatal("missing draft price replaced published price")
	}
	// Expression pricing can publish a zero input with an independent positive output.
	d = f.draft()
	_, err = f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		z, one := domain.Money(0), domain.Money(domain.MoneyScale)
		c.Prices[0].Input = &z
		c.Prices[0].Output = &one
		c.Prices[0].CacheRead = &z
		c.Prices[0].CacheWrite = &z
		return []domain.AuditEvent{{Action: domain.AuditPrice, EntityID: "prices"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.call("POST", "draft/publish", domain.PublishRequest{ExpectedDraftRevision: f.draft().Revision, ExpectedActiveVersion: domain.VersionID(active)}, 200, nil)
	same, _ = f.publicGet("/api/pricing", nil, 200)
	if !strings.Contains(string(same), `p * 0 + c * 1`) {
		t.Fatal("zero input positive output not exported", string(same))
	}

}
func TestActualDiscoveryAndProbeAreBoundedReadOnlyManagement(t *testing.T) {
	for _, protocol := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		t.Run(string(protocol), func(t *testing.T) {
			var calls atomic.Int32
			var probe atomic.Bool
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") == "" && r.Header.Get("X-Api-Key") == "" && r.Header.Get("X-Goog-Api-Key") == "" {
					t.Error("missing real credential")
				}
				if r.Method == "GET" {
					switch protocol {
					case domain.Gemini:
						io.WriteString(w, `{"models":[{"name":"models/native-one","supportedGenerationMethods":["generateContent"]}]}`)
					case domain.Messages:
						if r.Header.Get("Anthropic-Version") == "" {
							t.Error("missing native version")
						}
						io.WriteString(w, `{"data":[{"id":"native-one"}],"has_more":false}`)
					default:
						io.WriteString(w, `{"object":"list","data":[{"id":"native-one","supported_endpoint_types":["openai","openai-response"]}]}`)
					}
					return
				}
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "Reply OK.") || strings.Contains(string(body), `"stream":true`) {
					t.Error(string(body))
				}
				if probe.Load() {
					w.WriteHeader(403)
					io.WriteString(w, quotaLogError)
				} else {
					io.WriteString(w, `{"output":[],"choices":[],"content":[],"candidates":[]}`)
				}
			}))
			defer ds.Close()
			f := entitySetup(t)
			ch, keys := f.toolChannel(ds.URL)
			f.model(ch, "public")
			f.publish()
			before := f.draft()
			var discovered domain.DiscoveryResult
			f.call("POST", "channels/"+ch+"/discover-models", domain.DiscoveryRequest{DraftRevision: before.Revision, Protocol: protocol}, 200, &discovered)
			if len(discovered.Items) != 1 || discovered.Items[0].Name != "native-one" {
				t.Fatal(discovered)
			}
			state, _ := f.server.states.Read(context.Background(), keys[0])
			f.server.states.Change(context.Background(), keys[0], state.Revision, false, "manual", false)
			disabled, _ := f.repo.ReadState(context.Background(), keys[0])
			var result domain.ProbeResult
			req := domain.ProbeRequest{DraftRevision: before.Revision, Protocol: protocol, Model: "native-one"}
			f.call("POST", "keys/"+keys[0]+"/probe", req, 200, &result)
			if !result.Success || result.Status != 200 {
				t.Fatal(result)
			}
			after, _ := f.repo.ReadState(context.Background(), keys[0])
			if after.Enabled || after.Revision != disabled.Revision {
				t.Fatal("probe auto-enabled", after)
			}
			probe.Store(true)
			f.call("POST", "keys/"+keys[1]+"/probe", req, 200, &result)
			if result.Success || !strings.Contains(result.ErrorBody, "remaining quota") {
				t.Fatal(result)
			}
			enabled, _ := f.repo.ReadState(context.Background(), keys[1])
			if !enabled.Enabled {
				t.Fatal("probe changed key state")
			}
			d := f.draft()
			if !reflect.DeepEqual(before, d) || calls.Load() != 3 {
				t.Fatal("discovery/probe changed draft", calls.Load())
			}
			logs, _ := f.repo.Logs(context.Background(), domain.LogQuery{Limit: 10})
			if len(logs.Items) != 0 {
				t.Fatal("management probe counted as client request")
			}
			f.call("POST", "keys/"+keys[1]+"/probe", domain.ProbeRequest{DraftRevision: before.Revision - 1, Protocol: protocol, Model: "native-one"}, 409, nil)
		})
	}
}
func TestDiscoveryConcurrencyAndUnsupportedFailure(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var mode atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			entered <- struct{}{}
			<-release
			io.WriteString(w, `{"data":[]}`)
		case 1:
			w.WriteHeader(404)
		case 2:
			io.WriteString(w, `{"error":{"message":"failed"}}`)
		case 3:
			io.WriteString(w, strings.Repeat("x", 2<<20+1))
		}
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, _ := f.toolChannel(ds.URL)
	req := domain.DiscoveryRequest{DraftRevision: f.draft().Revision, Protocol: domain.Chat}
	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func() { f.call("POST", "channels/"+ch+"/discover-models", req, 200, nil); done <- struct{}{} }()
	}
	<-entered
	<-entered
	f.call("POST", "channels/"+ch+"/discover-models", req, 429, nil)
	close(release)
	<-done
	<-done
	mode.Store(1)
	f.call("POST", "channels/"+ch+"/discover-models", req, 501, nil)
	mode.Store(2)
	f.call("POST", "channels/"+ch+"/discover-models", req, 502, nil)
	mode.Store(3)
	f.call("POST", "channels/"+ch+"/discover-models", req, 502, nil)
	// Failure leaves manual model and quote input available.
	f.model(ch, "manual-after-failure")
}

func TestOptionalCachePricesPublishAndSyncIndependently(t *testing.T) {
	f := entitySetup(t)
	ch, _ := f.toolChannel("https://never-called.example")
	m := f.model(ch, "optional-cache")
	f.publish()
	for _, readOn := range []bool{false, true} {
		for _, writeOn := range []bool{false, true} {
			before, _ := f.publicGet("/api/pricing", nil, 200)
			var read, write *domain.Money
			if readOn {
				read = priceMoney(t, "0")
			}
			if writeOn {
				write = priceMoney(t, "2.5")
			}
			f.call("PATCH", "prices", domain.PricesWrite{DraftRevision: f.draft().Revision, Items: []domain.PricePatch{{ModelID: m.ID, Values: map[string]*domain.Money{domain.TokenPriceFields[2]: read, domain.TokenPriceFields[3]: write}}}}, 200, nil)
			same, _ := f.publicGet("/api/pricing", nil, 200)
			if string(same) != string(before) {
				t.Fatal("cache draft changed published pricing")
			}
			f.publish()
			raw, _ := f.publicGet("/api/pricing", nil, 200)
			var body struct{ Data []map[string]json.RawMessage }
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			expr := string(body.Data[0]["billing_expr"])
			for field, enabled := range map[string]bool{"cr": readOn, "cc": writeOn, "cc1h": writeOn, "cc12h": writeOn} {
				if strings.Contains(expr, " + "+field+" * ") != enabled {
					t.Fatalf("%s enabled=%v: %s", field, enabled, raw)
				}
			}
			if readOn && !strings.Contains(expr, "cr * 0") {
				t.Fatal("explicit zero cache lost", expr)
			}
			data, err := json.Marshal(body.Data)
			if err != nil {
				t.Fatal(err)
			}
			converted, err := testcontract.ParseSilvermoonPricing(data)
			if err != nil {
				t.Fatal(err)
			}
			if converted["billing_mode"].(map[string]any)["optional-cache"] != "tiered_expr" || converted["billing_expr"].(map[string]any)["optional-cache"] == "" {
				t.Fatal(converted)
			}
		}
	}
}
