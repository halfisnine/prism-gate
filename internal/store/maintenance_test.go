package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestSQLiteRetentionBoundaries(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	retentionContract(t, s, s)
}
func TestPostgresRetentionBoundaries(t *testing.T) {
	p, m, id := postgresFixture(t)
	a := openTestPostgres(t, p, m, id)
	id.InstanceID = "retention-b"
	b := openTestPostgres(t, p, m, id)
	retentionContract(t, a, b)
}
func retentionContract(t *testing.T, a, b *SQLStore) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 5, 0, 0, 123456789, time.UTC)
	a.clock = func() time.Time { return now }
	b.clock = a.clock
	for i, delta := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
		id := fmt.Sprintf("%032d", i)
		at := now.Add(-RequestRetention + delta)
		r := domain.LogRequest{ID: id, StartedAt: at.Format(time.RFC3339Nano), Protocol: domain.Chat, Result: "error", Accepted: true, Model: "retention", Attempts: 1}
		attempt := domain.LogAttempt{RequestID: id, Sequence: 1, StartedAt: r.StartedAt, Category: "quota_insufficient"}
		snapshot := domain.FailureSnapshot{ID: id + ":1", RequestID: id, Fields: map[string]domain.LogFragment{}}
		if err := a.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}, {Attempt: &attempt}}, Snapshots: []domain.FailureSnapshot{snapshot}}); err != nil {
			t.Fatal(err)
		}
		_, err := b.LogDetail(ctx, id, 0, 10)
		_, snapErr := b.LogSnapshot(ctx, id+":1", id)
		if i < 2 {
			if !errors.Is(err, ErrLogExpired) || !errors.Is(snapErr, ErrLogExpired) {
				t.Fatal("expired payload accessible", i, err, snapErr)
			}
		} else if err != nil || snapErr != nil {
			t.Fatal("unexpired payload missing", err, snapErr)
		}
	}
	page, err := b.Logs(ctx, domain.LogQuery{Limit: 50, From: now.Add(-30 * 24 * time.Hour).Format(storedTime)})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	n, err := a.CleanupLogs(ctx, now)
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for _, table := range []string{"requests", "attempts", "failure_snapshots", "log_expiry"} {
		var n int
		if e := a.logs.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); e != nil || n != 1 {
			t.Fatal(table, n, e)
		}
	}
	for _, delta := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
		at := now.Add(-AuditRetention + delta)
		if _, err = a.config.ExecContext(ctx, `INSERT INTO operation_audits(created_at,created_ns,event_json) VALUES(?,?,?)`, at.Format(time.RFC3339Nano), at.UnixNano(), `{"action":"settings.update","entity_id":"retention"}`); err != nil {
			t.Fatal(err)
		}
	}
	audits, err := b.Audits(ctx, domain.PageQuery{Limit: 50})
	if err != nil || len(audits.Items) != 1 {
		t.Fatal("audit read boundary", audits, err)
	}
	count, err := a.CleanupAudits(ctx, now)
	if err != nil || count != 2 {
		t.Fatal("audit deletion boundary", count, err)
	}
	// Retention never deletes the current Key state or its reason.
	d, err := a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "retention-key", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := a.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: d.Config.Channels[0].ID, Format: "single", Content: "retention-key-secret"})
	if err != nil {
		t.Fatal(err)
	}
	key := imported.Items[0].KeyID
	if _, err = a.ChangeState(ctx, key, 1, false, "insufficient_user_quota", true); err != nil {
		t.Fatal(err)
	}
	if _, err = a.config.ExecContext(ctx, `UPDATE operation_audits SET created_ns=?`, now.Add(-31*24*time.Hour).UnixNano()); err != nil {
		t.Fatal(err)
	}
	if _, err = b.CleanupAudits(ctx, now); err != nil {
		t.Fatal(err)
	}
	state, err := a.ReadState(ctx, key)
	if err != nil || state.Enabled || state.Reason != "insufficient_user_quota" {
		t.Fatal("audit cleanup removed current state", state, err)
	}
}
func TestSQLiteBusyAndWALBudgetDoNotBreakConfiguration(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := openDB(ctx, filepath.Join(s.dir, "logs.sqlite"), "NORMAL")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE log_health SET running=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	_, err = s.CleanupLogs(short, time.Now())
	cancel()
	if err == nil {
		t.Fatal("locked log cleanup unexpectedly succeeded")
	}
	d, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.Timeouts.Total = 800
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	}); err != nil {
		t.Fatal("log lock damaged config", err)
	}
	tx.Rollback()
	// A held read transaction pins WAL frames while batch writes remain bounded.
	reader, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err = reader.QueryRowContext(ctx, `SELECT health_json FROM log_health WHERE id=1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("wal%029d", i)
		r := domain.LogRequest{ID: id, StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Result: "error"}
		snap := domain.FailureSnapshot{ID: id + ":1", RequestID: id, Fields: map[string]domain.LogFragment{"body": {Base64: strings.Repeat("a", 32<<10)}}, PayloadBytes: 24 << 10}
		if err = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}, Snapshots: []domain.FailureSnapshot{snap}}); err != nil {
			t.Fatal(err)
		}
	}
	used, err := s.StorageBytes(ctx)
	if err != nil || used < 100<<10 {
		t.Fatal("WAL not measured", used, err)
	}
	s.logsLimit = used - 1
	r := domain.LogRequest{ID: strings.Repeat("d", 32), StartedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); !errors.Is(err, ErrLogBudget) {
		t.Fatal("WAL budget bypass", err)
	}
	if _, err = s.Draft(ctx); err != nil {
		t.Fatal(err)
	}
	reader.Rollback()
}

func TestSQLiteLogPageFullAndCleanupRecovery(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var pages int64
	if err = s.logs.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err = s.logs.ExecContext(ctx, fmt.Sprintf(`PRAGMA max_page_count=%d`, pages+40)); err != nil {
		t.Fatal(err)
	}
	full := false
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("full%028d", i)
		r := domain.LogRequest{ID: id, StartedAt: time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339Nano), Protocol: domain.Chat, Result: "error"}
		snap := domain.FailureSnapshot{ID: id + ":1", RequestID: id, Fields: map[string]domain.LogFragment{"body": {Base64: strings.Repeat("a", 32<<10)}}}
		err = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}, Snapshots: []domain.FailureSnapshot{snap}})
		if err != nil {
			if !strings.Contains(err.Error(), "disk is full") {
				t.Fatal(err)
			}
			full = true
			break
		}
	}
	if !full {
		t.Fatal("did not reach actual SQLite page-full failure")
	}
	if _, err = s.ChangeState(ctx, "missing-key", 1, false, "test", false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("config transaction failed with log full", err)
	}
	if _, err = s.Draft(ctx); err != nil {
		t.Fatal(err)
	}
	if n, e := s.CleanupLogs(ctx, time.Now()); e != nil || n == 0 {
		t.Fatal(n, e)
	}
	r := domain.LogRequest{ID: strings.Repeat("e", 32), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Protocol: domain.Chat, Result: "success"}
	if err = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); err != nil {
		t.Fatal("cleaned database did not resume", err)
	}
}
func TestPostgresSharedBudgetAndBoundedHeartbeat(t *testing.T) {
	p, m, id := postgresFixture(t)
	a := openTestPostgres(t, p, m, id)
	id.InstanceID = "budget-b"
	b := openTestPostgres(t, p, m, id)
	ctx := context.Background()
	if _, e := a.StartLogs(ctx, 512<<20); e != nil {
		t.Fatal(e)
	}
	if _, e := b.StartLogs(ctx, 512<<20); e != nil {
		t.Fatal(e)
	}
	if _, e := a.logs.ExecContext(ctx, `UPDATE log_budget SET used_bytes=536870912,reserved_bytes=0 WHERE id=1`); e != nil {
		t.Fatal(e)
	}
	r := domain.LogRequest{ID: strings.Repeat("f", 32), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Protocol: domain.Chat, Result: "success"}
	for _, s := range []*SQLStore{a, b} {
		if e := s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); !errors.Is(e, ErrLogBudget) {
			t.Fatal("node bypassed shared budget", e)
		}
		if _, e := s.Draft(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := a.StorageBytes(ctx); e != nil {
		t.Fatal(e)
	}
	if e := b.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); e != nil {
		t.Fatal("budget resample did not recover", e)
	}
	if _, e := a.Heartbeat(ctx, domain.NodeStatus{Active: 2}); e != nil {
		t.Fatal(e)
	}
	nodes, e := b.Heartbeat(ctx, domain.NodeStatus{Queued: 1})
	if e != nil || len(nodes) != 2 {
		t.Fatal(nodes, e)
	}
	if _, e = a.config.ExecContext(ctx, `UPDATE cluster_nodes SET sampled_ns=1 WHERE instance_id=?`, a.cluster.InstanceID); e != nil {
		t.Fatal(e)
	}
	nodes, e = b.Heartbeat(ctx, domain.NodeStatus{})
	if e != nil || len(nodes) != 1 {
		t.Fatal("expired node retained", nodes, e)
	}
	for i := 0; i < 63; i++ {
		if _, e = a.config.ExecContext(ctx, `INSERT INTO cluster_nodes(instance_id,sampled_ns,summary_json) VALUES(?,?,?)`, fmt.Sprintf("node-%d", i), time.Now().UnixNano(), `{"instance_id":"bounded"}`); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = a.Heartbeat(ctx, domain.NodeStatus{}); e == nil {
		t.Fatal("node summary grew beyond64")
	}
}
