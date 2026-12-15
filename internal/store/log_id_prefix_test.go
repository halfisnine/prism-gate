package store

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogRequestIDPrefix(t *testing.T) {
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
				defer s.Close()
			}
			first := "83b636af" + strings.Repeat("0", 23) + "1"
			second := "83b636af" + strings.Repeat("0", 23) + "2"
			middle := "183b636af" + strings.Repeat("0", 23)
			management := "83b636af" + strings.Repeat("0", 23) + "3"
			old := "83b636af" + strings.Repeat("0", 23) + "4"
			events := []domain.LogEvent{}
			for i, id := range []string{first, second, middle, management, old} {
				r := domain.LogRequest{ID: id, StartedAt: time.Now().UTC().Add(time.Duration(i) * time.Millisecond).Format(time.RFC3339Nano), Model: "prefix-model", Result: "error", Protocol: domain.Chat, Accepted: true}
				if id == first {
					r.Result = "success"
				}
				if id == management {
					r.Source = "model_test"
				}
				if id == old {
					r.StartedAt = time.Now().UTC().Add(-8 * 24 * time.Hour).Format(time.RFC3339Nano)
				}
				events = append(events, domain.LogEvent{Request: &r})
			}
			events = append(events, domain.LogEvent{Attempt: &domain.LogAttempt{RequestID: second, Sequence: 1, StartedAt: time.Now().UTC().Format(time.RFC3339Nano), KeyID: "earlier-key", Category: "auth_error"}})
			if err := s.WriteLogBatch(ctx, domain.LogBatch{Events: events}); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name string
				q    domain.LogQuery
				want []string
			}{
				{"prefix", domain.LogQuery{ID: "83b636af"}, []string{second, first}},
				{"short_prefix", domain.LogQuery{ID: "8"}, []string{second, first}},
				{"trim_uppercase", domain.LogQuery{ID: " 83B636AF \n"}, []string{second, first}},
				{"full", domain.LogQuery{ID: first}, []string{first}},
				{"all_sources", domain.LogQuery{ID: "83b636af", Source: "all"}, []string{management, second, first}},
				{"result", domain.LogQuery{ID: "83b636af", Result: "success"}, []string{first}},
				{"key_attempt", domain.LogQuery{ID: "83b636af", KeyID: "earlier-key"}, []string{second}},
				{"model_mismatch", domain.LogQuery{ID: "83b636af", Model: "other"}, []string{}},
				{"missing", domain.LogQuery{ID: "deadbeef"}, []string{}},
				{"no_substring", domain.LogQuery{ID: "3b636af"}, []string{}},
				{"literal_percent", domain.LogQuery{ID: "83b%"}, []string{}},
				{"literal_underscore", domain.LogQuery{ID: "83b_"}, []string{}},
				{"literal_escape", domain.LogQuery{ID: "83b!"}, []string{}},
				{"literal_sql", domain.LogQuery{ID: "83b' OR 1=1 --"}, []string{}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					tc.q.Limit = 100
					page, err := s.Logs(ctx, tc.q)
					got := []string{}
					for _, row := range page.Items {
						got = append(got, row.ID)
					}
					if err != nil || !reflect.DeepEqual(got, tc.want) {
						t.Fatal(got, tc.want, err)
					}
				})
			}
			q := domain.LogQuery{ID: "83b636af", Limit: 1}
			page, err := s.Logs(ctx, q)
			if err != nil || len(page.Items) != 1 || page.Items[0].ID != second || page.NextCursor == nil {
				t.Fatal(page, err)
			}
			q.Before, _ = strconv.ParseInt(*page.NextCursor, 10, 64)
			page, err = s.Logs(ctx, q)
			if err != nil || len(page.Items) != 1 || page.Items[0].ID != first || page.NextCursor != nil {
				t.Fatal(page, err)
			}
		})
	}
}
