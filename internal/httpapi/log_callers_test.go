package httpapi

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogCallerRequestIDAPI(t *testing.T) {
	f := entitySetup(t)
	before := f.draft()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		r := domain.LogRequest{ID: fmt.Sprintf("%032x", i+1), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Model: "caller-model", Result: "error", Protocol: domain.Chat}
		d := domain.Diagnostic{RequestID: r.ID, StartedAt: r.StartedAt, CallerRequestID: "Silvermoon_123"}
		if i == 2 {
			d.CallerRequestID += "suffix"
		}
		if err := f.repo.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); err != nil {
			t.Fatal(err)
		}
		if err := f.repo.WriteDiagnostics(ctx, []domain.Diagnostic{d}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"logs", "live/logs"} {
		var page domain.LogPage
		params := url.Values{"caller_request_id": {" Silvermoon_123 "}, "limit": {"1"}, "model": {"caller-model"}}
		f.call("GET", path+"?"+params.Encode(), nil, 200, &page)
		if len(page.Items) != 1 || page.Items[0].ID != fmt.Sprintf("%032x", 2) || page.NextCursor == nil {
			t.Fatal(page)
		}
		params.Set("before", *page.NextCursor)
		f.call("GET", path+"?"+params.Encode(), nil, 200, &page)
		if len(page.Items) != 1 || page.Items[0].ID != fmt.Sprintf("%032x", 1) || page.NextCursor != nil {
			t.Fatal(page)
		}
		for _, id := range []string{"Silvermoon_12", "silvermoon_123", "missing"} {
			f.call("GET", path+"?caller_request_id="+url.QueryEscape(id), nil, 200, &page)
			if len(page.Items) != 0 {
				t.Fatal("not an exact caller match", page)
			}
		}
		for _, raw := range []string{"caller_request_id=one&caller_request_id=two", "caller_request_id=invalid%2Fid", "caller_request_id=" + strings.Repeat("a", 129)} {
			f.call("GET", path+"?"+raw, nil, 400, nil)
		}
		f.call("GET", path+"?caller_request_id=", nil, 200, &page)
		if len(page.Items) != 3 {
			t.Fatal("empty filter changed old behavior", page)
		}
	}
	if after := f.draft(); after.Revision != before.Revision {
		t.Fatal("log query changed config")
	}
}
