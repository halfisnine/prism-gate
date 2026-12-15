package store

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestAuditQueryActionTimeAndCursor(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			var s *SQLStore
			if backend == "postgres" {
				path, master, identity := postgresFixture(t)
				s = openTestPostgres(t, path, master, identity)
			} else {
				var err error
				s, err = OpenSQLite(ctx, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { s.Close() })
			}
			before, err := s.Draft(ctx)
			if err != nil {
				t.Fatal(err)
			}
			base := time.Now().UTC().Truncate(time.Second)
			var want []int64
			for i := -1; i < 54; i++ {
				at := base.Add(time.Duration(i)*time.Second + 17*time.Nanosecond)
				action := domain.AuditAdminLogin
				if i < 0 {
					at = base.Add(-31 * 24 * time.Hour)
				} else if i%3 != 0 {
					action = domain.AuditSettings
				}
				raw, _ := json.Marshal(domain.AuditEvent{Action: action, EntityID: "admin"})
				var id int64
				if err = s.config.QueryRowContext(ctx, `INSERT INTO operation_audits(created_at,created_ns,event_json) VALUES (?,?,?) RETURNING id`, at.Format(time.RFC3339Nano), at.UnixNano(), string(raw)).Scan(&id); err != nil {
					t.Fatal(err)
				}
				if i >= 6 && i <= 48 && i%3 == 0 {
					want = append([]int64{id}, want...)
				}
			}
			q := domain.PageQuery{Limit: 4, Action: domain.AuditAdminLogin, Since: base.Add(6*time.Second + 17*time.Nanosecond), Until: base.Add(48*time.Second + 17*time.Nanosecond)}
			var got []int64
			for {
				page, err := s.Audits(ctx, q)
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range page.Items {
					if row.Action != q.Action || row.CreatedAt.Before(q.Since) || row.CreatedAt.After(q.Until) {
						t.Fatal("filter escaped", row)
					}
					got = append(got, row.ID)
				}
				if page.NextCursor == nil {
					break
				}
				if len(page.Items) != q.Limit {
					t.Fatal("filter applied after pagination", page)
				}
				q.Before, err = strconv.ParseInt(*page.NextCursor, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("missing/duplicate rows or inclusive boundary failure", got, want)
			}
			all, err := s.Audits(ctx, domain.PageQuery{Limit: 100})
			if err != nil || len(all.Items) != 54 {
				t.Fatal("retention or all-actions query", len(all.Items), err)
			}
			empty, err := s.Audits(ctx, domain.PageQuery{Limit: 20, Action: domain.AuditChannelDelete})
			if err != nil || len(empty.Items) != 0 || empty.NextCursor != nil {
				t.Fatal(empty, err)
			}
			if _, err = s.Audits(ctx, domain.PageQuery{Limit: 20, Action: "invalid"}); err == nil {
				t.Fatal("invalid action accepted")
			}
			after, err := s.Draft(ctx)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("query changed configuration", err)
			}
		})
	}
}
