package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func (f *entityFixture) live() domain.Draft {
	f.t.Helper()
	var d domain.Draft
	f.call("GET", "live/draft", nil, 200, &d)
	return d
}
func TestImmediateAtomicSavePreservesPendingAndRestores(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	f.importKey(ch, "single", "live-test-key")
	m := f.model(ch, "before-live")
	pub := f.publish()
	pinned, err := f.server.snapshots.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer pinned.Release()
	// An unrelated old pending change must never be activated by a model save.
	old := f.draft()
	input := channelInput()
	input.Name = "legacy-pending-only"
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: old.Revision, ChannelInput: input}, 200, nil)
	pending := f.draft()
	before := f.live()
	n := f.count("config_versions")
	audits := f.count("operation_audits")
	req := modelRequest(t, ch, "changed-live")
	req.DraftRevision = before.Revision
	req.Routes = m.Routes
	invalid := req
	price := *req.Price
	price.Input = nil
	invalid.Price = &price
	f.call("PATCH", "live/models/"+m.ID, invalid, 422, nil)
	if !reflect.DeepEqual(f.live(), before) || f.count("config_versions") != n || f.count("operation_audits") != audits {
		t.Fatal("validation partially committed")
	}
	var after domain.Draft
	f.call("PATCH", "live/models/"+m.ID, req, 200, &after)
	if after.BaseVersionID <= pub.VersionID || after.Revision != domain.DraftRevision(after.BaseVersionID) || after.Config.Models[0].PublicName != "changed-live" || after.Config.Channels[0].Name == "legacy-pending-only" {
		t.Fatal(after)
	}
	retained := f.draft()
	if !reflect.DeepEqual(retained.Config, pending.Config) || retained.BaseVersionID != pending.BaseVersionID {
		t.Fatal("lost legacy pending")
	}
	if pinned.Snapshot.Version() != pub.VersionID {
		t.Fatal("inflight changed")
	}
	active, err := f.server.snapshots.AcquireActive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := active.Snapshot.Model("changed-live"); !ok {
		t.Fatal("stale local cache")
	}
	active.Release()
	f.call("PATCH", "live/models/"+m.ID, req, 409, nil)
	if f.count("config_versions") != n+1 {
		t.Fatal("CAS made extra version")
	}
	state, _ := f.repo.ReadState(context.Background(), after.Config.Keys[0].ID)
	_, err = f.repo.ChangeState(context.Background(), state.KeyID, state.Revision, false, "manual", false)
	if err != nil {
		t.Fatal(err)
	}
	var restored domain.Draft
	f.call("POST", "live/history/restore", map[string]any{"expected_version": after.Revision, "source_version": pub.VersionID}, 200, &restored)
	if restored.BaseVersionID <= after.BaseVersionID || restored.Config.Models[0].PublicName != "before-live" {
		t.Fatal(restored)
	}
	state, _ = f.repo.ReadState(context.Background(), state.KeyID)
	if state.Enabled {
		t.Fatal("restore enabled key")
	}
	if !reflect.DeepEqual(f.draft().Config, pending.Config) {
		t.Fatal("restore erased legacy pending")
	}
	raw := f.call("GET", "live/releases/"+strconv.Itoa(int(after.BaseVersionID)), nil, 200, nil)
	if !strings.Contains(raw, "对外模型名") || !strings.Contains(raw, "changed-live") {
		t.Fatal("missing human history", raw)
	}
	f.call("POST", "live/draft/publish", map[string]any{}, 404, nil)
}
func TestImmediateFreshCreateAndNoop(t *testing.T) {
	f := entitySetup(t)
	input := domain.ChannelWrite{DraftRevision: f.live().Revision, ChannelInput: channelInput()}
	var d domain.Draft
	f.call("POST", "live/channels", input, 200, &d)
	ch := d.Config.Channels[0].ID
	var imported domain.ImportResult
	f.call("POST", "live/keys/import", domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "single", Content: "live-fresh-key"}, 200, &imported)
	d = f.live()
	req := modelRequest(t, ch, "fresh-live")
	req.DraftRevision = d.Revision
	f.call("POST", "live/models", req, 200, &d)
	n := f.count("config_versions")
	req.DraftRevision = d.Revision
	req.Routes = d.Config.Models[0].Routes
	f.call("PATCH", "live/models/"+d.Config.Models[0].ID, req, 200, &d)
	if f.count("config_versions") != n {
		t.Fatal("no-op created version")
	}
	if len(domain.Differences(f.draft().Config, d.Config)) != 0 {
		t.Fatal("empty legacy draft not synchronized")
	}
	var models domain.ModelPage
	f.call("GET", "live/models", nil, 200, &models)
	if len(models.Items) != 1 || !models.Items[0].Published {
		t.Fatal(models)
	}
}
func TestImmediateConcurrentCAS(t *testing.T) {
	f := entitySetup(t)
	before := f.live()
	var wg sync.WaitGroup
	var success, conflict atomic.Int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			in := domain.ChannelWrite{DraftRevision: before.Revision, ChannelInput: channelInput()}
			in.Name = strconv.Itoa(i) + " concurrent"
			req := newAdminRequest(t, f, "POST", "live/channels", in)
			res, err := f.http.Client().Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			io.Copy(io.Discard, res.Body)
			if res.StatusCode == 200 {
				success.Add(1)
			} else if res.StatusCode == 409 {
				conflict.Add(1)
			} else {
				t.Errorf("unexpected %d", res.StatusCode)
			}
		}(i)
	}
	wg.Wait()
	if success.Load() != 1 || conflict.Load() != 1 || len(f.live().Config.Channels) != 1 {
		t.Fatal(success.Load(), conflict.Load())
	}
}
func TestImmediateCandidateProbesUseFormAndDoNotSave(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		t.Run(string(p), func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), "edited-target") && !strings.Contains(r.URL.Path, "edited-target") {
					t.Error("saved target used", string(raw), r.URL.Path)
				}
				io.WriteString(w, testReply(p))
			}))
			defer ds.Close()
			f := entitySetup(t)
			ch, keys := f.toolChannel(ds.URL)
			m := f.model(ch, "candidate-original")
			f.publish()
			before := f.live()
			legacy := f.draft()
			n := f.count("config_versions")
			state, _ := f.repo.ReadState(context.Background(), keys[0])
			req := modelRequest(t, ch, "candidate-edited")
			req.DraftRevision = before.Revision
			req.Protocols = []domain.Protocol{p}
			req.Routes = m.Routes
			req.Routes[0].DownstreamName = "edited-target"
			var result domain.ProbeResult
			probe := domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: before.BaseVersionID, Candidate: &req, Protocol: p, Prompt: "local test", MaxOutputTokens: 16}
			f.call("POST", "live/models/"+m.ID+"/probe", probe, 200, &result)
			if !result.Success || result.TestConfigSource != "editing" || result.TestBaseVersion == nil || *result.TestBaseVersion != before.BaseVersionID || result.DraftRevision != nil || result.Version != nil {
				t.Fatal(result)
			}
			log := waitManagementLog(t, f, result.RequestID)
			if log.Request.TestConfigSource != "editing" || log.Request.TestBaseVersion == nil || log.Request.DraftRevision != nil || log.Request.Version != nil || len(log.Attempts) != 1 || log.Attempts[0].TestConfigSource != "editing" {
				t.Fatal(log)
			}
			afterState, _ := f.repo.ReadState(context.Background(), keys[0])
			if !reflect.DeepEqual(before, f.live()) || !reflect.DeepEqual(legacy, f.draft()) || !reflect.DeepEqual(state, afterState) || f.count("config_versions") != n {
				t.Fatal("candidate persisted")
			}
			if p == domain.Responses {
				if f.count("response_affinities") != 0 {
					t.Fatal("candidate wrote affinity")
				}
			}
			probe.ExpectedActiveVersion--
			f.call("POST", "live/models/"+m.ID+"/probe", probe, 409, nil)
			if calls.Load() != 1 {
				t.Fatal("stale candidate sent")
			}
		})
	}
}

func newAdminRequest(t *testing.T, f *entityFixture, method, path string, input any) *http.Request {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, f.http.URL+"/api/admin/"+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.admin)
	return req
}

func TestImmediateChannelCandidateAndActiveKeyPagination(t *testing.T) {
	var calls atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Candidate") != "edited" {
			t.Error("unsaved header missing")
		}
		io.WriteString(w, testReply(domain.Chat))
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, keys := f.toolChannel("https://saved.example.test")
	f.model(ch, "channel-candidate")
	f.publish()
	d := f.live()
	var retired domain.RetirementResult
	f.call("DELETE", "live/keys/"+keys[0], map[string]any{"draft_revision": d.Revision}, 200, &retired)
	// LIMIT must be applied after membership filtering, including retired secrets.
	var page domain.KeyPage
	f.call("GET", "live/keys?limit=1&channel_id="+ch, nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != keys[1] || page.NextCursor != nil {
		t.Fatal(page)
	}
	d = f.live()
	candidate := domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: channelInput()}
	candidate.HeaderSet = &map[string]string{"X-Candidate": "edited"}
	candidate.BaseURL = ds.URL
	before := f.draft()
	n := f.count("config_versions")
	var result domain.ProbeResult
	f.call("POST", "live/keys/"+keys[1]+"/probe", domain.ProbeRequest{DraftRevision: d.Revision, Protocol: domain.Chat, Model: "edited-target", Candidate: &candidate, Prompt: "channel edited"}, 200, &result)
	if !result.Success || result.TestConfigSource != "editing" || result.TestBaseVersion == nil || result.Version != nil {
		t.Fatal(result)
	}
	log := waitManagementLog(t, f, result.RequestID)
	if log.Request.TestConfigSource != "editing" || log.Request.TestBaseVersion == nil || log.Request.Version != nil {
		t.Fatal(log)
	}
	if !reflect.DeepEqual(f.live(), d) || !reflect.DeepEqual(f.draft(), before) || f.count("config_versions") != n || calls.Load() != 1 {
		t.Fatal("channel candidate persisted")
	}
}
func TestImmediateEditingQuotaKeepsKeyEnabledAndCurrentDisables(t *testing.T) {
	var calls atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(403)
		io.WriteString(w, quotaLogError)
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, keys := f.toolChannel(ds.URL)
	m := f.model(ch, "quota-live")
	f.publish()
	d := f.live()
	candidate := modelRequest(t, ch, "quota-live")
	candidate.DraftRevision = d.Revision
	candidate.Routes = m.Routes
	before := map[string]domain.KeyState{}
	for _, key := range keys {
		before[key], _ = f.repo.ReadState(context.Background(), key)
	}
	var edited domain.ProbeResult
	f.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: d.BaseVersionID, Candidate: &candidate, Protocol: domain.Chat, Prompt: "local"}, 200, &edited)
	if edited.Success || edited.Attempts != 2 {
		t.Fatal(edited)
	}
	for _, key := range keys {
		state, _ := f.repo.ReadState(context.Background(), key)
		if !reflect.DeepEqual(state, before[key]) {
			t.Fatal("candidate disabled actual key", state)
		}
	}
	var current domain.ProbeResult
	f.call("POST", "live/models/"+m.ID+"/probe", domain.ModelProbeRequest{ConfigSource: "published", ExpectedActiveVersion: d.BaseVersionID, Protocol: domain.Chat, Prompt: "local"}, 200, &current)
	if current.Success || current.Attempts != 2 || current.Version == nil {
		t.Fatal(current)
	}
	for _, key := range keys {
		state, _ := f.repo.ReadState(context.Background(), key)
		if state.Enabled {
			t.Fatal("current test did not apply actual quota state")
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}
