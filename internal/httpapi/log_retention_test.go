package httpapi

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogRetentionLiveSettingsAndReads(t *testing.T) {
	f := entitySetup(t)
	ctx := context.Background()
	id := fmt.Sprintf("%032x", 100)
	at := time.Now().Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	r := domain.LogRequest{ID: id, StartedAt: at, Model: "historical-model", Protocol: domain.Chat, Result: "error", Accepted: true}
	if err := f.repo.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.WriteDiagnostics(ctx, []domain.Diagnostic{{RequestID: id, StartedAt: at, Inbound: diagnostic.Compress([]byte("old body"))}}); err != nil {
		t.Fatal(err)
	}
	f.call("GET", "live/logs/"+id, nil, 410, nil)
	f.call("GET", "diagnostics/"+id, nil, 410, nil)
	var d domain.Draft
	f.call("GET", "live/draft", nil, 200, &d)
	original := d
	f.call("PATCH", "live/draft", map[string]any{"draft_revision": d.Revision, "settings": map[string]any{"request_log_retention_days": 1.5}}, 400, nil)
	settings := d.Config.Settings
	for _, invalid := range []int{0, -1, 366} {
		settings.RequestLogRetentionDays = &invalid
		f.call("PATCH", "live/draft", domain.SettingsPatch{DraftRevision: d.Revision, Settings: settings}, 422, nil)
	}
	days := 30
	settings.RequestLogRetentionDays = &days
	f.call("PATCH", "live/draft", domain.SettingsPatch{DraftRevision: d.Revision, Settings: settings}, 200, &d)
	if d.Revision <= original.Revision || d.Config.Settings.LogRetentionDays() != 30 {
		t.Fatal(d.Revision)
	}
	stale := domain.SettingsPatch{DraftRevision: original.Revision, Settings: original.Config.Settings}
	f.call("PATCH", "live/draft", stale, 409, nil)
	// An older settings client omitting this field preserves the live policy.
	settings = d.Config.Settings
	settings.RequestLogRetentionDays = nil
	settings.ModelDiscoveryCacheMinutes = &days
	f.call("PATCH", "live/draft", domain.SettingsPatch{DraftRevision: d.Revision, Settings: settings}, 200, &d)
	if d.Config.Settings.LogRetentionDays() != 30 {
		t.Fatal("legacy save shortened retention")
	}
	for _, path := range []string{"logs", "live/logs"} {
		var page domain.LogPage
		f.call("GET", path, nil, 200, &page)
		if len(page.Items) != 1 || page.Items[0].ID != id || page.RetentionDays != 30 {
			t.Fatal(page)
		}
		q := "?from=" + time.Now().Add(-29*24*time.Hour).UTC().Format(time.RFC3339) + "&to=" + time.Now().UTC().Format(time.RFC3339)
		f.call("GET", path+q, nil, 200, &page)
		if len(page.Items) != 1 {
			t.Fatal("extended search remained capped at seven days")
		}
	}
	f.call("GET", "live/logs/"+id, nil, 200, nil)
	f.call("GET", "diagnostics/"+id, nil, 200, nil)
	f.call("GET", "live/diagnostics/"+id+"/body?attempt=0&kind=inbound", nil, 200, nil)
	settings = d.Config.Settings
	one := 1
	settings.RequestLogRetentionDays = &one
	f.call("PATCH", "live/draft", domain.SettingsPatch{DraftRevision: d.Revision, Settings: settings}, 200, &d)
	f.call("GET", "live/logs/"+id, nil, 410, nil)
	f.call("GET", "diagnostics/"+id+"/body?attempt=0&kind=inbound", nil, 410, nil)
	var page domain.LogPage
	f.call("GET", "live/logs", nil, 200, &page)
	if len(page.Items) != 0 || page.RetentionDays != 1 {
		t.Fatal(page)
	}
	audits, err := f.repo.Audits(ctx, domain.PageQuery{Limit: 100, Action: domain.AuditSettings})
	if err != nil || len(audits.Items) != 3 {
		t.Fatal("retention settings not audited", audits, err)
	}
}
