package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestDraftModelFourProtocolsBeforePublication(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		t.Run(string(p), func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "draft input") {
					t.Error("lost prompt")
				}
				io.WriteString(w, testReply(p))
			}))
			defer ds.Close()
			f := entitySetup(t)
			ch, keys := f.toolChannel(ds.URL)
			m := f.model(ch, "draft-only-model")
			_, err := f.repo.MutateDraft(context.Background(), f.draft().Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
				c.Models[0].Protocols = []domain.Protocol{p}
				return []domain.AuditEvent{{Action: domain.AuditModel, EntityID: m.ID}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			before := f.draft()
			active, _ := f.repo.ActiveVersion(context.Background())
			state, _ := f.repo.ReadState(context.Background(), keys[0])
			var cfg domain.ModelProbeConfig
			f.call("GET", "models/"+m.ID+"/test-config?config_source=draft", nil, 200, &cfg)
			if cfg.ConfigSource != "draft" || cfg.DraftRevision == nil || *cfg.DraftRevision != before.Revision || cfg.Version != 0 {
				t.Fatal(cfg)
			}
			f.call("GET", "models/"+m.ID+"/test-config", nil, 422, nil)
			var result domain.ProbeResult
			req := domain.ModelProbeRequest{ConfigSource: "draft", ExpectedDraftRevision: before.Revision, Protocol: p, Prompt: "draft input", MaxOutputTokens: 32}
			f.call("POST", "models/"+m.ID+"/probe", req, 200, &result)
			if !result.Success || result.Text != "真实回答" || result.Version != nil || result.DraftRevision == nil || *result.DraftRevision != before.Revision || result.Attempts != 1 || !strings.Contains(result.Warning, "不改变实际Key") {
				t.Fatal(result)
			}
			log := waitManagementLog(t, f, result.RequestID)
			if log.Request.Source != "model_test" || log.Request.Version != nil || log.Request.DraftRevision == nil || *log.Request.DraftRevision != before.Revision || len(log.Attempts) != 1 || log.Attempts[0].DraftRevision == nil || log.Attempts[0].Version != 0 || log.Attempts[0].SnapshotID == "" {
				t.Fatal(log)
			}
			raw := f.call("GET", "logs/"+result.RequestID, nil, 200, nil)
			if strings.Contains(raw, `"config_version":0`) {
				t.Fatal("fictitious version")
			}
			latest, _ := f.repo.ActiveVersion(context.Background())
			afterState, _ := f.repo.ReadState(context.Background(), keys[0])
			if active != latest || !reflect.DeepEqual(before, f.draft()) || !reflect.DeepEqual(state, afterState) || calls.Load() != 1 {
				t.Fatal("draft probe changed business state")
			}
			if p == domain.Responses {
				_, err = f.repo.ResponseAffinity(context.Background(), domain.Responses, "management", domain.ResponseHash("resp_management"), time.Now())
				if !errors.Is(err, domain.ErrNotFound) {
					t.Fatal("draft created affinity", err)
				}
			}
			var overview domain.LogOverview
			f.call("GET", "overview", nil, 200, &overview)
			if overview.Totals.Requests != 0 || overview.Totals.Attempts != 0 {
				t.Fatal("draft polluted business statistics")
			}
			bad := req
			bad.ExpectedDraftRevision--
			f.call("POST", "models/"+m.ID+"/probe", bad, 409, nil)
			bad = req
			bad.ConfigSource = "spoof"
			f.call("POST", "models/"+m.ID+"/probe", bad, 422, nil)
			if calls.Load() != 1 {
				t.Fatal("invalid input sent request")
			}
			f.publish()
			if !reflect.DeepEqual(log, waitManagementLog(t, f, result.RequestID)) {
				t.Fatal("publication rewrote draft history")
			}
		})
	}
}

func TestDraftModelSelectsSavedTargetAndKeepsPublishedTest(t *testing.T) {
	var bodies []string
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		io.WriteString(w, testReply(domain.Chat))
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, _ := f.toolChannel(ds.URL)
	m := f.model(ch, "original-name")
	pub := f.publish()
	input := modelRequest(t, ch, "edited-name")
	input.DraftRevision = f.draft().Revision
	input.Routes = m.Routes
	input.Routes[0].DownstreamName = "edited-target"
	f.call("PATCH", "models/"+m.ID, input, 200, nil)
	before := f.draft()
	var result domain.ProbeResult
	f.call("POST", "models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "draft", ExpectedDraftRevision: before.Revision, Protocol: domain.Chat, Prompt: "draft"}, 200, &result)
	if !result.Success || !strings.Contains(bodies[0], "edited-target") {
		t.Fatal(result, bodies)
	}
	f.call("POST", "models/"+m.ID+"/probe", domain.ModelProbeRequest{ExpectedActiveVersion: pub.VersionID, Protocol: domain.Chat, Prompt: "published"}, 200, &result)
	if !result.Success || strings.Contains(bodies[1], "edited-target") || result.Version == nil || *result.Version != pub.VersionID {
		t.Fatal(result, bodies)
	}
	if !reflect.DeepEqual(before, f.draft()) {
		t.Fatal("tests changed draft")
	}
}

func TestDraftModelQuotaFailoverAndAuthorizationAcrossNodes(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "sqlite", true: "postgres"}[shared], func(t *testing.T) {
			var f, reader *entityFixture
			if shared {
				f, reader = failoverPGNodes(t)
			} else {
				f = entitySetup(t)
				reader = f
			}
			var calls atomic.Int32
			var change atomic.Bool
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if change.Load() {
					_, err := f.repo.MutateDraft(context.Background(), f.draft().Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
						return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
					})
					if err != nil {
						t.Error(err)
					}
				}
				if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer A") {
					w.WriteHeader(403)
					io.WriteString(w, quotaLogError)
				} else {
					io.WriteString(w, testReply(domain.Chat))
				}
			}))
			defer ds.Close()
			a, b := configureLoggedFailover(t, f, ds.URL)
			before := f.draft()
			model := before.Config.Models[0]
			states := map[string]domain.KeyState{}
			for _, key := range before.Config.Keys {
				state, err := f.repo.ReadState(context.Background(), key.ID)
				if err != nil {
					t.Fatal(err)
				}
				states[key.ID] = state
			}
			req := domain.ModelProbeRequest{ConfigSource: "draft", ExpectedDraftRevision: before.Revision, Protocol: domain.Chat, Prompt: "test"}
			var result domain.ProbeResult
			reader.call("POST", "models/"+model.ID+"/probe", req, 200, &result)
			if !result.Success || result.ChannelID != b || result.Attempts != 3 || calls.Load() != 3 {
				t.Fatal(result, calls.Load())
			}
			log := waitManagementLog(t, reader, result.RequestID)
			if len(log.Attempts) != 3 || log.Attempts[0].ChannelID != a || log.Attempts[0].Category != "quota_insufficient" {
				t.Fatal(log)
			}
			for id, want := range states {
				got, err := reader.repo.ReadState(context.Background(), id)
				if err != nil || !reflect.DeepEqual(want, got) {
					t.Fatal("draft quota changed actual key", id, got, err)
				}
			}
			if !reflect.DeepEqual(before, f.draft()) {
				t.Fatal("draft test published/modified draft")
			}
			// A mutation after the first authorized call must block a second call.
			change.Store(true)
			reader.call("POST", "models/"+model.ID+"/probe", req, 409, nil)
			if calls.Load() != 4 {
				t.Fatal("stale draft called downstream again", calls.Load())
			}
		})
	}
}
