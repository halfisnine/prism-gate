package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestHistoricalLogNamesAndStoredLabels(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			var s *SQLStore
			var err error
			if backend == "postgres" {
				path, master, identity := postgresFixture(t)
				s = openTestPostgres(t, path, master, identity)
			} else {
				s, err = OpenSQLite(ctx, t.TempDir())
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if _, err := s.StartLogs(ctx, 8<<20); err != nil {
				t.Fatal(err)
			}
			for version, name := range map[int]string{2: "历史名称", 3: "当前已改名"} {
				raw := fmt.Sprintf(`{"channels":[{"id":"channel","name":%q}],"keys":[{"id":"key","channel_id":"channel","name":%q},{"id":"unnamed","channel_id":"channel","name":""}]}`, name, name+" Key")
				if _, err = s.config.ExecContext(ctx, `INSERT INTO config_versions(id,created_at,note,config_json) VALUES(?,?,?,?)`, version, time.Now().UTC().Format(time.RFC3339Nano), "name fixture", raw); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = s.config.ExecContext(ctx, `UPDATE app_meta SET active_version_id=3 WHERE id=1`); err != nil {
				t.Fatal(err)
			}
			version := domain.VersionID(2)
			request := domain.LogRequest{ID: strings.Repeat("1", 32), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Model: "model", Protocol: domain.Chat, ChannelID: "channel", KeyID: "key", Version: &version, Result: "success", Accepted: true, Attempts: 1}
			attempt := domain.LogAttempt{RequestID: request.ID, Sequence: 1, StartedAt: request.StartedAt, ChannelID: "channel", KeyID: "key", Version: version, Category: "success"}
			if err = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &request}, {Attempt: &attempt}}}); err != nil {
				t.Fatal(err)
			}
			if request.ChannelName != "" || attempt.KeyName != "" {
				t.Fatal("log writer mutated producer-owned events")
			}
			// Model an existing record written before labels were introduced.
			legacy := request
			legacy.ID = strings.Repeat("2", 32)
			raw, _ := json.Marshal(legacy)
			if _, err = s.logs.ExecContext(ctx, `INSERT INTO requests(request_id,started_at,model,protocol,channel_id,key_id,result,log_json) VALUES(?,?,?,?,?,?,?,?)`, legacy.ID, legacy.StartedAt, legacy.Model, legacy.Protocol, legacy.ChannelID, legacy.KeyID, legacy.Result, string(raw)); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{request.ID, legacy.ID} {
				detail, err := s.LogDetail(ctx, id, 0, 10)
				if err != nil || detail.Request.ChannelName != "历史名称" || detail.Request.KeyName != "历史名称 Key" {
					t.Fatal("historical version not respected", detail, err)
				}
				if id == request.ID && (detail.Attempts[0].ChannelName != "历史名称" || detail.Attempts[0].KeyName != "历史名称 Key") {
					t.Fatal("attempt labels missing", detail)
				}
			}
			page, err := s.Logs(ctx, domain.LogQuery{Limit: 10})
			if err != nil || len(page.Items) != 2 || page.Items[0].KeyName != "历史名称 Key" {
				t.Fatal(page, err)
			}
			resolver := logNameResolver{store: s}
			for _, mode := range []string{"missing-version", "draft", "editing", "unnamed"} {
				item := request
				switch mode {
				case "missing-version":
					missing := domain.VersionID(999)
					item.Version = &missing
				case "draft":
					revision := domain.DraftRevision(1)
					item.DraftRevision = &revision
				case "editing":
					item.TestConfigSource = "editing"
				case "unnamed":
					item.KeyID = "unnamed"
				}
				resolver.request(ctx, &item)
				if mode == "unnamed" {
					if item.KeyName != "未命名 Key" {
						t.Fatal(item)
					}
				} else if item.ChannelName != "" || item.KeyName != "" {
					t.Fatal("invented historical labels", mode, item)
				}
			}
			// New logs retain names even after the original version is collected.
			if _, err = s.config.ExecContext(ctx, `DELETE FROM config_versions WHERE id=2`); err != nil {
				t.Fatal(err)
			}
			detail, err := s.LogDetail(ctx, request.ID, 0, 10)
			if err != nil || detail.Request.KeyName != "历史名称 Key" || detail.Attempts[0].ChannelName != "历史名称" {
				t.Fatal("stored names lost with version", detail, err)
			}
			old, err := s.LogDetail(ctx, legacy.ID, 0, 10)
			if err != nil || old.Request.ChannelName != "" || old.Request.KeyName != "" {
				t.Fatal("collected historical version replaced by current names", old, err)
			}
		})
	}
}
