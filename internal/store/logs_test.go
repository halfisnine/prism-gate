package store

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLogStoragePersistenceTransactionAndUncleanShutdown(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	h, err := s.StartLogs(ctx, 8<<20)
	if err != nil || h.UncleanShutdown {
		t.Fatal(h, err)
	}
	at := time.Now().UTC()
	r := domain.LogRequest{ID: strings.Repeat("a", 32), StartedAt: at.Format(time.RFC3339Nano), Accepted: true, Result: "success", Model: "model", Protocol: domain.Chat, ChannelID: "ch", KeyID: "b", Attempts: 2, DurationMS: 1234}
	a := domain.LogAttempt{RequestID: r.ID, Sequence: 1, StartedAt: r.StartedAt, KeyID: "a", Category: "quota_insufficient"}
	b := a
	b.Sequence = 2
	b.KeyID = "b"
	b.Category = "success"
	batch := domain.LogBatch{Events: []domain.LogEvent{{Attempt: &a}, {Attempt: &b}, {Request: &r}}}
	if err = s.WriteLogBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err = s.WriteLogBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	start := at.Truncate(time.Minute)
	out, err := s.LogOverview(ctx, start.Format(time.RFC3339), start.Add(24*time.Hour).Format(time.RFC3339))
	if err != nil || out.Totals.Requests != 1 || out.Totals.Attempts != 2 || out.Totals.AttemptFailed != 1 || out.Totals.KnownUsage != 0 {
		t.Fatal(out, err)
	}
	page, err := s.Logs(ctx, domain.LogQuery{Limit: 50, From: at.Add(-time.Nanosecond).Format("2006-01-02T15:04:05.000000000Z"), To: at.Add(time.Nanosecond).Format("2006-01-02T15:04:05.000000000Z")})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	detail, err := s.LogDetail(ctx, r.ID, 0, 1)
	if err != nil || len(detail.Attempts) != 1 || detail.NextAttempt == nil {
		t.Fatal(detail, err)
	}
	detail, err = s.LogDetail(ctx, r.ID, 1, 1)
	if err != nil || len(detail.Attempts) != 1 || detail.Attempts[0].KeyID != "b" || detail.NextAttempt != nil {
		t.Fatal(detail, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err = s.StartLogs(ctx, 8<<20)
	if err != nil || !h.UncleanShutdown {
		t.Fatal("unclean previous writer not detected", h, err)
	}
	if err = s.FinishLogs(ctx); err != nil {
		t.Fatal(err)
	}
	page, err = s.Logs(ctx, domain.LogQuery{Limit: 50})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
}
func TestActualSQLiteFullRollsBackLogBatch(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var pages int64
	if err = s.logs.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err = s.logs.Exec("PRAGMA max_page_count=" + fmt.Sprint(pages)); err != nil {
		t.Fatal(err)
	}
	r := domain.LogRequest{ID: strings.Repeat("c", 32), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Accepted: true, Result: "error"}
	snap := domain.FailureSnapshot{ID: r.ID + ":1", RequestID: r.ID, Fields: map[string]domain.LogFragment{"response_body": {Base64: strings.Repeat("x", 32<<10), OriginalBytes: 24576, CapturedBytes: 24576}}, PayloadBytes: 24576}
	err = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}, Snapshots: []domain.FailureSnapshot{snap}})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "full") {
		t.Fatal("expected actual SQLITE_FULL", err)
	}
	for _, table := range []string{"requests", "failure_snapshots", "minute_stats"} {
		var n int
		if e := s.logs.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	// The independent configuration DB still accepts its transactional audit.
	d, _ := s.Draft(ctx)
	_, err = s.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.Timeouts.Total = 800
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snap)
	if len(raw) > 256<<10 {
		t.Fatal("fixture exceeds snapshot cap")
	}
}

func TestLogOverviewSevenDayBoundedWindows(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Now().UTC().Truncate(time.Minute).Add(-7 * 24 * time.Hour)
	tx, err := s.logs.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO minute_stats(minute,channel_id,stats_json) VALUES(?,'',?)")
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	for i := 0; i < 7*24*60; i++ {
		at := start.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		value, _ := json.Marshal(domain.MinuteStat{Minute: at, Requests: 1, Success: 1, Buckets: []int64{1, 0, 0, 0, 0, 0, 0, 0, 0}})
		if _, err = stmt.Exec(at, string(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	to := start.Add(7 * 24 * time.Hour).Format(time.RFC3339)
	all, err := s.LogOverview(ctx, start.Format(time.RFC3339), to)
	if err != nil || all.Totals.Requests != 10080 || len(all.Minutes) != 28 || all.WindowSeconds != 21600 {
		t.Fatal(all, err)
	}
	for _, window := range all.Minutes {
		if window.Requests != 360 || window.Success != 360 || window.Buckets[0] != 360 {
			t.Fatal(window)
		}
	}
	recent, err := s.LogOverview(ctx, start.Add(6*24*time.Hour).Format(time.RFC3339), to)
	if err != nil || recent.Totals.Requests != 1440 || len(recent.Minutes) != 24 || recent.WindowSeconds != 3600 {
		t.Fatal(recent, err)
	}
	if _, err = s.LogOverview(ctx, start.Format(time.RFC3339), start.Add(8*24*time.Hour).Format(time.RFC3339)); err == nil {
		t.Fatal("unbounded range accepted")
	}
}

func checkSlowLogFilter(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	for i, duration := range []int64{0, 3000, 3001, 4500} {
		r := domain.LogRequest{ID: fmt.Sprintf("%032x", i+1700), StartedAt: at, Model: "slow-filter-test", Protocol: domain.Chat, ChannelID: "slow-channel", Result: "success", DurationMS: duration}
		if i == 3 {
			r.Result = "error"
		}
		if err := s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}}); err != nil {
			t.Fatal(err)
		}
	}
	q := domain.LogQuery{Limit: 1, Model: "slow-filter-test", Result: "slow"}
	page, err := s.Logs(ctx, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].DurationMS != 4500 || page.NextCursor == nil {
		t.Fatal(page, err)
	}
	q.Before, err = strconv.ParseInt(*page.NextCursor, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	page, err = s.Logs(ctx, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].DurationMS != 3001 || page.NextCursor != nil {
		t.Fatal(page, err)
	}
	q.Before = 0
	q.Limit = 50
	q.ChannelID = "absent-channel"
	page, err = s.Logs(ctx, q)
	if err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	q.ChannelID = "slow-channel"
	q.Protocol = string(domain.Chat)
	page, err = s.Logs(ctx, q)
	if err != nil || len(page.Items) != 2 {
		t.Fatal(page, err)
	}
}
func TestSlowLogFilterThresholdAndCursor(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkSlowLogFilter(t, s)
}
