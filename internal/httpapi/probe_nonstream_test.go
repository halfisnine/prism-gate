package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestProbeNonstreamCompletionAndReasoning(t *testing.T) {
	cases := []struct {
		p   domain.Protocol
		raw string
	}{
		{domain.Chat, `{"choices":[{"message":{"content":"partial","reasoning_content":"thinking"},"finish_reason":"length"}]}`},
		{domain.Responses, `{"id":"resp_no_persist","status":"incomplete","output":[{"type":"reasoning","summary":[{"text":"thinking"}]},{"content":[{"type":"output_text","text":"partial"}]}]}`},
		{domain.Messages, `{"content":[{"type":"thinking","thinking":"thinking"},{"type":"text","text":"partial"}],"stop_reason":"max_tokens"}`},
		{domain.Gemini, `{"candidates":[{"content":{"parts":[{"text":"thinking","thought":true},{"text":"partial"}]},"finishReason":"MAX_TOKENS"}]}`},
	}
	for _, tc := range cases {
		t.Run(string(tc.p), func(t *testing.T) {
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.raw)
			}))
			defer ds.Close()
			f := entitySetup(t)
			ch, keys := f.toolChannel(ds.URL)
			m := f.model(ch, "incomplete-probe")
			f.publish()
			d := f.live()
			for _, kind := range []string{"channel", "model"} {
				path := "keys/" + keys[0] + "/probe"
				var input any = domain.ProbeRequest{DraftRevision: d.Revision, Protocol: tc.p, Model: "native"}
				if kind == "model" {
					path = "models/" + m.ID + "/probe"
					candidate := modelRequest(t, ch, m.PublicName)
					candidate.DraftRevision = d.Revision
					candidate.Protocols = []domain.Protocol{tc.p}
					candidate.Routes = m.Routes
					input = domain.ModelProbeRequest{ConfigSource: "editing", ExpectedActiveVersion: d.BaseVersionID, Protocol: tc.p, Candidate: &candidate}
				}
				var r domain.ProbeResult
				f.call("POST", "live/"+path, input, 200, &r)
				if r.Success || !r.ResponseValid || r.Category != "incomplete_response" || r.Text != "partial" || r.Reasoning != "thinking" || r.Stream {
					t.Fatalf("%s: %+v", kind, r)
				}
				log := waitManagementLog(t, f, r.RequestID)
				if log.Request.Reason != "incomplete_response" {
					t.Fatal(log)
				}
			}
			if f.count("response_affinities") != 0 {
				t.Fatal("management session persisted")
			}
		})
	}
}
