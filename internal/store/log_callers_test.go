package store

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestLogCallerRequestID(t *testing.T) {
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
			if err := s.StartDiagnostics(ctx, 8<<20, 1<<20); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			const caller = "Silvermoon_20261228.001"
			var events []domain.LogEvent
			var records []domain.Diagnostic
			var want []string
			// Reverse request-ID order relative to the log sequence. More than a
			// SQLite metadata batch proves pagination merges by log order.
			for i := 0; i < 215; i++ {
				id := fmt.Sprintf("%032x", 1000-i)
				r := domain.LogRequest{ID: id, StartedAt: now.Format(time.RFC3339Nano), Model: "historical-model", Protocol: domain.Chat, Result: "success", ChannelID: "channel-a"}
				events = append(events, domain.LogEvent{Request: &r})
				want = append([]string{id}, want...)
				d := domain.Diagnostic{RequestID: id, CallerRequestID: caller, StartedAt: r.StartedAt}
				records = append(records, d)
				if i%20 == 0 {
					d.Attempt = 1
					records = append(records, d)
				}
			}
			// Other caller, trace-ID-only collision, expired log, expired
			// diagnostic, case mismatch, and an unrelated management request.
			for i := 0; i < 6; i++ {
				id := fmt.Sprintf("%032x", 2000+i)
				r := domain.LogRequest{ID: id, StartedAt: now.Format(time.RFC3339Nano), Model: "other", Protocol: domain.Messages, Result: "error"}
				d := domain.Diagnostic{RequestID: id, StartedAt: r.StartedAt, CallerRequestID: caller}
				switch i {
				case 0:
					d.CallerRequestID += "suffix"
				case 1:
					d.TraceID, d.CallerRequestID = caller, ""
				case 2:
					r.StartedAt = now.Add(-8 * 24 * time.Hour).Format(time.RFC3339Nano)
				case 3:
					d.StartedAt = now.Add(-8 * 24 * time.Hour).Format(time.RFC3339Nano)
				case 4:
					d.CallerRequestID = strings.ToLower(caller)
				case 5:
					r.Source = "model_test"
				}
				events = append(events, domain.LogEvent{Request: &r})
				records = append(records, d)
			}
			events = append(events, domain.LogEvent{Attempt: &domain.LogAttempt{RequestID: want[0], Sequence: 1, StartedAt: now.Format(time.RFC3339Nano), KeyID: "attempt-key"}})
			if err := s.WriteLogBatch(ctx, domain.LogBatch{Events: events}); err != nil {
				t.Fatal(err)
			}
			if err := s.WriteDiagnostics(ctx, records); err != nil {
				t.Fatal(err)
			}
			// A filter reads indexed identifiers only, never diagnostic JSON or bodies.
			if _, err := s.diagnostics.ExecContext(ctx, `UPDATE diagnostic_records SET record_json='unreadable body trap'`); err != nil {
				t.Fatal(err)
			}
			q := domain.LogQuery{CallerRequestID: " " + caller + " ", Limit: 17}
			var got []string
			for {
				page, err := s.Logs(ctx, q)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range page.Items {
					got = append(got, r.ID)
				}
				if page.NextCursor == nil {
					break
				}
				if len(page.Items) != q.Limit {
					t.Fatal("short page", page)
				}
				q.Before, _ = strconv.ParseInt(*page.NextCursor, 10, 64)
				if len(got) > len(want) {
					t.Fatal("duplicate pages")
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("caller filtering lost, duplicated or reordered requests", len(got), len(want))
			}
			for _, tc := range []struct {
				q     domain.LogQuery
				count int
			}{
				{domain.LogQuery{CallerRequestID: caller, Model: "historical", ModelMatch: "prefix", ChannelID: "channel-a", Protocol: string(domain.Chat), Result: "success", KeyID: "attempt-key", ID: want[0], From: now.Add(-time.Second).Format(storedTime), To: now.Add(time.Second).Format(storedTime)}, 1},
				{domain.LogQuery{CallerRequestID: caller, Source: "management"}, 1},
				{domain.LogQuery{CallerRequestID: caller, Source: "all", Model: "other"}, 1},
				{domain.LogQuery{CallerRequestID: caller, Protocol: string(domain.Gemini)}, 0},
				{domain.LogQuery{CallerRequestID: "Silvermoon_20261228"}, 0},
				{domain.LogQuery{CallerRequestID: "missing"}, 0},
			} {
				tc.q.Limit = 100
				page, err := s.Logs(ctx, tc.q)
				if err != nil || len(page.Items) != tc.count {
					t.Fatal(tc.q, len(page.Items), tc.count, err)
				}
			}
			for _, id := range []string{"invalid/id", strings.Repeat("a", 129)} {
				if _, err := s.Logs(ctx, domain.LogQuery{CallerRequestID: id, Limit: 1}); err == nil {
					t.Fatal("invalid caller accepted")
				}
			}
		})
	}
}
