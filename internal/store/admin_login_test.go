package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestAdminLoginAuditPersistenceWithoutConfigurationMutation(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			var a, b *SQLStore
			var sqliteDir string
			if backend == "postgres" {
				path, master, identity := postgresFixture(t)
				a = openTestPostgres(t, path, master, identity)
				identity.InstanceID = "login-reader"
				b = openTestPostgres(t, path, master, identity)
			} else {
				var err error
				sqliteDir = t.TempDir()
				a, err = OpenSQLite(ctx, sqliteDir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { a.Close() })
				b = a
			}
			before, err := a.Draft(ctx)
			if err != nil {
				t.Fatal(err)
			}
			version, err := a.ActiveVersion(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = a.RecordAdminLogin(ctx, "2001:db8::9"); err != nil {
				t.Fatal(err)
			}
			if backend == "sqlite" {
				// Standalone SQLite owns the directory exclusively; verify an
				// actual restart rather than opening a second running instance.
				if err = a.Close(); err != nil {
					t.Fatal(err)
				}
				b, err = OpenSQLite(ctx, sqliteDir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { b.Close() })
				a = b
			}
			page, err := b.Audits(ctx, domain.PageQuery{Limit: 20})
			if err != nil || len(page.Items) != 1 {
				t.Fatal(page, err)
			}
			event := page.Items[0]
			if event.Action != domain.AuditAdminLogin || event.EntityName != "管理控制台" || event.Details.ClientIP != "2001:db8::9" {
				t.Fatal(event)
			}
			if err = a.RecordAdminLogin(ctx, "not-an-ip"); err == nil {
				t.Fatal("invalid IP persisted")
			}
			if backend == "postgres" {
				a.cluster.AuthEpoch++
				err = a.RecordAdminLogin(ctx, "192.0.2.1")
				a.cluster.AuthEpoch--
				if !errors.Is(err, ErrClusterMismatch) {
					t.Fatal("identity mismatch permitted login audit", err)
				}
			}
			after, _ := b.Draft(ctx)
			active, _ := b.ActiveVersion(ctx)
			page, _ = b.Audits(ctx, domain.PageQuery{Limit: 20})
			if !reflect.DeepEqual(before, after) || active != version || len(page.Items) != 1 {
				t.Fatal("audit modified config or failed write leaked")
			}
		})
	}
}
