package httpapi

import (
	"net/url"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogRequestIDPrefixAPI(t *testing.T) {
	f := entitySetup(t)
	for range 2 {
		status, _ := f.loggedCall(`{"model":`)
		if status != 400 {
			t.Fatal(status)
		}
	}
	page := f.waitLogs(2)
	id := page.Items[0].ID
	for _, input := range []string{id[:8], " " + strings.ToUpper(id[:8]) + " ", id} {
		var result domain.LogPage
		f.call("GET", "logs?id="+url.QueryEscape(input), nil, 200, &result)
		found := false
		for _, row := range result.Items {
			if !strings.HasPrefix(row.ID, strings.ToLower(strings.TrimSpace(input))) {
				t.Fatal("matched non-prefix", input, row.ID)
			}
			found = found || row.ID == id
		}
		if !found {
			t.Fatal("prefix lookup lost exact request", input, result)
		}
	}
	for _, input := range []string{"%", "_", "!", id[:8] + "' OR 1=1 --"} {
		var result domain.LogPage
		f.call("GET", "logs?id="+url.QueryEscape(input), nil, 200, &result)
		if len(result.Items) != 0 {
			t.Fatal("literal prefix expanded", input, result)
		}
	}
	f.call("GET", "logs?id="+strings.Repeat("a", 257), nil, 400, nil)
	// Detail and snapshot routes continue to require an entire request ID.
	f.call("GET", "logs/"+id[:8], nil, 404, nil)
	var detail domain.LogDetail
	f.call("GET", "logs/"+id, nil, 200, &detail)
	if detail.Request.ID != id {
		t.Fatal(detail)
	}
}
