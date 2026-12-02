package adapter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestProbeNativeStreamsFragmentationAndCompletion(t *testing.T) {
	cases := []struct {
		p   domain.Protocol
		raw string
	}{
		{domain.Chat, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"思考\",\"content\":\"你好\"}}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":0,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"},
		{domain.Messages, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":0}}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"你好\",\"thinking\":\"思考\"}}\n\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":2}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{domain.Responses, "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"思考\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"你好\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":0,\"output_tokens\":2}}}\n\n"},
		{domain.Gemini, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"thought\":true,\"text\":\"思考\"},{\"text\":\"你好\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":0,\"candidatesTokenCount\":2}}\n\n"},
	}
	for _, tc := range cases {
		for _, newline := range []string{"\n", "\r\n", "\r"} {
			t.Run(string(tc.p)+newline, func(t *testing.T) {
				var text, reasoning strings.Builder
				s := NewProbeStream(tc.p, func(d domain.ProbeDelta) error {
					text.WriteString(d.Text)
					reasoning.WriteString(d.Reasoning)
					return nil
				})
				for _, b := range []byte(strings.ReplaceAll(tc.raw, "\n", newline)) {
					if _, err := s.Write([]byte{b}); err != nil {
						t.Fatal(err)
					}
				}
				r := s.Result(200)
				if !r.Success || r.Text != "你好" || r.Reasoning != "思考" || text.String() != r.Text || reasoning.String() != r.Reasoning || r.FirstContentMS == nil || r.Usage.Input == nil || *r.Usage.Input != 0 || r.Usage.Output == nil || *r.Usage.Output != 2 {
					t.Fatalf("%+v", r)
				}
			})
		}
	}
}

func TestProbeStreamFailureAndBoundaries(t *testing.T) {
	for _, raw := range []string{"data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n", "data: {\"error\":{\"message\":\"failed\"}}\n\ndata: [DONE]\n\n", "data: not-json\n\ndata: [DONE]\n\n", "data: [DONE]"} {
		s := NewProbeStream(domain.Chat, nil)
		_, _ = s.Write([]byte(raw))
		r := s.Result(200)
		if r.Success || r.Usage.Input != nil || r.Warning == "" {
			t.Fatal(r)
		}
	}
	s := NewProbeStream(domain.Chat, nil)
	_, err := s.Write([]byte("data: " + strings.Repeat("x", 128<<10)))
	if err == nil {
		t.Fatal("unbounded event")
	}
	s = NewProbeStream(domain.Chat, nil)
	_, _ = s.Write([]byte(strings.Repeat(": heartbeat\n\n", 3000) + "data: [DONE]\n\n"))
	r := s.Result(200)
	if !r.Success || !r.Truncated || len(r.ResponseBody) != 32<<10 {
		t.Fatal("display truncation changed completion", r)
	}
}

func TestProbeConversationBodyAndLimits(t *testing.T) {
	messages := []domain.ProbeMessage{{Role: "user", Content: "first"}, {Role: "assistant", Content: "answer"}, {Role: "user", Content: "follow-up"}}
	for _, p := range []domain.Protocol{domain.Chat, domain.Messages, domain.Responses, domain.Gemini} {
		raw, err := ConversationBody(p, "model", messages, 32, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "follow-up") || !strings.Contains(string(raw), "answer") {
			t.Fatal(string(raw))
		}
		var v map[string]any
		_ = json.Unmarshal(raw, &v)
		if p == domain.Responses && (v["store"] != false || v["previous_response_id"] != nil) {
			t.Fatal(v)
		}
		if p == domain.Gemini && !strings.Contains(string(raw), `"role":"model"`) {
			t.Fatal(v)
		}
	}
	for _, bad := range [][]domain.ProbeMessage{{{Role: "system", Content: "x"}}, messages[:2], {{Role: "user", Content: strings.Repeat("x", 4097)}}, append(append([]domain.ProbeMessage{}, messages...), messages...)} {
		if _, _, err := ConversationInput("", 32, bad); err == nil {
			t.Fatal("accepted invalid conversation")
		}
	}
}
