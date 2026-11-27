package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestSQLiteOrphanLogUpgradePreservesAge(t *testing.T) {
	dir := t.TempDir()
	s, e := OpenSQLite(context.Background(), dir)
	if e != nil {
		t.Fatal(e)
	}
	ids := legacyOrphanFixture(t, s)
	s.Close()
	s, e = OpenSQLite(context.Background(), dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	checkUpgradedOrphans(t, s, ids)
}
func TestPostgresOrphanLogUpgradePreservesAge(t *testing.T) {
	p, m, id := postgresFixture(t)
	s := openTestPostgres(t, p, m, id)
	ids := legacyOrphanFixture(t, s)
	s.Close()
	s = openTestPostgres(t, p, m, id)
	checkUpgradedOrphans(t, s, ids)
}
func legacyOrphanFixture(t *testing.T, s *SQLStore) []string {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	ids := []string{"old-orphan", "recent-orphan", "unknown-orphan"}
	for i, id := range ids {
		if i != 2 {
			at := now.Add(-8 * 24 * time.Hour)
			if i == 1 {
				at = now.Add(-6 * 24 * time.Hour)
			}
			// More than a page of attempts proves cursor continuity and the minimum
			// across pages. The earliest valid time deliberately occurs on page two.
			for seq := 1; seq <= 205; seq++ {
				started := now.Add(-time.Hour)
				if seq == 205 {
					started = at
				}
				a := domain.LogAttempt{RequestID: id, Sequence: seq, StartedAt: started.Format(time.RFC3339Nano), Category: "provider_error"}
				if seq == 1 {
					a.StartedAt = ""
				}
				raw, _ := json.Marshal(a)
				if _, e := s.logs.ExecContext(ctx, `INSERT INTO attempts VALUES(?,?,?,?)`, id, seq, "", string(raw)); e != nil {
					t.Fatal(e)
				}
			}
		}
		snap := domain.FailureSnapshot{ID: id + ":1", RequestID: id, Fields: map[string]domain.LogFragment{"response_body": {Base64: "cHJpdmF0ZQ=="}}}
		raw, _ := json.Marshal(snap)
		if _, e := s.logs.ExecContext(ctx, `INSERT INTO failure_snapshots VALUES(?,?,?)`, snap.ID, id, string(raw)); e != nil {
			t.Fatal(e)
		}
	}
	for _, table := range []string{"log_expiry_migration", "log_expiry", "log_budget"} {
		if _, e := s.logs.ExecContext(ctx, `DROP TABLE `+table); e != nil {
			t.Fatal(e)
		}
	}
	statement := `PRAGMA user_version=2`
	if s.Shared() {
		statement = `UPDATE schema_version SET version=2 WHERE id=1`
	}
	if _, e := s.logs.ExecContext(ctx, statement); e != nil {
		t.Fatal(e)
	}
	return ids
}
func checkUpgradedOrphans(t *testing.T, s *SQLStore, ids []string) {
	t.Helper()
	ctx := context.Background()
	for i, id := range ids {
		_, err := s.LogSnapshot(ctx, id+":1", id)
		if i == 1 {
			if err != nil {
				t.Fatal("recent orphan lost", err)
			}
		} else if !errors.Is(err, ErrLogExpired) {
			t.Fatal("expired/unknown orphan exposed", id, err)
		}
	}
	n, e := s.CleanupLogs(ctx, time.Now())
	if e != nil || n != 2 {
		t.Fatal(n, e)
	}
	for _, table := range []string{"failure_snapshots", "attempts", "log_expiry"} {
		var count int
		if e = s.logs.QueryRowContext(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE request_id<>?`, table), ids[1]).Scan(&count); e != nil || count != 0 {
			t.Fatal(table, count, e)
		}
	}
	// A second startup/migration must not reset the preserved age.
	var before string
	if e = s.logs.QueryRowContext(ctx, `SELECT started_at FROM log_expiry WHERE request_id=?`, ids[1]).Scan(&before); e != nil {
		t.Fatal(e)
	}
	if e = s.migrateLogs(ctx); e != nil {
		t.Fatal(e)
	}
	var after string
	s.logs.QueryRowContext(ctx, `SELECT started_at FROM log_expiry WHERE request_id=?`, ids[1]).Scan(&after)
	if before != after {
		t.Fatal("migration reset age")
	}
}
