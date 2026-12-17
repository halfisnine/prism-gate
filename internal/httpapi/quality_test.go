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

func TestQualitySourceCASReadOnlySnapshotsFailureAndIdentity(t *testing.T) {
	f := entitySetup(t)
	id := f.channel()
	f.model(id, "quality-public")
	f.publish()
	d := f.live()
	original := d.Config.Models[0]
	originalPrices, _ := json.Marshal(d.Config.Prices)
	var fail atomic.Bool
	var calls atomic.Int32
	var block atomic.Bool
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Cookie") != "fake-quality-session" {
			t.Error("missing independent authentication")
		}
		if r.URL.Query().Get("hours") == "" {
			t.Error("missing hours")
		}
		if block.Load() {
			entered <- struct{}{}
			<-release
		}
		if fail.Load() {
			w.WriteHeader(401)
			w.Write([]byte("secret-response"))
			return
		}
		if r.URL.Path == "/api/perf-metrics" {
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"model_name": r.URL.Query().Get("model"), "groups": []map[string]any{{"group": "default", "success_rate": 99, "avg_ttft_ms": 0, "series": []map[string]any{{"ts": 100, "avg_tps": 20}}}}}})
			return
		}
		w.Write([]byte(`{"success":true,"data":{"models":[{"model_name":"native","success_rate":99,"avg_latency_ms":0},{"model_name":"[测试]native"}]}}`))
	}))
	defer provider.Close()
	cookie := "fake-quality-session"
	req := domain.QualitySourceWrite{DraftRevision: d.Revision, Source: domain.QualitySource{Enabled: true, URL: provider.URL + "/api/perf-metrics/summary", Auth: "custom"}, Headers: map[string]*string{"Cookie": &cookie}}
	before := f.count("config_versions")
	var out domain.QualitySnapshot
	f.call("POST", "live/channels/"+id+"/quality-source/test", domain.QualityFetchRequest{DraftRevision: d.Revision, Candidate: &req}, 200, &out)
	if f.count("config_versions") != before || f.count("quality_secrets") != 0 || f.count("quality_snapshots") != 0 || len(out.Result.Models) != 2 {
		t.Fatal("test mutated state", out)
	}
	body := f.call("PUT", "live/channels/"+id+"/quality-source", req, 200, &d)
	if strings.Contains(body, cookie) || len(d.Config.Channels[0].QualitySource.HeaderNames) != 1 || d.Config.Channels[0].QualitySource.Hours != 24 {
		t.Fatal("secret/default", body)
	}
	f.call("PUT", "live/channels/"+id+"/quality-source", req, 409, nil)
	rev := d.Revision
	f.call("POST", "live/channels/"+id+"/quality-snapshots", domain.QualityFetchRequest{DraftRevision: rev}, 200, &out)
	successAt := out.Result.FetchedAt
	f.call("GET", "live/channels/"+id+"/quality-snapshots", nil, 200, &out)
	if f.live().Revision != rev || out.Result.Models[1].SuccessRate != nil || out.Result.Models[0].AvgLatencyMS == nil {
		t.Fatal("missing/zero/version")
	}
	fail.Store(true)
	f.call("POST", "live/channels/"+id+"/quality-snapshots", domain.QualityFetchRequest{DraftRevision: rev}, 200, &out)
	if out.Error == "" || out.Result == nil || out.Result.FetchedAt != successAt || strings.Contains(out.Error, "secret-response") {
		t.Fatal("last successful result not retained", out)
	}
	f.call("GET", "live/channels/"+id+"/quality-snapshots?hours=1", nil, 404, nil)
	f.call("GET", "live/channels/"+id+"/quality-snapshots?hours=2", nil, 422, nil)
	fail.Store(false)
	var detail domain.QualityDetail
	f.call("GET", "live/channels/"+id+"/quality-detail?model=native&hours=3", nil, 200, &detail)
	if detail.ModelName != "native" || len(detail.Groups) != 1 || detail.Groups[0].AvgTTFTMS == nil {
		t.Fatal(detail)
	}
	beforeCalls := calls.Load()
	f.call("POST", "live/channels/"+id+"/quality-snapshots", domain.QualityFetchRequest{DraftRevision: rev, Candidate: &req}, 422, nil)
	if calls.Load() != beforeCalls {
		t.Fatal("invalid refresh still fetched")
	}
	// A configuration save while the upstream request is outstanding rejects its snapshot.
	block.Store(true)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		raw, _ := json.Marshal(domain.QualityFetchRequest{DraftRevision: rev})
		r := httptest.NewRequest("POST", "/api/admin/live/channels/"+id+"/quality-snapshots", strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+f.admin)
		w := httptest.NewRecorder()
		f.server.Handler().ServeHTTP(w, r)
		done <- w
	}()
	<-entered
	req.DraftRevision = rev
	req.Headers = nil
	req.Source.Enabled = false
	f.call("PUT", "live/channels/"+id+"/quality-source", req, 200, &d)
	close(release)
	w := <-done
	if w.Code != 409 {
		t.Fatal("stale fetch saved", w.Code, w.Body.String())
	}
	final := f.live()
	a, _ := json.Marshal(final.Config.Models[0])
	b, _ := json.Marshal(original)
	finalPrices, _ := json.Marshal(final.Config.Prices)
	if string(a) != string(b) || string(finalPrices) != string(originalPrices) {
		t.Fatal("quality changed routing/prices")
	}
}
func TestQualityPricingAuthenticationOriginIsolation(t *testing.T) {
	f := entitySetup(t)
	id := f.channel()
	f.publish()
	d := f.live()
	one := priceMoney(t, "1")
	secret := "fake-private-price-cookie"
	req := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "remote", URL: "https://supplier.test/api/pricing", Group: "default", UnitsPerCNY: *one, DisplayMultiplier: *one}, Headers: map[string]*string{"Cookie": &secret}}
	f.call("PUT", "live/channels/"+id+"/pricing-source", req, 200, &d)
	q := domain.QualitySourceWrite{DraftRevision: d.Revision, Source: domain.QualitySource{Enabled: true, URL: "https://other.test/api/perf-metrics/summary", Auth: "pricing"}}
	f.call("PUT", "live/channels/"+id+"/quality-source", q, 422, nil)
	f.call("POST", "live/channels/"+id+"/quality-source/test", domain.QualityFetchRequest{DraftRevision: d.Revision, Candidate: &q}, 422, nil)
	q.Source.URL = "https://supplier.test/api/perf-metrics/summary"
	f.call("PUT", "live/channels/"+id+"/quality-source", q, 200, &d)
	if strings.Contains(f.call("GET", "live/draft", nil, 200, nil), secret) {
		t.Fatal("inherited credential leaked")
	}
}

func TestQualityInheritedCredentialsAndNoAuth(t *testing.T) {
	f := entitySetup(t)
	id := f.channel()
	f.publish()
	d := f.live()
	expectedCookie := "inherited-quality-cookie"
	wantAuth := true
	calls := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if (r.Header.Get("Cookie") == expectedCookie) != wantAuth {
			t.Error("quality authentication mode mismatch")
		}
		w.Write([]byte(`{"success":true,"data":{"models":[]}}`))
	}))
	defer provider.Close()
	one := priceMoney(t, "1")
	p := domain.PricingSourceWrite{DraftRevision: d.Revision, Source: domain.PricingSource{Mode: "remote", URL: provider.URL + "/api/pricing", Group: "default", UnitsPerCNY: *one, DisplayMultiplier: *one}, Headers: map[string]*string{"Cookie": &expectedCookie}}
	f.call("PUT", "live/channels/"+id+"/pricing-source", p, 200, &d)
	q := domain.QualitySourceWrite{DraftRevision: d.Revision, Source: domain.QualitySource{Enabled: true, URL: provider.URL + "/api/perf-metrics/summary", Auth: "pricing"}}
	f.call("PUT", "live/channels/"+id+"/quality-source", q, 200, &d)
	f.call("POST", "live/channels/"+id+"/quality-snapshots", domain.QualityFetchRequest{DraftRevision: d.Revision}, 200, nil)
	p.DraftRevision = d.Revision
	p.Headers = nil
	p.Source.URL = "https://other.test/api/pricing"
	p.ClearHeaders = true
	f.call("PUT", "live/channels/"+id+"/pricing-source", p, 200, &d)
	f.call("GET", "live/channels/"+id+"/quality-snapshots", nil, 404, nil)
	var out domain.QualitySnapshot
	f.call("POST", "live/channels/"+id+"/quality-snapshots", domain.QualityFetchRequest{DraftRevision: d.Revision}, 200, &out)
	if out.Error == "" || calls != 1 {
		t.Fatal("changed pricing origin leaked credential/fetched")
	}
	out = domain.QualitySnapshot{}
	wantAuth = false
	q.Source.Auth = "none"
	q.DraftRevision = d.Revision
	f.call("PUT", "live/channels/"+id+"/quality-source", q, 200, &d)
	f.call("POST", "live/channels/"+id+"/quality-snapshots", domain.QualityFetchRequest{DraftRevision: d.Revision}, 200, &out)
	if out.Error != "" || calls != 2 {
		t.Fatal("noauth failed")
	}
	// Normal channel edits preserve its independent quality source.
	request := domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: channelInput()}
	request.Name = "renamed"
	f.call("PATCH", "live/channels/"+id, request, 200, &d)
	if d.Config.Channels[0].QualitySource == nil || !d.Config.Channels[0].QualitySource.Enabled {
		t.Fatal("channel edit lost quality source")
	}
	res, e := http.Get(f.http.URL + "/api/admin/live/channels/" + id + "/quality-snapshots")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("unauthenticated quality read", res.StatusCode)
	}
}

func TestQualityUnsavedDetailUsesCandidateReadOnly(t *testing.T) {
	f := entitySetup(t)
	id := f.channel()
	f.publish()
	d := f.live()
	var calls atomic.Int32
	cookie := "fake-unsaved-detail-session"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Cookie") != cookie || r.URL.Query().Get("model") != "[满血A]gemini-3.8-flash" || r.URL.Query().Get("hours") != "3" || r.URL.Path != "/api/perf-metrics" {
			t.Error("wrong candidate/detail request")
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"model_name": r.URL.Query().Get("model"), "groups": []map[string]any{{"group": "default", "success_rate": 98.5}}}})
	}))
	defer provider.Close()
	candidate := domain.QualitySourceWrite{DraftRevision: d.Revision, Source: domain.QualitySource{Enabled: true, URL: provider.URL + "/api/perf-metrics/summary", Auth: "custom"}, Headers: map[string]*string{"Cookie": &cookie}}
	req := domain.QualityDetailTestRequest{DraftRevision: d.Revision, Hours: 3, Model: "[满血A]gemini-3.8-flash", Candidate: &candidate}
	versions := f.count("config_versions")
	audits := f.count("operation_audits")
	var detail domain.QualityDetail
	body := f.call("POST", "live/channels/"+id+"/quality-detail/test", req, 200, &detail)
	if len(detail.Groups) != 1 || detail.Hours != 3 || strings.Contains(body, cookie) {
		t.Fatal("candidate detail result", body)
	}
	if f.count("config_versions") != versions || f.count("operation_audits") != audits || f.count("quality_secrets") != 0 || f.count("quality_snapshots") != 0 || f.live().Revision != d.Revision {
		t.Fatal("detail test mutated persistence")
	}
	req.DraftRevision--
	f.call("POST", "live/channels/"+id+"/quality-detail/test", req, 409, nil)
	req.DraftRevision = d.Revision
	req.Model = ""
	f.call("POST", "live/channels/"+id+"/quality-detail/test", req, 422, nil)
	req.Model = "valid"
	req.Candidate.Source.Auth = "pricing"
	f.call("POST", "live/channels/"+id+"/quality-detail/test", req, 422, nil)
	if calls.Load() != 1 {
		t.Fatal("invalid detail fetched")
	}
}
