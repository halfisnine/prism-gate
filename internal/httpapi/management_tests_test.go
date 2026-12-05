package httpapi

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitManagementLog(t *testing.T, f *entityFixture, id string) domain.LogDetail {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		d, err := f.repo.LogDetail(context.Background(), id, 0, 100)
		if err == nil {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("management log not persisted")
	return domain.LogDetail{}
}
func testReply(p domain.Protocol) string {
	switch p {
	case domain.Responses:
		return `{"id":"resp_management","object":"response","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"真实回答"}]}],"usage":{"input_tokens":9,"output_tokens":3}}`
	case domain.Messages:
		return `{"type":"message","content":[{"type":"text","text":"真实回答"}],"usage":{"input_tokens":9,"output_tokens":3}}`
	case domain.Gemini:
		return `{"candidates":[{"content":{"parts":[{"text":"真实回答"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":3}}`
	default:
		return `{"choices":[{"message":{"content":"真实回答"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":3}}`
	}
}
func TestManagementProbesFourProtocolsAndHistoricalSnapshots(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		t.Run(string(p), func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("User-Agent"); got != "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0" {
					t.Errorf("unexpected downstream User-Agent: %q", got)
				}
				calls.Add(1)
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "管理测试输入") || !strings.Contains(string(body), "64") {
					t.Error("missing custom input/limit", string(body))
				}
				if strings.Contains(string(body), `"stream":true`) {
					t.Error("stream test")
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, testReply(p))
			}))
			defer ds.Close()
			f := entitySetup(t)
			ch, keys := f.toolChannel(ds.URL)
			m := f.model(ch, "management-model")
			_, err := f.repo.MutateDraft(context.Background(), f.draft().Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
				c.Models[0].Protocols = []domain.Protocol{p}
				return []domain.AuditEvent{{Action: domain.AuditModel, EntityID: m.ID}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			pub := f.publish()
			before := f.draft()
			state, _ := f.repo.ReadState(context.Background(), keys[0])
			_, err = f.server.states.Change(context.Background(), keys[0], state.Revision, false, "manual", false)
			if err != nil {
				t.Fatal(err)
			}
			disabled, _ := f.repo.ReadState(context.Background(), keys[0])
			var channelResult domain.ProbeResult
			f.call("POST", "keys/"+keys[0]+"/probe", domain.ProbeRequest{DraftRevision: before.Revision, Protocol: p, Model: "native-model", Prompt: "管理测试输入", MaxOutputTokens: 64}, 200, &channelResult)
			if !channelResult.Success || channelResult.Text != "真实回答" || !channelResult.ResponseValid || channelResult.Usage.Input == nil || *channelResult.Usage.Input != 9 || channelResult.DraftRevision == nil || channelResult.Version != nil {
				t.Fatal(channelResult)
			}
			after, _ := f.repo.ReadState(context.Background(), keys[0])
			if !reflect.DeepEqual(disabled, after) {
				t.Fatal("channel test changed disabled key")
			}
			channelLog := waitManagementLog(t, f, channelResult.RequestID)
			if channelLog.Request.Source != "channel_test" || channelLog.Request.Version != nil || channelLog.Request.DraftRevision == nil || len(channelLog.Attempts) != 1 || channelLog.Attempts[0].SnapshotID == "" || channelLog.Attempts[0].DraftRevision == nil || *channelLog.Attempts[0].DraftRevision != before.Revision || channelLog.Attempts[0].Version != 0 {
				t.Fatal(channelLog)
			}
			rawChannelLog := f.call("GET", "logs/"+channelResult.RequestID, nil, 200, nil)
			if strings.Contains(rawChannelLog, `"config_version":0`) {
				t.Fatal("draft attempt exposed fictitious published version")
			}
			var config domain.ModelProbeConfig
			f.call("GET", "models/"+m.ID+"/test-config", nil, 200, &config)
			var result domain.ProbeResult
			f.call("POST", "models/"+m.ID+"/probe", domain.ModelProbeRequest{ExpectedActiveVersion: config.Version, Protocol: p, Prompt: "管理测试输入", MaxOutputTokens: 64}, 200, &result)
			if !result.Success || result.Text != "真实回答" || result.Version == nil || *result.Version != pub.VersionID || result.KeyID == keys[0] || result.Attempts != 1 || result.Usage.Output == nil || *result.Usage.Output != 3 {
				t.Fatal(result)
			}
			detail := waitManagementLog(t, f, result.RequestID)
			if detail.Request.Source != "model_test" || detail.Request.UpstreamSlot != "management" || detail.Request.Version == nil || len(detail.Attempts) != 1 || detail.Attempts[0].SnapshotID == "" {
				t.Fatal(detail)
			}
			for _, pair := range []struct {
				id  string
				seq string
			}{{channelResult.RequestID, "1"}, {result.RequestID, "1"}, {result.RequestID, "final"}} {
				var snap domain.FailureSnapshot
				f.call("GET", "logs/"+pair.id+"/snapshot?attempt="+pair.seq, nil, 200, &snap)
				field := "response_body"
				if pair.seq == "final" {
					field = "upstream_response"
				}
				if decodedField(snap, field) != testReply(p) {
					t.Fatal("response not preserved", snap)
				}
			}
			for _, source := range []string{"", "management", "channel_test", "model_test", "all"} {
				var page domain.LogPage
				f.call("GET", "logs?source="+source, nil, 200, &page)
				want := 2
				if source == "" {
					want = 0
				}
				if source == "channel_test" || source == "model_test" {
					want = 1
				}
				if len(page.Items) != want {
					t.Fatalf("%s: %d", source, len(page.Items))
				}
			}
			var overview domain.LogOverview
			f.call("GET", "overview", nil, 200, &overview)
			if overview.Totals.Requests != 0 || overview.Totals.Attempts != 0 || overview.Totals.InputTokens != 0 {
				t.Fatal("test polluted business", overview.Totals)
			}
			if !reflect.DeepEqual(before, f.draft()) || calls.Load() != 2 {
				t.Fatal("test changed draft or call count")
			}
			// A later publication must not rewrite prior snapshots/version/provenance.
			f.publish()
			historical := waitManagementLog(t, f, result.RequestID)
			if !reflect.DeepEqual(historical, detail) {
				t.Fatal("historical log changed")
			}
		})
	}
}
func TestManagementModelProbeUsesPublishedAndRejectsInvalidInput(t *testing.T) {
	var calls atomic.Int32
	var lastBody atomic.Value
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		lastBody.Store(string(body))
		io.WriteString(w, testReply(domain.Chat))
	}))
	defer ds.Close()
	f := entitySetup(t)
	ch, keys := f.toolChannel(ds.URL)
	m := f.model(ch, "published-name")
	f.call("GET", "models/"+m.ID+"/test-config", nil, 422, nil)
	pub := f.publish()
	old := pub.VersionID
	input := modelRequest(t, ch, "draft-name")
	input.DraftRevision = f.draft().Revision
	input.Routes = m.Routes
	input.Routes[0].DownstreamName = "draft-target"
	f.call("PATCH", "models/"+m.ID, input, 200, nil)
	var result domain.ProbeResult
	req := domain.ModelProbeRequest{ExpectedActiveVersion: old, Protocol: domain.Chat, Prompt: "custom", MaxOutputTokens: 64}
	f.call("POST", "models/"+m.ID+"/probe", req, 200, &result)
	if !result.Success || strings.Contains(lastBody.Load().(string), "draft-target") || strings.Contains(lastBody.Load().(string), "draft-name") {
		t.Fatal("used draft", result, lastBody.Load())
	}
	for _, change := range []func(*domain.ModelProbeRequest){func(r *domain.ModelProbeRequest) { r.ExpectedActiveVersion++ }, func(r *domain.ModelProbeRequest) { r.Protocol = domain.Messages }, func(r *domain.ModelProbeRequest) { r.Prompt = strings.Repeat("x", 4097) }, func(r *domain.ModelProbeRequest) { r.Prompt = "  " }, func(r *domain.ModelProbeRequest) { r.MaxOutputTokens = 513 }} {
		bad := req
		change(&bad)
		status := 422
		if bad.ExpectedActiveVersion != old {
			status = 409
		}
		f.call("POST", "models/"+m.ID+"/probe", bad, status, nil)
	}
	f.publish()
	f.call("POST", "models/"+m.ID+"/probe", req, 409, nil)
	f.call("POST", "keys/"+keys[0]+"/probe", domain.ProbeRequest{DraftRevision: 1, Protocol: domain.Chat, Model: "m"}, 409, nil)
	f.call("GET", "logs?source=spoof", nil, 400, nil)
	// Management source is not a client-controlled option, and upstream keys cannot call tests.
	headers := http.Header{"Authorization": {"Bearer " + f.server.config.Auth.UpstreamKeys[0].Value}}
	f.publicGet("/api/admin/models/"+m.ID+"/test-config", headers, 401)
	raw, _ := json.Marshal(req)
	httpReq, _ := http.NewRequest("POST", f.http.URL+"/api/admin/models/"+m.ID+"/probe", strings.NewReader(string(raw)))
	httpReq.Header = headers
	response, err := f.http.Client().Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 401 {
		t.Fatal(response.StatusCode)
	}
	if calls.Load() != 1 {
		t.Fatal("invalid input called downstream", calls.Load())
	}
	status, _ := f.loggedCall(`{"model":"draft-name","source":"model_test","messages":[{"role":"user","content":"normal"}]}`)
	if status != 200 {
		t.Fatal(status)
	}
	page := f.waitLogs(1)
	if page.Items[0].Source != "" {
		t.Fatal("client forged test source")
	}
}
func TestManagementModelProbeQuotaFailoverAndSharedLogs(t *testing.T) {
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
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer A") {
					w.WriteHeader(403)
					io.WriteString(w, quotaLogError)
				} else {
					io.WriteString(w, testReply(domain.Chat))
				}
			}))
			defer ds.Close()
			a, b := configureLoggedFailover(t, f, ds.URL)
			d := f.draft()
			model := d.Config.Models[0]
			var cfg domain.ModelProbeConfig
			reader.call("GET", "models/"+model.ID+"/test-config", nil, 200, &cfg)
			var result domain.ProbeResult
			reader.call("POST", "models/"+model.ID+"/probe", domain.ModelProbeRequest{ExpectedActiveVersion: cfg.Version, Protocol: domain.Chat, Prompt: "test", MaxOutputTokens: 64}, 200, &result)
			if !result.Success || result.ChannelID != b || result.Attempts != 3 || calls.Load() != 3 {
				t.Fatal(result, calls.Load())
			}
			detail := waitManagementLog(t, f, result.RequestID)
			if len(detail.Attempts) != 3 || detail.Attempts[0].ChannelID != a || detail.Attempts[0].Category != "quota_insufficient" || detail.Attempts[2].ChannelID != b {
				t.Fatal(detail)
			}
			for i, attempt := range detail.Attempts {
				if attempt.Source != "model_test" || attempt.SnapshotID == "" {
					t.Fatal(attempt)
				}
				if i < 2 {
					state, err := f.repo.ReadState(context.Background(), attempt.KeyID)
					if err != nil || state.Enabled {
						t.Fatal("quota key not disabled", state, err)
					}
				}
			}
			var page domain.LogPage
			f.call("GET", "logs?source=management", nil, 200, &page)
			if len(page.Items) != 1 {
				t.Fatal(page)
			}
			var overview domain.LogOverview
			f.call("GET", "overview", nil, 200, &overview)
			if overview.Totals.Requests != 0 || overview.Totals.Attempts != 0 || overview.Totals.InputTokens != 0 {
				t.Fatal(overview.Totals)
			}
			if !reflect.DeepEqual(d, f.draft()) {
				t.Fatal("model probe changed draft")
			}
		})
	}
}

func TestManagementChannelFailuresAreLoggedWithoutStateChanges(t *testing.T) {
	for _, scenario := range []string{"quota", "invalid_200", "truncated", "transport"} {
		t.Run(scenario, func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch scenario {
				case "quota":
					w.WriteHeader(403)
					io.WriteString(w, quotaLogError)
				case "invalid_200":
					io.WriteString(w, `{"ok":true}`)
				case "truncated":
					io.WriteString(w, strings.Repeat("x", 40<<10))
				}
			}))
			endpoint := ds.URL
			if scenario == "transport" {
				ds.Close()
			} else {
				defer ds.Close()
			}
			f := entitySetup(t)
			_, keys := f.toolChannel(endpoint)
			before := f.draft()
			stateBefore, _ := f.repo.ReadState(context.Background(), keys[0])
			var result domain.ProbeResult
			f.call("POST", "keys/"+keys[0]+"/probe", domain.ProbeRequest{DraftRevision: before.Revision, Protocol: domain.Chat, Model: "target", Prompt: "failure", MaxOutputTokens: 64}, 200, &result)
			if result.Success || len(result.RequestID) != 32 || len(result.ResponseBody) > 32<<10 {
				t.Fatal(result)
			}
			if scenario == "truncated" && !result.Truncated {
				t.Fatal(result)
			}
			if scenario == "quota" && result.Category != "quota_insufficient" {
				t.Fatal(result)
			}
			if scenario == "invalid_200" && result.Category != "invalid_response" {
				t.Fatal(result)
			}
			if scenario == "transport" && result.Category != "transport_error" {
				t.Fatal(result)
			}
			detail := waitManagementLog(t, f, result.RequestID)
			if detail.Request.Result == "success" || detail.Request.Source != "channel_test" || detail.Request.SnapshotID == "" || len(detail.Attempts) != 1 {
				t.Fatal(detail)
			}
			stateAfter, _ := f.repo.ReadState(context.Background(), keys[0])
			if !reflect.DeepEqual(stateBefore, stateAfter) || !reflect.DeepEqual(before, f.draft()) {
				t.Fatal("channel failure changed state/config")
			}
			var snap domain.FailureSnapshot
			f.call("GET", "logs/"+result.RequestID+"/snapshot?attempt=1", nil, 200, &snap)
			if scenario == "truncated" && !snap.Fields["response_body"].Truncated {
				t.Fatal("lost truncation marker")
			}
			if scenario == "quota" && (detail.Attempts[0].ClassificationRule == "" || decodedField(snap, "response_body") != quotaLogError) {
				t.Fatal("lost classification/evidence", detail.Attempts[0])
			}
		})
	}
}

func TestManagementModelProbeNoKeyAndInvalidSuccessRemainVisible(t *testing.T) {
	var calls atomic.Int32
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, `{"ok":true}`) }))
	defer ds.Close()
	f := entitySetup(t)
	ch, keys := f.toolChannel(ds.URL)
	m := f.model(ch, "model-errors")
	pub := f.publish()
	req := domain.ModelProbeRequest{ExpectedActiveVersion: pub.VersionID, Protocol: domain.Chat, Prompt: "test", MaxOutputTokens: 64}
	var result domain.ProbeResult
	f.call("POST", "models/"+m.ID+"/probe", req, 200, &result)
	if result.Success || result.ResponseValid || result.Category != "invalid_response" || result.ResponseBody != `{"ok":true}` {
		t.Fatal(result)
	}
	detail := waitManagementLog(t, f, result.RequestID)
	if detail.Request.Result == "success" || detail.Request.Reason != "invalid_response" {
		t.Fatal(detail)
	}
	for _, id := range keys {
		state, _ := f.repo.ReadState(context.Background(), id)
		if _, err := f.server.states.Change(context.Background(), id, state.Revision, false, "manual", false); err != nil {
			t.Fatal(err)
		}
	}
	f.call("POST", "models/"+m.ID+"/probe", req, 200, &result)
	if result.Success || result.Status != 503 || result.Attempts != 0 || result.Category != "no_available_key" {
		t.Fatal(result)
	}
	detail = waitManagementLog(t, f, result.RequestID)
	if detail.Request.Final == nil || detail.Request.Final.LocalReason != "no_available_key" || detail.Request.Source != "model_test" {
		t.Fatal(detail)
	}
	if calls.Load() != 1 {
		t.Fatal("no-key dispatched", calls.Load())
	}
}
