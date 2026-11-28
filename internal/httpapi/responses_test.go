package httpapi

import (
	"context"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestActualResponsesAssociationsLogsAndSuccessPrivacy(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var calls atomic.Int32
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				id := fmt.Sprintf("resp_http_%d", n)
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":%q,\"output\":[\"private-success-body\"]}}\n\n", id)
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				fmt.Fprintf(w, `{"id":%q,"output":["private-success-body"]}`, id)
			}))
			defer down.Close()
			f := entitySetup(t)
			ch := f.publishedNative(down.URL)
			d := f.draft()
			m := d.Config.Models[0]
			in := channelInput()
			in.BaseURL = down.URL
			in.Protocols = []domain.Protocol{domain.Chat, domain.Messages, domain.Gemini, domain.Responses}
			f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: in}, 200, nil)
			f.call("PATCH", "models/"+m.ID, domain.ModelWrite{DraftRevision: f.draft().Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: m.PublicName, ChannelID: ch, Protocols: in.Protocols, RoutingStrategy: m.RoutingStrategy, Routes: m.Routes}}, 200, nil)
			f.publish()
			invoke := func(previous string) (int, string) {
				body := fmt.Sprintf(`{"model":"native-public","stream":%t,"previous_response_id":%q}`, stream, previous)
				r, _ := http.NewRequest("POST", f.http.URL+"/v1/responses", strings.NewReader(body))
				r.Header.Set("Authorization", "Bearer "+f.server.config.Auth.UpstreamKeys[0].Value)
				res, err := f.http.Client().Do(r)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				raw, _ := io.ReadAll(res.Body)
				return res.StatusCode, string(raw)
			}
			status, raw := invoke("")
			if status != 200 || !strings.Contains(raw, "private-success-body") {
				t.Fatal(status, raw)
			}
			a, err := f.repo.ResponseAffinity(context.Background(), domain.Responses, "upstream-a", domain.ResponseHash("resp_http_1"), time.Now())
			if err != nil || a.KeyID == "" {
				t.Fatal(a, err)
			}
			page := f.waitLogs(1)
			log := page.Items[0]
			if log.Protocol != domain.Responses || log.SnapshotID != "" || log.Result != "success" || log.Stream != stream {
				t.Fatal(log)
			}
			f.call("GET", "logs/"+log.ID+"/snapshot?attempt=1", nil, 404, nil)
			// A real admin publication changes the account identity. No downstream replay.
			headers := map[string]string{"OpenAI-Project": "new-account"}
			in.HeaderSet = &headers
			f.call("PATCH", "channels/"+ch, domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, nil)
			f.publish()
			status, raw = invoke("resp_http_1")
			if status != 409 || !strings.Contains(raw, "conversation_route_changed") || calls.Load() != 1 {
				t.Fatal(status, raw)
			}
			page = f.waitLogs(2)
			log = page.Items[0]
			if log.Attempts != 0 || log.SnapshotID == "" || log.Status != 409 {
				t.Fatal(log)
			}
			var snap domain.FailureSnapshot
			f.call("GET", "logs/"+log.ID+"/snapshot?attempt=final", nil, 200, &snap)
			if !strings.Contains(decodedField(snap, "inbound_body"), "resp_http_1") || !strings.Contains(decodedField(snap, "inbound_headers"), f.server.config.Auth.UpstreamKeys[0].Value) {
				t.Fatal(snap)
			}
		})
	}
}
