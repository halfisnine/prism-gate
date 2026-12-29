package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestDraftTransactionAuditAndConflict(t *testing.T) {
	ctx := context.Background()
	repo, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	initial, err := repo.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mutation := func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.Timeouts.Total = 1200
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	}
	draft, err := repo.MutateDraft(ctx, initial.Revision, mutation)
	if err != nil || draft.Revision != 2 {
		t.Fatal(draft, err)
	}
	if _, err = repo.MutateDraft(ctx, initial.Revision, mutation); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale writer accepted", err)
	}
	page, err := repo.Audits(ctx, domain.PageQuery{Limit: 20})
	if err != nil || len(page.Items) != 1 || page.Items[0].DraftRevision != 2 {
		t.Fatal(page, err)
	}
	active, _ := repo.ActiveVersion(ctx)
	if active != 1 {
		t.Fatal("draft changed active version")
	}
	if _, err = repo.config.Exec(`CREATE TRIGGER fail_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'injected audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.MutateDraft(ctx, 2, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.Timeouts.Total = 1500
		return []domain.AuditEvent{{Action: domain.AuditPublish, EntityID: "config", VersionID: 1}}, nil
	}); err == nil {
		t.Fatal("audit failure reported success")
	}
	restored, _ := repo.Draft(ctx)
	if restored.Revision != 2 || restored.Config.Settings.Timeouts.Total != 1200 {
		t.Fatal("failed audit did not roll back draft", restored)
	}
	page, _ = repo.Audits(ctx, domain.PageQuery{Limit: 20})
	if len(page.Items) != 1 {
		t.Fatal("rollback left an audit")
	}
}
func TestAuditsActionsAndPagination(t *testing.T) {
	ctx := context.Background()
	repo, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	actions := []domain.AuditAction{domain.AuditPublish, domain.AuditEnable, domain.AuditDisable, domain.AuditImport, domain.AuditRebind}
	for index, action := range actions {
		_, err = repo.MutateDraft(ctx, domain.DraftRevision(index+1), func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
			return []domain.AuditEvent{{Action: action, EntityID: "test-entity", StateRevision: 1, VersionID: 1, Details: domain.AuditDetails{BeforeIP: "192.0.2.1", AfterIP: "192.0.2.2"}}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := repo.Audits(ctx, domain.PageQuery{Limit: 2})
	if err != nil || len(first.Items) != 2 || first.NextCursor == nil || *first.NextCursor != "4" {
		t.Fatal(first, err)
	}
	last, err := repo.Audits(ctx, domain.PageQuery{Before: 2, Limit: 2})
	if err != nil || len(last.Items) != 1 || last.NextCursor != nil {
		t.Fatal(last, err)
	}
}
func TestSchemaOneMigrationPreservesDataAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	repo, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the exact foundation shape; migration must preserve raw version JSON.
	old := map[string]any{"channels": []any{}, "keys": []any{}, "models": []any{}, "prices": []any{}, "settings": map[string]any{"attempt_policy": map[string]any{"mode": "limited", "max_attempts": 3}, "timeouts": map[string]any{"connect_seconds": 5, "first_response_seconds": 180, "stream_idle_seconds": 120, "total_seconds": 1200}}}
	raw, _ := json.Marshal(old)
	for _, q := range []string{`DROP TABLE operation_audits`, `PRAGMA user_version=1`} {
		if _, err = repo.config.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = repo.config.Exec(`UPDATE config_drafts SET revision=7,config_json=?`, string(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.config.Exec(`UPDATE config_versions SET config_json=?`, string(raw)); err != nil {
		t.Fatal(err)
	}
	master, _ := os.ReadFile(filepath.Join(dir, "master.key"))
	repo.Close()
	for n := 0; n < 2; n++ {
		repo, err = OpenSQLite(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		draft, err := repo.Draft(ctx)
		if err != nil || draft.Revision != 7 || draft.Config.Settings.Timeouts.Total != 1200 {
			t.Fatal(draft, err)
		}
		var preserved string
		if err = repo.config.QueryRow(`SELECT config_json FROM config_versions WHERE id=1`).Scan(&preserved); err != nil || preserved != string(raw) {
			t.Fatal("immutable version rewritten", err)
		}
		newMaster, _ := os.ReadFile(filepath.Join(dir, "master.key"))
		if string(master) != string(newMaster) {
			t.Fatal("master changed")
		}
		repo.Close()
	}
}

func TestInterruptedMigrationRollsBackAndCanRetry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	repo, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`DROP TABLE operation_audits`, `PRAGMA user_version=1`, `CREATE TRIGGER interrupt_migration BEFORE INSERT ON config_versions BEGIN SELECT RAISE(ABORT,'injected migration interruption'); END`} {
		if _, err = repo.config.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	repo.Close()
	if reopened, err := OpenSQLite(ctx, dir); err == nil {
		reopened.Close()
		t.Fatal("interrupted migration was accepted")
	}
	db, err := openDB(ctx, filepath.Join(dir, "config.sqlite"), "FULL")
	if err != nil {
		t.Fatal(err)
	}
	var version, count int
	if err = db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 1 {
		t.Fatal("partial migration version", version, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='operation_audits'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial DDL was committed", count, err)
	}
	if _, err = db.Exec(`DROP TRIGGER interrupt_migration`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	reopened, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal("migration could not retry", err)
	}
	defer reopened.Close()
	draft, err := reopened.Draft(ctx)
	if err != nil || draft.Revision != 1 {
		t.Fatal("migration retry lost draft", draft, err)
	}
}

func TestAuditClockMigrationAndIndexedTimeRange(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	repo, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`DROP TABLE operation_audits`, `CREATE TABLE operation_audits(id INTEGER PRIMARY KEY AUTOINCREMENT,created_at TEXT NOT NULL,event_json TEXT NOT NULL)`, `PRAGMA user_version=2`} {
		if _, err = repo.config.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	raw := `{"action":"settings.update","entity_id":"settings","draft_revision":1,"details":{}}`
	// Keep migration precision samples inside the rolling audit-retention window.
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	for _, at := range []string{day.Format(time.RFC3339Nano), day.Add(100 * time.Millisecond).Format(time.RFC3339Nano), day.Add(100*time.Millisecond + time.Nanosecond).Format(time.RFC3339Nano)} {
		if _, err = repo.config.Exec(`INSERT INTO operation_audits(created_at,event_json) VALUES (?,?)`, at, raw); err != nil {
			t.Fatal(err)
		}
	}
	repo.Close()
	repo, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	boundary := day.Add(100 * time.Millisecond)
	page, err := repo.Audits(ctx, domain.PageQuery{Limit: 20, Since: boundary, Until: boundary})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != 2 {
		t.Fatal("nanosecond boundary is wrong", page, err)
	}
	var a, b, c int
	var plan string
	if err = repo.config.QueryRow(`EXPLAIN QUERY PLAN SELECT id FROM operation_audits INDEXED BY idx_operation_audits_ns WHERE created_ns>=? AND created_ns<=?`, boundary.UnixNano(), boundary.UnixNano()).Scan(&a, &b, &c, &plan); err != nil || !strings.Contains(plan, "idx_operation_audits_ns") {
		t.Fatal("time index not used", plan, err)
	}
}
