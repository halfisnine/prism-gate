package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestDynamicLogRetention(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			var a, b *SQLStore
			if backend == "postgres" {
				path, master, identity := postgresFixture(t)
				a = openTestPostgres(t, path, master, identity)
				identity.InstanceID = "retention-observer"
				b = openTestPostgres(t, path, master, identity)
			} else {
				var err error
				a, err = OpenSQLite(ctx, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				defer a.Close()
				b = a
			}
			now := time.Now().UTC().Truncate(time.Minute)
			a.clock = func() time.Time { return now }
			b.clock = a.clock
			if err := a.StartDiagnostics(ctx, 1<<20, 1<<20); err != nil {
				t.Fatal(err)
			}
			if b != a {
				if err := b.StartDiagnostics(ctx, 1<<20, 1<<20); err != nil {
					t.Fatal(err)
				}
			}
			if days, err := b.RequestLogRetentionDays(ctx); err != nil || days != 7 {
				t.Fatal(days, err)
			}
			for i, age := range []int{0, 10, 30, 31} {
				id := fmt.Sprintf("%032x", i+1)
				at := now.Add(-time.Duration(age) * 24 * time.Hour).Format(storedTime)
				r := domain.LogRequest{ID: id, StartedAt: at, Model: "old-retention-name", Protocol: domain.Chat, Result: "error", Accepted: true}
				snap := domain.FailureSnapshot{ID: id + ":1", RequestID: id, Fields: map[string]domain.LogFragment{}}
				attempt := domain.LogAttempt{RequestID: id, Sequence: 1, StartedAt: at}
				if err := a.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}, {Attempt: &attempt}}, Snapshots: []domain.FailureSnapshot{snap}}); err != nil {
					t.Fatal(err)
				}
				d := domain.Diagnostic{RequestID: id, StartedAt: at, Inbound: diagnostic.Compress([]byte("retained-body")), ResponsePreview: &domain.DiagnosticPreview{State: "pending", TotalBytes: 12, HeadBytes: 12, Data: []byte("preview-body")}}
				if err := a.WriteDiagnostics(ctx, []domain.Diagnostic{d}); err != nil {
					t.Fatal(err)
				}
			}
			oldID := fmt.Sprintf("%032x", 2)
			statTime := now.Add(-3 * 24 * time.Hour).Format(time.RFC3339)
			stat, _ := json.Marshal(domain.MinuteStat{Minute: statTime, Requests: 5, Success: 5, Attempts: 5})
			for _, channel := range []string{"", "old-channel"} {
				if _, err := a.logs.ExecContext(ctx, `INSERT INTO minute_stats(minute,channel_id,stats_json) VALUES(?,?,?)`, statTime, channel, string(stat)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := b.LogDetail(ctx, oldID, 0, 10); !errors.Is(err, ErrLogExpired) {
				t.Fatal(err)
			}
			set := func(days int) {
				t.Helper()
				d, err := a.Draft(ctx)
				if err != nil {
					t.Fatal(err)
				}
				d, err = a.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
					c.Settings.RequestLogRetentionDays = &days
					return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				active, err := a.ActiveVersion(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = a.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: domain.VersionID(active)}, d.Config, 3600); err != nil {
					t.Fatal(err)
				}
			}
			set(30)
			overview, err := b.LogOverview(ctx, now.Add(time.Minute-7*24*time.Hour).Format(time.RFC3339), now.Add(time.Minute).Format(time.RFC3339))
			if err != nil || overview.Totals.Requests != 6 || len(overview.Channels) != 1 || overview.Channels[0].Requests != 5 {
				t.Fatal("extended overview", overview, err)
			}
			if days, err := b.RequestLogRetentionDays(ctx); err != nil || days != 30 {
				t.Fatal(days, err)
			}
			page, err := b.Logs(ctx, domain.LogQuery{Limit: 50})
			if err != nil || len(page.Items) != 2 || page.RetentionDays != 30 {
				t.Fatal(page, err)
			}
			for _, read := range []func() error{
				func() error { _, e := b.LogDetail(ctx, oldID, 0, 10); return e },
				func() error { _, e := b.LogSnapshot(ctx, oldID+":1", oldID); return e },
				func() error { _, e := b.Diagnostics(ctx, oldID); return e },
				func() error { _, e := b.DiagnosticBody(ctx, oldID, 0, "inbound"); return e },
				func() error { _, e := b.DiagnosticPreview(ctx, oldID, 0); return e },
			} {
				if err := read(); err != nil {
					t.Fatal("extended record inaccessible", err)
				}
			}
			if n, err := b.CleanupLogs(ctx, now); err != nil || n != 2 {
				t.Fatal(n, err)
			}
			if n, err := b.CleanupDiagnostics(ctx, now); err != nil || n != 2 {
				t.Fatal(n, err)
			}
			// A pending legacy draft cannot change the live retention policy.
			d, _ := a.Draft(ctx)
			one := 1
			_, err = a.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
				c.Settings.RequestLogRetentionDays = &one
				return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if days, _ := b.RequestLogRetentionDays(ctx); days != 30 {
				t.Fatal("draft changed live retention", days)
			}
			// Cleanup and publication share the configuration mutation lock.
			_, release, err := a.cleanupRetention(ctx)
			if err != nil {
				t.Fatal(err)
			}
			short, cancel := context.WithTimeout(ctx, 75*time.Millisecond)
			_, err = b.MutateDraft(short, d.Revision+1, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
				return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
			})
			cancel()
			release()
			if err == nil {
				t.Fatal("publication path crossed cleanup policy lock")
			}
			set(1)
			overview, err = b.LogOverview(ctx, now.Add(time.Minute-7*24*time.Hour).Format(time.RFC3339), now.Add(time.Minute).Format(time.RFC3339))
			if err != nil || overview.Totals.Requests != 1 || len(overview.Channels) != 0 {
				t.Fatal("overview channels did not follow shortened policy before cleanup", overview, err)
			}
			if _, err := b.DiagnosticBody(ctx, oldID, 0, "inbound"); !errors.Is(err, ErrLogExpired) {
				t.Fatal("body survived shortened read boundary", err)
			}
			if n, err := b.CleanupDiagnostics(ctx, now); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			if n, err := b.CleanupLogs(ctx, now); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			set(30)
			if _, err := b.LogDetail(ctx, oldID, 0, 10); !errors.Is(err, domain.ErrNotFound) {
				t.Fatal("deleted log restored", err)
			}
			if _, err := b.Diagnostics(ctx, oldID); !errors.Is(err, domain.ErrNotFound) {
				t.Fatal("deleted diagnostic restored", err)
			}
			// Invalid policy must stop cleanup, never fall back to a shorter default.
			for _, raw := range []string{`0`, `true`, `false`, `"1"`, `1.5`, `[]`, `{}`} {
				if _, err := a.config.ExecContext(ctx, `UPDATE config_versions SET config_json=? WHERE id=(SELECT active_version_id FROM app_meta WHERE id=1)`, `{"settings":{"request_log_retention_days":`+raw+`}}`); err != nil {
					t.Fatal(err)
				}
				if _, err := b.RequestLogRetentionDays(ctx); err == nil {
					t.Fatal("invalid policy read", raw)
				}
				if _, err := b.CleanupLogs(ctx, now); err == nil {
					t.Fatal("invalid policy deleted logs", raw)
				}
				if _, err := b.CleanupDiagnostics(ctx, now); err == nil {
					t.Fatal("invalid policy deleted diagnostics", raw)
				}
			}
			var count int
			if err := a.logs.QueryRowContext(ctx, `SELECT count(*) FROM requests`).Scan(&count); err != nil || count != 1 {
				t.Fatal("unexpected cleanup", count, err)
			}
			for _, raw := range []string{`{"settings":{"request_log_retention_days":null}}`, `{"settings":{}}`} {
				if _, err := a.config.ExecContext(ctx, `UPDATE config_versions SET config_json=? WHERE id=(SELECT active_version_id FROM app_meta WHERE id=1)`, raw); err != nil {
					t.Fatal(err)
				}
				if days, err := b.RequestLogRetentionDays(ctx); err != nil || days != 7 {
					t.Fatal("default policy lost", days, err)
				}
			}
		})
	}
}

func TestDynamicLogRetentionReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	days := 30
	d, err = s.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.RequestLogRetentionDays = &days
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1}, d.Config, 3600); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.RequestLogRetentionDays(ctx); err != nil || got != 30 {
		t.Fatal("retention lost on restart", got, err)
	}
}
