package finalerror

import (
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestRoutingExhaustedStableCodeAndDisabledFallback(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		for _, enabled := range []bool{true, false} {
			rules := domain.DefaultErrorRules()
			rules[len(rules)-1].Enabled = enabled
			rules[len(rules)-1].Response.Message = "custom message"
			channel := []domain.ErrorRule{domain.RoutingExhaustedRule("channel_routing")}
			channel[0].Response.Message = "must not use channel message"
			r := Resolve(p, Error{Source: "local", LocalReason: "routing_exhausted", Body: "original quota $0.12"}, rules, channel, nil)
			if r.Status != 503 || strings.Contains(r.Body, "original quota") {
				t.Fatal(p, r)
			}
			if strings.Contains(r.Body, "must not use channel message") || r.Origin == "channel" {
				t.Fatal("channel overrode model exhaustion", r)
			}
			if (p == domain.Chat || p == domain.Responses) && !strings.Contains(r.Body, "model_unavailable") {
				t.Fatal(p, r)
			}
			if enabled && !strings.Contains(r.Body, "custom message") || !enabled && !strings.Contains(r.Body, "当前模型暂时不可用") {
				t.Fatal(p, r)
			}
		}
	}
}
