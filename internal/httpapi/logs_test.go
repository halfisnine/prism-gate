package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const quotaLogError = `{"error":{"code":"insufficient_user_quota","message":"Insufficient user quota, remaining quota: $0.12 <script>window.bad=1</script>"}}`

func decodedField(s domain.FailureSnapshot, name string) string {
	b, _ := base64.StdEncoding.DecodeString(s.Fields[name].Base64)
	return string(b)
}
func (f *entityFixture) waitLogs(n int) domain.LogPage {
	f.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		page, err := f.repo.Logs(context.Background(), domain.LogQuery{Limit: 100})
		if err == nil && len(page.Items) >= n {
			return page
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("log writer did not persist expected requests")
	return domain.LogPage{}
}
func (f *entityFixture) loggedCall(body string) (int, string) {
	f.t.Helper()
	r, _ := http.NewRequest("POST", f.http.URL+"/v1/chat/completions?trace=raw-query", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
	r.Header.Set("Cookie", "private-cookie=retain")
	r.Header.Set("X-Trace-Secret", "raw-auth-value")
	response, err := f.http.Client().Do(r)
	if err != nil {
		f.t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("X-Request-ID") != "" {
		f.t.Fatal("this delivery exposes request IDs in the body only")
	}
	raw, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(raw)
}
func TestLoggedChatQuotaRetrySuccessPreservesOnlyFailedAttempt(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("X-Secret", "original-response-header")
			w.WriteHeader(403)
			_, _ = io.WriteString(w, quotaLogError)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"successful-secret-never-log"}}],"usage":{"prompt_tokens":10,"completion_tokens":20}}`)
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "raw-down-a\nraw-down-b")
	f.model(ch, "logs-model")
	in := channelInput()
	in.BaseURL = down.URL + "?trace=downstream-query"
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	f.publish()
	status, body := f.loggedCall(`{"model":"logs-model","messages":[{"role":"user","content":"original-user-body"}]}`)
	if status != 200 || !strings.Contains(body, "successful-secret-never-log") {
		t.Fatal(status, body)
	}
	page := f.waitLogs(1)
	r := page.Items[0]
	if r.Result != "success" || r.Attempts != 2 || r.Version == nil || *r.Version < 2 || r.TargetName == "" || r.Usage.Input == nil || *r.Usage.Input != 10 || r.Usage.Output == nil || *r.Usage.Output != 20 || r.SnapshotID != "" {
		t.Fatal(r)
	}
	var detail domain.LogDetail
	f.call("GET", "logs/"+r.ID, nil, 200, &detail)
	if len(detail.Attempts) != 2 || detail.Attempts[0].Category != "quota_insufficient" || detail.Attempts[1].SnapshotID != "" {
		t.Fatal(detail)
	}
	var snapshot domain.FailureSnapshot
	f.call("GET", "logs/"+r.ID+"/snapshot?attempt=1", nil, 200, &snapshot)
	if decodedField(snapshot, "response_body") != quotaLogError || !strings.Contains(decodedField(snapshot, "inbound_headers"), f.server.config.Auth.UpstreamKeys[0].Value) || !strings.Contains(decodedField(snapshot, "outbound_headers"), "raw-down-a") || !strings.Contains(decodedField(snapshot, "inbound_url"), "trace=raw-query") || !strings.Contains(decodedField(snapshot, "outbound_url"), "trace=downstream-query") || !strings.Contains(decodedField(snapshot, "outbound_body"), r.TargetName) {
		t.Fatal(snapshot)
	}
	f.call("GET", "logs/"+r.ID+"/snapshot?attempt=2", nil, 404, nil)
	raw := f.call("GET", "logs?limit=1", nil, 200, nil)
	if strings.Contains(raw, "original-user-body") || strings.Contains(raw, "raw-down-a") || strings.Contains(raw, "<script>") {
		t.Fatal("list contains snapshot payload", raw)
	}
	var overview domain.LogOverview
	f.call("GET", "overview", nil, 200, &overview)
	if overview.Totals.Requests != 1 || overview.Totals.Success != 1 || overview.Totals.Attempts != 2 || overview.Totals.AttemptFailed != 1 || overview.Totals.Switched != 1 || overview.Totals.KnownUsage != 1 || len(overview.Minutes) != 24 {
		t.Fatal(overview)
	}
	if len(overview.Channels) != 1 || overview.Channels[0].Keys != 2 || overview.Channels[0].Available != 1 {
		t.Fatal(overview.Channels)
	}
	var weekly domain.LogOverview
	f.call("GET", "overview?range=7d", nil, 200, &weekly)
	if weekly.Totals.Requests != overview.Totals.Requests || len(weekly.Minutes) != 28 || weekly.WindowSeconds != 21600 {
		t.Fatal(weekly)
	}
	f.call("GET", "overview?range=30d", nil, 400, nil)

	var audits domain.AuditPage
	f.call("GET", "audits", nil, 200, &audits)
	found := false
	for _, a := range audits.Items {
		if a.Action == domain.AuditDisable && a.EntityID == keys.Items[0].KeyID {
			found = true
		}
	}
	if !found {
		t.Fatal("quota audit missing")
	}
	// Both failed and successful Key filters refer to the same request, not just the final Key.
	for _, key := range keys.Items {
		var filtered domain.LogPage
		f.call("GET", "logs?key_id="+key.KeyID, nil, 200, &filtered)
		if len(filtered.Items) != 1 {
			t.Fatal(filtered)
		}
	}
	for _, query := range []string{"model=logs-model", "protocol=openai_chat", "channel_id=" + ch, "result=switched"} {
		var filtered domain.LogPage
		f.call("GET", "logs?"+query, nil, 200, &filtered)
		if len(filtered.Items) != 1 {
			t.Fatal(query, filtered)
		}
	}
}
func TestLoggedFinalResponseIsHistoricalAndQueriesAreBounded(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"error":{"message":"raw $0.12 auth fault","code":"invalid_api_key"}}`)
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.channel()
	f.importKey(ch, "single", "final-raw-secret")
	f.model(ch, "history-model")
	in := channelInput()
	in.BaseURL = down.URL
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	f.publish()
	status, returned := f.loggedCall(`{"model":"history-model"}`)
	if status != 503 {
		t.Fatal(status, returned)
	}
	first := f.waitLogs(1).Items[0]
	var returnedError struct {
		RequestID string                   `json:"request_id"`
		Error     struct{ Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(returned), &returnedError); err != nil || returnedError.RequestID != first.ID || !strings.HasSuffix(returnedError.Error.Message, "（请求编号："+first.ID+"）") {
		t.Fatal("client error cannot locate its log", returned)
	}
	var filtered domain.LogPage
	f.call("GET", "logs?id="+returnedError.RequestID, nil, 200, &filtered)
	if len(filtered.Items) != 1 || filtered.Items[0].ID != first.ID {
		t.Fatal("request ID lookup failed", filtered)
	}
	var snap domain.FailureSnapshot
	f.call("GET", "logs/"+first.ID+"/snapshot?attempt=final", nil, 200, &snap)
	if decodedField(snap, "upstream_response") != returned || first.Final == nil || first.Final.RuleID != "downstream_auth" {
		t.Fatal(first, snap)
	}
	before, _ := json.Marshal(snap)
	d := f.draft()
	d.Config.Settings.ErrorRules[1].Response.Message = "new error message"
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: d.Revision, Settings: d.Config.Settings}, 200, nil)
	f.publish()
	f.call("GET", "logs/"+first.ID+"/snapshot?attempt=final", nil, 200, &snap)
	after, _ := json.Marshal(snap)
	if string(before) != string(after) {
		t.Fatal("history recomputed")
	}
	// Pure preview using current draft never rewrites the stored record or Key state.
	state, _ := f.repo.ReadState(context.Background(), first.KeyID)
	f.call("POST", "error-rules/preview", map[string]any{"protocol": "openai_chat", "global_rules": d.Config.Settings.ErrorRules, "channel_rules": []any{}, "error": map[string]any{"source": first.Final.Source, "category": first.Final.Category, "status": first.Final.Status, "code": first.Final.Code, "body": decodedField(snap, "raw_error")}}, 200, nil)
	nextState, _ := f.repo.ReadState(context.Background(), first.KeyID)
	if nextState != state {
		t.Fatal("preview changed state")
	}
	_, _ = f.loggedCall(`{"model":"history-model"}`)
	f.waitLogs(2)
	var p domain.LogPage
	f.call("GET", "logs?limit=1", nil, 200, &p)
	if len(p.Items) != 1 || p.NextCursor == nil {
		t.Fatal(p)
	}
	f.call("GET", "logs?limit=1&before="+*p.NextCursor, nil, 200, &p)
	if len(p.Items) != 1 || p.Items[0].ID != first.ID || p.NextCursor != nil {
		t.Fatal(p)
	}
	for _, query := range []string{"limit=101", "before=-1", "protocol=invalid", "result=invalid", "from=bad", "from=2020-01-01T00:00:00Z"} {
		f.call("GET", "logs?"+query, nil, 400, nil)
	}
	var slow domain.LogPage
	f.call("GET", "logs?result=slow&model=history-model", nil, 200, &slow)
	for _, request := range slow.Items {
		if request.DurationMS <= 3000 {
			t.Fatal("slow filter returned a fast request", request)
		}
	}
	f.call("GET", "logs/"+first.ID+"?limit=1", nil, 200, nil)
	f.call("GET", "logs/"+first.ID+"/snapshot?attempt=0", nil, 400, nil)
	// Snapshot routes require the same administrator boundary as other management routes.
	response, err := http.Get(f.http.URL + "/api/admin/logs/" + first.ID + "/snapshot?attempt=final")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 401 {
		t.Fatal(response.StatusCode)
	}
}
func TestLogDiskWriteFailureDoesNotBlockInferenceOrStateAudit(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer disk-a" {
			w.WriteHeader(403)
			_, _ = io.WriteString(w, quotaLogError)
		} else {
			_, _ = io.WriteString(w, `{"choices":[]}`)
		}
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "lines", "disk-a\ndisk-b")
	f.model(ch, "disk-model")
	in := channelInput()
	in.BaseURL = down.URL
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	f.publish()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, "logs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TRIGGER log_disk_full BEFORE INSERT ON attempts BEGIN SELECT RAISE(ABORT,'database or disk is full'); END"); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	status, _ := f.loggedCall(`{"model":"disk-model"}`)
	if status != 200 || time.Since(started) > time.Second {
		t.Fatal("logging blocked inference", status)
	}
	deadline := time.Now().Add(3 * time.Second)
	for f.server.logs.Health().StorageFailures == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if f.server.logs.Health().StorageFailures == 0 {
		t.Fatal("gap not reported")
	}
	state, _ := f.repo.ReadState(context.Background(), keys.Items[0].KeyID)
	if state.Enabled {
		t.Fatal("state lost with log batch")
	}
	var count int
	if err = f.db.QueryRow("SELECT COUNT(*) FROM operation_audits WHERE json_extract(event_json,'$.action')=?", string(domain.AuditDisable)).Scan(&count); err != nil || count < 1 {
		t.Fatal(count, err)
	}
	if _, err = db.Exec("DROP TRIGGER log_disk_full"); err != nil {
		t.Fatal(err)
	}
	_, _ = f.loggedCall(`{"model":"disk-model"}`)
	f.waitLogs(1)
	var overview domain.LogOverview
	f.call("GET", "overview", nil, 200, &overview)
	if overview.Health.DroppedMetadata < 3 || overview.Health.StorageFailures < 1 {
		t.Fatal(fmt.Sprint(overview.Health))
	}
}

func TestLoggedBinaryErrorAndLargeRequestFieldLengths(t *testing.T) {
	rawError := []byte{'a', 0xff, 'z'}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Large-Response", strings.Repeat("h", 12<<10))
		w.WriteHeader(500)
		_, _ = w.Write(rawError)
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.channel()
	f.importKey(ch, "single", "binary-secret")
	f.model(ch, "binary-model")
	in := channelInput()
	in.BaseURL = down.URL
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	f.publish()
	input := `{"model":"binary-model","private":"` + strings.Repeat("x", 100<<10) + `"}`
	status, _ := f.loggedCall(input)
	if status != 500 {
		t.Fatal(status)
	}
	page := f.waitLogs(1)
	id := page.Items[0].ID
	var snap domain.FailureSnapshot
	f.call("GET", "logs/"+id+"/snapshot?attempt=final", nil, 200, &snap)
	field := snap.Fields["raw_error"]
	decoded, _ := base64.StdEncoding.DecodeString(field.Base64)
	if !bytes.Equal(decoded, rawError) || field.Truncated || field.UTF8 || field.JSON || field.OriginalBytes != 3 {
		t.Fatal(field)
	}
	field = snap.Fields["inbound_body"]
	if field.OriginalBytes != int64(len(input)) || field.CapturedBytes != 32<<10 || !field.Truncated {
		t.Fatal(field)
	}
	field = snap.Fields["response_headers"]
	if field.OriginalBytes < 12<<10 || field.CapturedBytes != 8<<10 || !field.Truncated {
		t.Fatal(field)
	}
	files, err := os.ReadDir(filepath.Join(f.dir, "tmp"))
	if err != nil || len(files) != 0 {
		t.Fatal("request spools retained", files, err)
	}
}
