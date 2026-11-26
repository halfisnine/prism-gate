package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLiteInitializationLockAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	draft, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Revision != 1 || draft.Config.Settings.Timeouts.Total != 900 || draft.Config.Channels == nil || len(draft.Config.Channels) != 0 {
		t.Fatalf("unexpected initial draft: %+v", draft)
	}
	if _, err := OpenSQLite(ctx, dir); err == nil {
		t.Fatal("second standalone process accepted")
	}
	for _, db := range []string{"config.sqlite", "logs.sqlite", "master.key"} {
		info, err := os.Stat(filepath.Join(dir, db))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("%s is not private", db)
		}
	}
	var journal string
	if err := s.config.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil || journal != "wal" {
		t.Fatalf("WAL not enabled: %s %v", journal, err)
	}
	if _, err := s.config.ExecContext(ctx, `UPDATE config_drafts SET revision=7 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	masterBefore, _ := os.ReadFile(filepath.Join(dir, "master.key"))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	draft, err = s.Draft(ctx)
	if err != nil || draft.Revision != 7 {
		t.Fatalf("draft was reset: %+v %v", draft, err)
	}
	masterAfter, _ := os.ReadFile(filepath.Join(dir, "master.key"))
	if string(masterBefore) != string(masterAfter) {
		t.Fatal("master key changed on restart")
	}
}

func TestMissingMasterAndNewerSchemaRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.config.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSQLite(ctx, dir); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("newer schema accepted: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "master.key")); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSQLite(ctx, dir); err == nil || !strings.Contains(err.Error(), "master.key missing") {
		t.Fatalf("missing master not detected: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); !os.IsNotExist(err) {
		t.Fatal("missing key was silently regenerated")
	}
}

func TestReleasePagination(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id := 2; id <= 5; id++ {
		if _, err := s.config.ExecContext(ctx, `INSERT INTO config_versions VALUES (?, '2026-11-26T00:00:00Z', 'pagination fixture', '{}')`, id); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.Releases(ctx, 0, 2)
	if err != nil || len(first.Items) != 2 || first.Items[0].ID != 5 || first.NextCursor == nil || *first.NextCursor != "4" {
		t.Fatalf("unexpected first page: %+v %v", first, err)
	}
	second, err := s.Releases(ctx, 4, 2)
	if err != nil || len(second.Items) != 2 || second.Items[0].ID != 3 || second.NextCursor == nil || *second.NextCursor != "2" {
		t.Fatalf("unexpected second page: %+v %v", second, err)
	}
	last, err := s.Releases(ctx, 2, 2)
	if err != nil || len(last.Items) != 1 || last.Items[0].ID != 1 || last.NextCursor != nil {
		t.Fatalf("unexpected last page: %+v %v", last, err)
	}
}
