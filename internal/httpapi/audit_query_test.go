package httpapi

import (
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestAuditQueryFiltersAndValidation(t *testing.T) {
	f := entitySetup(t)
	for range 5 {
		f.call("POST", "live/session", nil, 200, nil)
	}
	before, audits := f.live(), f.count("operation_audits")
	var first domain.AuditPage
	f.call("GET", "live/audits?action=admin.login&limit=2", nil, 200, &first)
	if len(first.Items) != 2 || first.NextCursor == nil {
		t.Fatal(first)
	}
	var next domain.AuditPage
	f.call("GET", "live/audits?action=admin.login&limit=2&cursor="+*first.NextCursor, nil, 200, &next)
	if len(next.Items) != 2 || next.Items[0].ID >= first.Items[1].ID || next.NextCursor == nil {
		t.Fatal(next)
	}
	var last domain.AuditPage
	f.call("GET", "live/audits?action=admin.login&limit=2&cursor="+*next.NextCursor, nil, 200, &last)
	if len(last.Items) != 1 || last.NextCursor != nil {
		t.Fatal(last)
	}
	stamp := url.QueryEscape(first.Items[0].CreatedAt.Format(time.RFC3339Nano))
	var exact domain.AuditPage
	f.call("GET", "live/audits?action=admin.login&from="+stamp+"&to="+stamp, nil, 200, &exact)
	if len(exact.Items) != 1 || exact.Items[0].ID != first.Items[0].ID {
		t.Fatal(exact)
	}
	var empty domain.AuditPage
	f.call("GET", "live/audits?action=settings.update", nil, 200, &empty)
	if len(empty.Items) != 0 || empty.NextCursor != nil {
		t.Fatal(empty)
	}
	for _, query := range []string{"action=", "action=unknown", "action=admin.login&action=settings.update", "from=bad", "to=bad", "from=2026-12-15T01:00:00Z&to=2026-12-15T00:00:00Z", "cursor=0"} {
		f.call("GET", "live/audits?"+query, nil, 400, nil)
	}
	if !reflect.DeepEqual(before, f.live()) || f.count("operation_audits") != audits {
		t.Fatal("read changed configuration or wrote audit")
	}
}
