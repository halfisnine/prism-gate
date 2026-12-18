package adapter

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQualitySummaryOldNewMissingAndValidation(t *testing.T) {
	old := `{"success":true,"data":{"models":[{"model_name":"[测试]x","avg_latency_ms":12,"success_rate":0,"recent_success_rates":[null,0,98]},{"model_name":"x"}]}}`
	out, e := ParseQualitySummary([]byte(old), 24)
	if e != nil || len(out.Models) != 2 || out.Models[0].SuccessRate == nil || *out.Models[0].SuccessRate != 0 || out.Models[1].SuccessRate != nil || out.Models[0].AvgTPS != nil {
		t.Fatal(out, e)
	}
	newer := `{"success":true,"data":{"window_start":100,"window_end":200,"models":[{"model_name":"x"}],"recent_success_series":{"x":[{"ts":150,"success_rate":90}]}}}`
	out, e = ParseQualitySummary([]byte(newer), 1)
	if e != nil || len(out.Models[0].RecentSuccessSeries) != 1 || out.WindowStart == nil {
		t.Fatal(out, e)
	}
	for _, raw := range []string{`{"success":false,"data":{"models":[]}}`, `{"success":true,"data":{}}`, `{"success":true,"data":{"models":[{"model_name":"x","success_rate":101}]}}`, `{"success":true,"data":{"models":[{"model_name":"x","avg_tps":-1}]}}`, `{"success":true,"data":{"models":[{"model_name":"x"},{"model_name":"x"}]}}`, `{"success":true,"data":{"models":[{"model_name":"x","recent_success_series":[{"ts":0,"success_rate":0}]}]}}`, strings.Repeat("x", MaxQualityBytes+1)} {
		if _, e := ParseQualitySummary([]byte(raw), 24); e == nil {
			t.Fatalf("accepted invalid %.120s", raw)
		}
	}
	if _, e = ParseQualitySummary([]byte(old), 2); e == nil {
		t.Fatal("invalid hours")
	}
}
func TestQualityDetailAndHTTPBoundaries(t *testing.T) {
	raw := []byte(`{"success":true,"data":{"model_name":"x","groups":[{"group":"default","avg_ttft_ms":0,"series":[{"ts":100,"success_rate":0}]}]}}`)
	out, e := ParseQualityDetail(raw, "x", 24)
	if e != nil || len(out.Groups) != 1 || out.Groups[0].AvgTTFTMS == nil || out.Groups[0].AvgTPS != nil {
		t.Fatal(out, e)
	}
	if _, e = ParseQualityDetail(raw, "different", 24); e == nil {
		t.Fatal("identity mismatch")
	}
	var destinationCalls int
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { destinationCalls++ }))
	defer dst.Close()
	mode := "ok"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "fake-quality-token" || r.URL.Query().Get("hours") != "3" {
			t.Error("header/query mismatch")
		}
		if mode == "redirect" {
			http.Redirect(w, r, dst.URL, 302)
			return
		}
		if mode == "large" {
			w.Write([]byte(strings.Repeat("x", MaxQualityBytes+1)))
			return
		}
		if mode == "fail" {
			w.WriteHeader(401)
			w.Write([]byte("do-not-expose-secret"))
			return
		}
		if r.URL.Path != "/api/perf-metrics" || r.URL.Query().Get("model") != "[测试]x &?" {
			t.Error(r.URL)
		}
		w.Write(raw)
	}))
	defer provider.Close()
	client := NewToolClient()
	defer client.Close()
	src := domain.QualitySource{Enabled: true, Format: "newapi_perf", URL: provider.URL + "/api/perf-metrics/summary", Hours: 24, Auth: "custom"}
	if _, e = client.FetchQuality(context.Background(), src, map[string]string{"Authorization": "fake-quality-token"}, 3, "[测试]x &?"); e != nil {
		t.Fatal(e)
	}
	for _, m := range []string{"redirect", "large", "fail"} {
		mode = m
		_, e = client.FetchQuality(context.Background(), src, map[string]string{"Authorization": "fake-quality-token"}, 3, "x")
		if e == nil || strings.Contains(e.Error(), "do-not-expose-secret") {
			t.Fatal(m, e)
		}
	}
	if destinationCalls != 0 {
		t.Fatal("followed redirect")
	}
}
