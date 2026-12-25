package store

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogModelPrefix(t *testing.T) {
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
			now := time.Now().UTC()
			names := []string{"[ais-次B]", "[ais-次B]Gemini", "[AIS-次B]gpt", "x[ais-次B]gemini", "literal%_!one", "literalXYZone", "[ais-次B]management", "[ais-次B]expired"}
			events := []domain.LogEvent{}
			for i, name := range names {
				r := domain.LogRequest{ID: fmt.Sprintf("%032x", i+1), StartedAt: now.Add(time.Duration(i) * time.Millisecond).Format(time.RFC3339Nano), Model: name, ChannelID: "channel-a", Protocol: domain.Chat, Result: "error", Accepted: true}
				if i == 1 {
					r.Result = "success"
				}
				if i == 2 {
					r.ChannelID = "channel-b"
					r.Protocol = domain.Messages
				}
				if i == 6 {
					r.Source = "model_test"
				}
				if i == 7 {
					r.StartedAt = now.Add(-8 * 24 * time.Hour).Format(time.RFC3339Nano)
				}
				events = append(events, domain.LogEvent{Request: &r})
			}
			events = append(events, domain.LogEvent{Attempt: &domain.LogAttempt{RequestID: fmt.Sprintf("%032x", 2), Sequence: 1, StartedAt: now.Format(time.RFC3339Nano), KeyID: "attempt-key"}})
			if err := s.WriteLogBatch(ctx, domain.LogBatch{Events: events}); err != nil {
				t.Fatal(err)
			}
			// No matching current model configuration exists: search must use recorded names.
			for _, tc := range []struct {
				name string
				q    domain.LogQuery
				want []string
			}{
				{"old_exact", domain.LogQuery{Model: names[0]}, names[:1]},
				{"explicit_exact", domain.LogQuery{Model: names[0], ModelMatch: "exact"}, names[:1]},
				{"prefix", domain.LogQuery{Model: names[0], ModelMatch: "prefix"}, []string{names[2], names[1], names[0]}},
				{"case_space", domain.LogQuery{Model: " [AiS-次B]g \n", ModelMatch: "prefix"}, []string{names[2], names[1]}},
				{"literal_symbols", domain.LogQuery{Model: "literal%_!", ModelMatch: "prefix"}, names[4:5]},
				{"not_substring", domain.LogQuery{Model: "次B]", ModelMatch: "prefix"}, []string{}},
				{"all_sources", domain.LogQuery{Model: names[0], ModelMatch: "prefix", Source: "all"}, []string{names[6], names[2], names[1], names[0]}},
				{"management", domain.LogQuery{Model: names[0], ModelMatch: "prefix", Source: "management"}, names[6:7]},
				{"combined", domain.LogQuery{Model: names[0], ModelMatch: "prefix", Result: "success", ChannelID: "channel-a", Protocol: string(domain.Chat), KeyID: "attempt-key", From: now.Add(-time.Second).Format(time.RFC3339Nano), To: now.Add(time.Second).Format(time.RFC3339Nano)}, names[1:2]},
				{"wrong_key", domain.LogQuery{Model: names[0], ModelMatch: "prefix", KeyID: "missing"}, []string{}},
				{"time", domain.LogQuery{Model: names[0], ModelMatch: "prefix", To: now.Add(-time.Second).Format(time.RFC3339Nano)}, []string{}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					tc.q.Limit = 100
					page, err := s.Logs(ctx, tc.q)
					got := []string{}
					for _, row := range page.Items {
						got = append(got, row.Model)
					}
					if err != nil || !reflect.DeepEqual(got, tc.want) {
						t.Fatal(got, tc.want, err)
					}
				})
			}
			q := domain.LogQuery{Model: names[0], ModelMatch: "prefix", Limit: 1}
			for i, name := range []string{names[2], names[1], names[0]} {
				page, err := s.Logs(ctx, q)
				if err != nil || len(page.Items) != 1 || page.Items[0].Model != name || (page.NextCursor == nil) != (i == 2) {
					t.Fatal(page, err)
				}
				if page.NextCursor != nil {
					q.Before, _ = strconv.ParseInt(*page.NextCursor, 10, 64)
				}
			}
			if _, err := s.Logs(ctx, domain.LogQuery{ModelMatch: "unknown", Limit: 1}); err == nil {
				t.Fatal("invalid model mode accepted")
			}
		})
	}
}
