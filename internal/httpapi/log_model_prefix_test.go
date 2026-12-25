package httpapi

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogModelPrefixAPI(t *testing.T) {
	f := entitySetup(t)
	before := f.draft()
	for i, model := range []string{"[ais-次B]", "[ais-次B]gemini", "[AIS-次B]gpt", "other"} {
		r := domain.LogRequest{ID: fmt.Sprintf("%032x", i+1), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Model: model, Result: "error", Protocol: domain.Chat}
		if err := f.repo.WriteLogBatch(context.Background(), domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"logs", "live/logs"} {
		params := url.Values{"model": {"[ais-次B]"}, "limit": {"1"}}
		var page domain.LogPage
		f.call("GET", path+"?"+params.Encode(), nil, 200, &page)
		if len(page.Items) != 1 || page.Items[0].Model != "[ais-次B]" || page.NextCursor != nil {
			t.Fatal("old exact behavior changed", page)
		}
		params.Set("model_match", "prefix")
		for i, model := range []string{"[AIS-次B]gpt", "[ais-次B]gemini", "[ais-次B]"} {
			f.call("GET", path+"?"+params.Encode(), nil, 200, &page)
			if len(page.Items) != 1 || page.Items[0].Model != model || (page.NextCursor == nil) != (i == 2) {
				t.Fatal(page)
			}
			if page.NextCursor != nil {
				params.Set("before", *page.NextCursor)
			}
		}
		for _, raw := range []string{"model_match=unknown", "model_match=prefix&model_match=exact"} {
			f.call("GET", path+"?"+raw, nil, 400, nil)
		}
	}
	if after := f.draft(); after.Revision != before.Revision {
		t.Fatal("log search modified config")
	}
}
