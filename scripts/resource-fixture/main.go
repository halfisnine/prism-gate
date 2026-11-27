// resource-fixture only creates isolated benchmark data; it is not a server API.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
)

func main() {
	if len(os.Args) != 3 {
		panic("usage: resource-fixture NEW_DATA_DIR MOCK_URL")
	}
	ctx := context.Background()
	dir := os.Args[1]
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		panic("data directory must not exist")
	}
	s, e := store.OpenSQLite(ctx, dir)
	must(e)
	defer s.Close()
	d, e := s.MutateDraft(ctx, 1, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for i := 0; i < 200; i++ {
			id := fmt.Sprintf("bench-ch-%03d", i)
			c.Channels = append(c.Channels, domain.Channel{ID: id, Name: id, Adapter: domain.NewAPI, BaseURL: os.Args[2], Enabled: true, Protocols: []domain.Protocol{domain.Chat}, RouteIdentityID: fmt.Sprintf("bench-identity-%03d", i), HeaderSet: map[string]string{}, HeaderRemove: []string{}, ErrorRules: []domain.ErrorRule{}, IPRewrite: domain.IPRewrite{Headers: []string{}, Addresses: []string{}, Bindings: map[string]string{}}})
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "benchmark-fixture"}}, nil
	})
	must(e)
	for i := 0; i < 200; i++ {
		_, e = s.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: d.Config.Channels[i].ID, Format: "lines", Content: fmt.Sprintf("bench-key-%03d-a\nbench-key-%03d-b\nbench-key-%03d-c\nbench-key-%03d-d", i, i, i, i)})
		must(e)
		d, e = s.Draft(ctx)
		must(e)
	}
	one, _ := domain.ParseMoney("1")
	two, _ := domain.ParseMoney("2")
	zero, _ := domain.ParseMoney("0")
	d, e = s.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		for i := 0; i < 200; i++ {
			for j := 0; j < 10; j++ {
				id := fmt.Sprintf("bench-model-%03d-%02d", i, j)
				c.Models = append(c.Models, domain.Model{ID: id, PublicName: id, ChannelID: c.Channels[i].ID, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{ID: id + "-a", DownstreamName: "native-a", Enabled: true, Weight: 1}, {ID: id + "-b", DownstreamName: "native-b", Enabled: true, Weight: 1}}})
				c.Prices = append(c.Prices, domain.Price{ModelID: id, BillingType: domain.TokenBilling, Input: &one, Output: &two, CacheRead: &zero, CacheWrite: &zero})
			}
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "benchmark-fixture"}}, nil
	})
	must(e)
	_, e = s.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1, Note: "resource fixture: 200 channels, 2000 models, 800 keys"}, d.Config, 3600)
	must(e)
	// Exercise bounded startup retention cleanup without unbounded fixture memory.
	for batch := 0; batch < 5; batch++ {
		events := make([]domain.LogEvent, 0, 100)
		for i := 0; i < 100; i++ {
			r := domain.LogRequest{ID: fmt.Sprintf("old-bench-%03d-%03d", batch, i), StartedAt: time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339Nano), Protocol: domain.Chat, Result: "success"}
			events = append(events, domain.LogEvent{Request: &r})
		}
		must(s.WriteLogBatch(ctx, domain.LogBatch{Events: events}))
	}
	raw, _ := json.Marshal(map[string]any{"channels": 200, "models": 2000, "keys": 800, "old_logs": 500})
	must(os.WriteFile(filepath.Join(filepath.Dir(dir), "fixture.json"), raw, 0600))
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
