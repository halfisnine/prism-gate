package httpapi

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func (f *entityFixture) publishedNative(base string) string {
	f.t.Helper()
	ch := f.channel()
	f.importKey(ch, "lines", "native-a\nnative-b")
	f.model(ch, "native-public")
	in := channelInput()
	in.BaseURL = base
	in.Protocols = []domain.Protocol{domain.Chat, domain.Messages, domain.Gemini}
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
	d := f.draft()
	m := d.Config.Models[0]
	f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: m.PublicName, ChannelID: ch, Protocols: in.Protocols, RoutingStrategy: m.RoutingStrategy, Routes: m.Routes}}, 200, nil)
	f.publish()
	return ch
}
func TestNativeAuthenticationFormsAndUnsupportedHelpers(t *testing.T) {
	var calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		key := r.Header.Get("X-Api-Key")
		if strings.Contains(r.URL.Path, "/v1beta/") {
			key = r.Header.Get("X-Goog-Api-Key")
		}
		if !strings.HasPrefix(key, "native-") || r.Header.Get("Authorization") != "" || r.URL.Query().Get("key") != "" {
			t.Error("authentication not replaced", r.Header, r.URL.String())
		}
		_, _ = io.WriteString(w, `{"content":[],"candidates":[]}`)
	}))
	defer down.Close()
	f := entitySetup(t)
	f.publishedNative(down.URL)
	token := f.server.config.Auth.UpstreamKeys[0].Value
	for _, form := range []string{"Authorization", "X-Api-Key", "X-Goog-Api-Key", "query"} {
		for _, protocol := range []string{"messages", "gemini"} {
			path := "/v1/messages"
			body := `{"model":"native-public"}`
			if protocol == "gemini" {
				path = "/v1beta/models/native-public:generateContent"
				body = `{}`
			}
			if form == "query" {
				path += "?key=" + token
			}
			r, _ := http.NewRequest("POST", f.http.URL+path, strings.NewReader(body))
			if form != "query" {
				value := token
				if form == "Authorization" {
					value = "Bearer " + token
				}
				r.Header.Set(form, value)
			}
			response, err := f.http.Client().Do(r)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != 200 {
				t.Fatal(response.StatusCode, string(raw))
			}
		}
	}
	before := calls.Load()
	for _, path := range []string{"/v1/messages/count_tokens", "/v1beta/models/native-public:countTokens", "/v1/files", "/v1/files/remote", "/v1/batches", "/v1beta/models/native-public:unknown"} {
		r, _ := http.NewRequest("POST", f.http.URL+path, strings.NewReader(`{}`))
		r.Header.Set("X-Api-Key", token)
		response, err := f.http.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 501 {
			t.Fatal(path, response.StatusCode, string(raw))
		}
		if strings.HasPrefix(path, "/v1/messages") && !strings.Contains(string(raw), `"type":"error"`) {
			t.Fatal(string(raw))
		}
		if strings.HasPrefix(path, "/v1beta") && !strings.Contains(string(raw), `"status":"UNIMPLEMENTED"`) {
			t.Fatal(string(raw))
		}
	}
	if before != 8 || calls.Load() != before {
		t.Fatal("helper unexpectedly called downstream", calls.Load())
	}
}
func TestActualSSEMidstreamFailureLogsBoundedPrefixAndCommittedFlag(t *testing.T) {
	var calls atomic.Int32
	start := "data: {\"choices\":[],\"private\":\"" + strings.Repeat("a", 20<<10) + "\"}\n\n"
	rawError := `{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}`
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 5; i++ {
			_, _ = io.WriteString(w, start)
			w.(http.Flusher).Flush()
		}
		raw := []byte("data: " + rawError + "\n\n")
		for i := 0; i < len(raw); i += 3 {
			end := i + 3
			if end > len(raw) {
				end = len(raw)
			}
			_, _ = w.Write(raw[i:end])
			w.(http.Flusher).Flush()
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer down.Close()
	f := entitySetup(t)
	f.publishedNative(down.URL)
	status, raw := f.loggedCall(`{"model":"native-public","stream":true}`)
	if status != 200 || strings.Contains(raw, "[DONE]") || !strings.Contains(raw, "quota_exhausted") || calls.Load() != 1 {
		t.Fatal(status, raw, calls.Load())
	}
	record := f.waitLogs(1).Items[0]
	if !record.ResponseCommitted || record.Result != "error" || record.Final == nil || record.Final.RuleID != "builtin_quota" || record.Final.ResponseStatus != 200 {
		t.Fatal(record)
	}
	var detail domain.LogDetail
	f.call("GET", "logs/"+record.ID, nil, 200, &detail)
	if len(detail.Attempts) != 1 || !detail.Attempts[0].ResponseCommitted {
		t.Fatal(detail)
	}
	var snapshot domain.FailureSnapshot
	f.call("GET", "logs/"+record.ID+"/snapshot?attempt=1", nil, 200, &snapshot)
	fragment := snapshot.Fields["response_body"]
	if fragment.CapturedBytes != 32<<10 || !fragment.Truncated || fragment.OriginalBytes < 100<<10 || snapshot.PayloadBytes > 160<<10 {
		t.Fatal(fragment, snapshot.PayloadBytes)
	}
	f.call("GET", "logs/"+record.ID+"/snapshot?attempt=final", nil, 200, &snapshot)
	if decodedField(snapshot, "raw_error") != rawError || !strings.Contains(decodedField(snapshot, "upstream_response"), "quota_exhausted") || strings.Contains(decodedField(snapshot, "upstream_response"), "[DONE]") {
		t.Fatal(snapshot)
	}
}
func TestActualSSESuccessAndDisconnectPersistWithoutCompleteSuccessBody(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "disconnect"}[disconnect], func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"choices\":[],\"private\":\"success-secret\"}\n\n")
				w.(http.Flusher).Flush()
				if disconnect {
					<-r.Context().Done()
					return
				}
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			defer down.Close()
			f := entitySetup(t)
			f.publishedNative(down.URL)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r, _ := http.NewRequestWithContext(ctx, "POST", f.http.URL+"/v1/chat/completions", strings.NewReader(`{"model":"native-public","stream":true}`))
			r.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
			res, err := f.http.Client().Do(r)
			if err != nil {
				t.Fatal(err)
			}
			if disconnect {
				var b [1]byte
				_, _ = res.Body.Read(b[:])
				cancel()
			}
			_, _ = io.ReadAll(res.Body)
			res.Body.Close()
			record := f.waitLogs(1).Items[0]
			want := "success"
			if disconnect {
				want = "canceled"
			}
			if record.Result != want || !record.ResponseCommitted {
				t.Fatal(record)
			}
			if !disconnect {
				f.call("GET", "logs/"+record.ID+"/snapshot?attempt=1", nil, 404, nil)
				f.call("GET", "logs/"+record.ID+"/snapshot?attempt=final", nil, 404, nil)
			} else {
				var s domain.FailureSnapshot
				f.call("GET", "logs/"+record.ID+"/snapshot?attempt=1", nil, 200, &s)
				b, _ := base64.StdEncoding.DecodeString(s.Fields["response_body"].Base64)
				if !strings.Contains(string(b), "success-secret") {
					t.Fatal(s)
				}
			}
			deadline := time.Now().Add(time.Second)
			for {
				running, _, parse, disk := f.server.engine.Usage()
				if running == 0 && parse == 0 && disk == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("resource leak")
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

func TestActualSSEIdleTimeoutIsLoggedAsTimeout(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer down.Close()
	f := entitySetup(t)
	ch := f.publishedNative(down.URL)
	d := f.draft()
	in := channelInput()
	in.BaseURL = down.URL
	in.Protocols = []domain.Protocol{domain.Chat, domain.Messages, domain.Gemini}
	one := 1
	in.Timeouts.Idle = &one
	f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, nil)
	f.publish()
	status, raw := f.loggedCall(`{"model":"native-public","stream":true}`)
	if status != 200 || strings.Contains(raw, "[DONE]") {
		t.Fatal(status, raw)
	}
	record := f.waitLogs(1).Items[0]
	if record.Result != "timeout" || record.Reason != "stream_idle_timeout" || record.Final == nil {
		t.Fatal(record)
	}
	var overview domain.LogOverview
	f.call("GET", "overview", nil, 200, &overview)
	if overview.Totals.TimedOut != 1 || overview.Totals.Failed != 1 {
		t.Fatal(overview)
	}
}
