package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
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

func TestDiagnosticResponsePreviewAndDownload(t *testing.T) {
	f := entitySetup(t)
	raw := append(bytes.Repeat([]byte("middle"), 16000), []byte("RESPONSE-END")...)
	r := diagnostic.New(strings.Repeat("c", 32), "", "", 1)
	body := r.Body(io.NopCloser(bytes.NewReader(raw)))
	io.Copy(io.Discard, body)
	body.Close()
	d := r.Finish("provider_error")
	if err := f.repo.WriteDiagnostics(context.Background(), []domain.Diagnostic{d}); err != nil {
		t.Fatal(err)
	}
	var p domain.DiagnosticPreviewResult
	f.call("GET", "diagnostics/"+d.RequestID+"/preview?attempt=1", nil, 200, &p)
	if len(p.Segments) != 2 || !strings.HasSuffix(decodePreview(t, p.Segments[1].Data), "RESPONSE-END") {
		t.Fatal(p)
	}
	f.call("GET", "diagnostics/"+d.RequestID+"/preview?attempt=bad", nil, 400, nil)
	req, _ := http.NewRequest("GET", f.http.URL+"/api/admin/diagnostics/"+d.RequestID+"/body?attempt=1&kind=response", nil)
	req.Header.Set("Authorization", "Bearer "+f.admin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !bytes.Equal(got, raw) {
		t.Fatal(resp.StatusCode)
	}
}

func decodePreview(t *testing.T, s string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
