package httpapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestDiagnosticAdminReadOnlyBodyAndCorrelation(t *testing.T) {
	f := entitySetup(t)
	id := strings.Repeat("a", 32)
	raw := []byte(`{"messages":[{"content":"private-customer-prompt"}],"stop":["tail"]}`)
	record := domain.Diagnostic{RequestID: id, TraceID: "entry", CallerRequestID: "silvermoon", Layer: "prism_gate", StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Inbound: diagnostic.Compress(raw)}
	if e := f.repo.WriteDiagnostics(context.Background(), []domain.Diagnostic{record}); e != nil {
		t.Fatal(e)
	}
	before, e := f.repo.Draft(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"diagnostics/" + id, "diagnostics/entry", "diagnostics/silvermoon"} {
		var out struct {
			Records []domain.Diagnostic `json:"records"`
		}
		body := f.call("GET", path, nil, 200, &out)
		if len(out.Records) != 1 || strings.Contains(body, "private-customer-prompt") {
			t.Fatal(out, body)
		}
	}
	f.call("POST", "diagnostics/"+id, nil, 405, nil)
	for _, auth := range []bool{false, true} {
		req, _ := http.NewRequest("GET", f.http.URL+"/api/admin/diagnostics/"+id+"/body?attempt=0&kind=inbound", nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+f.admin)
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !auth {
			if resp.StatusCode != 401 || strings.Contains(string(got), "private-customer-prompt") {
				t.Fatal(resp.StatusCode)
			}
		} else if resp.StatusCode != 200 || string(got) != string(raw) || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal(resp.StatusCode, string(got))
		}
	}
	after, e := f.repo.Draft(context.Background())
	if e != nil || after.Revision != before.Revision {
		t.Fatal("diagnostic read wrote config", e)
	}
}
