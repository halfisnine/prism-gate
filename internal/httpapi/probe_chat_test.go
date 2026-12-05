package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func probeFrames(p domain.Protocol) (string, string) {
	switch p {
	case domain.Responses:
		return "data: {\"type\":\"response.output_text.delta\",\"delta\":\"第一段\"}\n\n", "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_chat_test\",\"usage\":{\"input_tokens\":7,\"output_tokens\":2}}}\n\n"
	case domain.Messages:
		return "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"第一段\"}}\n\n", "data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":2}}\n\ndata: {\"type\":\"message_stop\"}\n\n"
	case domain.Gemini:
		return "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"第一段\"}]}}]}\n\n", "data: {\"candidates\":[{\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":7,\"candidatesTokenCount\":2}}\n\n"
	default:
		return "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"第一段\"}}]}\n\n", "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"
	}
}

func probePost(t *testing.T, f *entityFixture, path string, input any, ctx context.Context) *http.Response {
	t.Helper()
	raw, _ := json.Marshal(input)
	req, _ := http.NewRequestWithContext(ctx, "POST", f.http.URL+"/api/admin/live/"+path, strings.NewReader(string(raw)))
	req.Header.Set("Authorization", "Bearer "+f.admin)
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func streamResult(t *testing.T, scanner *bufio.Scanner) domain.ProbeResult {
	t.Helper()
	for scanner.Scan() {
		if scanner.Text() != "event: result" {
			continue
		}
		if !scanner.Scan() {
			t.Fatal("result without data")
		}
		var result domain.ProbeResult
		if err := json.Unmarshal([]byte(strings.TrimPrefix(scanner.Text(), "data: ")), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	t.Fatal("missing final result", scanner.Err())
	return domain.ProbeResult{}
}

func firstProbeDelta(t *testing.T, scanner *bufio.Scanner) string {
	t.Helper()
	var id string
	for scanner.Scan() {
		if scanner.Text() == "event: begin" {
			if !scanner.Scan() {
				t.Fatal("begin without data")
			}
			var event struct {
				RequestID string `json:"request_id"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(scanner.Text(), "data: ")), &event); err != nil {
				t.Fatal(err)
			}
			id = event.RequestID
		}
		if scanner.Text() == "event: delta" {
			if !scanner.Scan() || !strings.Contains(scanner.Text(), "第一段") {
				t.Fatal("no text delta")
			}
			if id == "" {
				t.Fatal("no early request ID")
			}
			return id
		}
	}
	t.Fatal("no incremental delta", scanner.Err())
	return ""
}

func TestProbeChatFourProtocolsCurrentAndEditing(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		t.Run(string(p), func(t *testing.T) {
			var gate chan struct{}
			var calls atomic.Int32
			first, last := probeFrames(p)
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("User-Agent"); got != "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0" {
					t.Errorf("unexpected downstream User-Agent: %q", got)
				}
				calls.Add(1)
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "follow-up") || !strings.Contains(string(body), "previous answer") {
					t.Error("history missing", string(body))
				}
				if p == domain.Gemini {
					if !strings.HasSuffix(r.URL.Path, ":streamGenerateContent") || r.URL.Query().Get("alt") != "sse" {
						t.Error(r.URL)
					}
				} else if !strings.Contains(string(body), `"stream":true`) {
					t.Error("not native stream", string(body))
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, first)
				w.(http.Flusher).Flush()
				select {
				case <-gate:
					_, _ = io.WriteString(w, last)
				case <-r.Context().Done():
				}
			}))
			defer ds.Close()
			f := entitySetup(t)
			ch, keys := f.toolChannel(ds.URL)
			m := f.model(ch, "probe-chat")
			_, err := f.repo.MutateDraft(context.Background(), f.draft().Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
				c.Models[0].Protocols = []domain.Protocol{p}
				return []domain.AuditEvent{{Action: domain.AuditModel, EntityID: m.ID}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			f.publish()
			before := f.live()
			state, _ := f.repo.ReadState(context.Background(), keys[0])
			messages := []domain.ProbeMessage{{Role: "user", Content: "previous question"}, {Role: "assistant", Content: "previous answer"}, {Role: "user", Content: "follow-up"}}
			for _, kind := range []string{"channel", "model"} {
				for _, editing := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/editing=%v", kind, editing), func(t *testing.T) {
						gate = make(chan struct{})
						var release sync.Once
						defer release.Do(func() { close(gate) })
						path := "keys/" + keys[0] + "/probe"
						var input any = domain.ProbeRequest{DraftRevision: before.Revision, Protocol: p, Model: "native-chat", Stream: true, Messages: messages}
						if kind == "model" {
							path = "models/" + m.ID + "/probe"
							in := domain.ModelProbeRequest{ExpectedActiveVersion: before.BaseVersionID, Protocol: p, Stream: true, Messages: messages}
							if editing {
								candidate := modelRequest(t, ch, m.PublicName)
								candidate.DraftRevision = before.Revision
								candidate.Protocols = []domain.Protocol{p}
								candidate.Routes = m.Routes
								in.ConfigSource, in.Candidate = "editing", &candidate
							}
							input = in
						} else if editing {
							in := input.(domain.ProbeRequest)
							candidate := domain.ChannelWrite{DraftRevision: before.Revision, ChannelInput: channelInput()}
							candidate.BaseURL = ds.URL
							candidate.Protocols = []domain.Protocol{p}
							in.Candidate = &candidate
							input = in
						}
						response := probePost(t, f, path, input, context.Background())
						defer response.Body.Close()
						if response.StatusCode != 200 || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
							raw, _ := io.ReadAll(response.Body)
							t.Fatal(response.StatusCode, string(raw))
						}
						scanner := bufio.NewScanner(response.Body)
						id := firstProbeDelta(t, scanner)
						release.Do(func() { close(gate) })
						result := streamResult(t, scanner)
						if result.RequestID != id || !result.Success || !result.Stream || result.Text != "第一段" || result.FirstContentMS == nil || result.Usage.Output == nil || *result.Usage.Output != 2 || result.Attempts != 1 {
							t.Fatalf("%+v", result)
						}
						log := waitManagementLog(t, f, result.RequestID)
						if !log.Request.Stream || log.Request.Source != kind+"_test" || len(log.Attempts) != 1 {
							t.Fatal(log)
						}
						if editing && result.TestConfigSource != "editing" {
							t.Fatal(result.TestConfigSource)
						}
					})
				}
			}
			after, _ := f.repo.ReadState(context.Background(), keys[0])
			if after != state || f.live().Revision != before.Revision || f.count("response_affinities") != 0 || calls.Load() != 4 {
				t.Fatal("test changed state/session", after, state, calls.Load())
			}
			var overview domain.LogOverview
			f.call("GET", "live/overview", nil, 200, &overview)
			if overview.Totals.Requests != 0 {
				t.Fatal("test counted as business")
			}
		})
	}
}

func TestProbeChatCancellationAndMissingTerminal(t *testing.T) {
	for _, kind := range []string{"channel", "model"} {
		for _, cancelRequest := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/cancel=%v", kind, cancelRequest), func(t *testing.T) {
				ended := make(chan struct{})
				var calls atomic.Int32
				ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					first, _ := probeFrames(domain.Chat)
					_, _ = io.WriteString(w, first)
					w.(http.Flusher).Flush()
					if cancelRequest {
						<-r.Context().Done()
					}
					close(ended)
				}))
				defer ds.Close()
				f := entitySetup(t)
				ch, keys := f.toolChannel(ds.URL)
				m := f.model(ch, "cancel-model")
				f.publish()
				d := f.live()
				path := "keys/" + keys[0] + "/probe"
				var input any = domain.ProbeRequest{DraftRevision: d.Revision, Protocol: domain.Chat, Model: "native", Stream: true}
				if kind == "model" {
					path = "models/" + m.ID + "/probe"
					input = domain.ModelProbeRequest{ExpectedActiveVersion: d.BaseVersionID, Protocol: domain.Chat, Stream: true}
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				response := probePost(t, f, path, input, ctx)
				defer response.Body.Close()
				scanner := bufio.NewScanner(response.Body)
				id := firstProbeDelta(t, scanner)
				if cancelRequest {
					cancel()
					response.Body.Close()
				} else {
					r := streamResult(t, scanner)
					if r.Success || r.Text != "第一段" {
						t.Fatal("incomplete accepted", r)
					}
				}
				select {
				case <-ended:
				case <-time.After(time.Second):
					t.Fatal("provider did not cancel")
				}
				deadline := time.Now().Add(2 * time.Second)
				for time.Now().Before(deadline) {
					var page domain.LogPage
					f.call("GET", "live/logs?source="+kind+"_test", nil, 200, &page)
					if len(page.Items) > 0 {
						if page.Items[0].ID != id || page.Items[0].Reason == "" || !page.Items[0].Stream {
							t.Fatal(page.Items[0])
						}
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
				t.Fatal("no canceled/failure log", calls.Load())
			})
		}
	}
}
