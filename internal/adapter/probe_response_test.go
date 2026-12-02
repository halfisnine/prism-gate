package adapter

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func TestManagementResponseDescriptions(t *testing.T) {
	cases := []struct {
		name    string
		p       domain.Protocol
		raw     string
		valid   bool
		text    string
		warning string
	}{
		{"chat", domain.Chat, `{"choices":[{"message":{"content":"OK"},"finish_reason":"length"}],"usage":{"prompt_tokens":0,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":0}}}`, true, "OK", "达到上限"},
		{"empty", domain.Chat, `{"choices":[]}`, true, "", "没有可展示"},
		{"refusal", domain.Chat, `{"choices":[{"message":{"refusal":"blocked"}}]}`, true, "", "blocked"},
		{"responses", domain.Responses, `{"status":"incomplete","output":[{"content":[{"type":"output_text","text":"OK"}]}]}`, true, "OK", "incomplete"},
		{"messages", domain.Messages, `{"content":[{"type":"text","text":"OK"}],"stop_reason":"max_tokens"}`, true, "OK", "达到上限"},
		{"gemini", domain.Gemini, `{"candidates":[{"content":{"parts":[{"text":"private thought","thought":true},{"text":"OK"}]},"finishReason":"MAX_TOKENS"}]}`, true, "OK", "MAX_TOKENS"},
		{"html", domain.Chat, `<html>OK</html>`, false, "", "JSON"},
		{"unrelated", domain.Chat, `{"ok":true}`, false, "", "不符合"},
		{"error200", domain.Chat, `{"choices":[],"error":{"message":"failed"}}`, false, "", "不符合"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := DescribeProbe(c.p, 200, []byte(c.raw), false)
			incomplete := c.name == "chat" || c.name == "responses" || c.name == "messages" || c.name == "gemini"
			if r.ResponseValid != c.valid || r.Success != (c.valid && !incomplete) || r.Text != c.text || !strings.Contains(r.Warning, c.warning) {
				t.Fatal(r)
			}
			if c.name == "chat" {
				if r.Usage.Input == nil || *r.Usage.Input != 0 || r.Usage.Output == nil || *r.Usage.Output != 7 || r.Usage.CacheRead == nil || *r.Usage.CacheRead != 0 {
					t.Fatal(r.Usage)
				}
			} else if r.Usage.Input != nil || r.Usage.Output != nil {
				t.Fatal("invented usage", r.Usage)
			}
		})
	}
	r := DescribeProbe(domain.Chat, 200, []byte(`{"choices":[]}`), true)
	if r.Success || !r.Truncated || !strings.Contains(r.Warning, "截断") {
		t.Fatal(r)
	}
}
func TestManagementInputBounds(t *testing.T) {
	for _, c := range []struct {
		s string
		n int
	}{{" ", 64}, {strings.Repeat("中", 1366), 64}, {"x", 15}, {"x", 513}} {
		if _, _, err := TestInput(c.s, c.n); err == nil {
			t.Fatal("accepted invalid", c.n)
		}
	}
	prompt, n, err := TestInput("", 0)
	if err != nil || prompt != "Reply OK." || n != 64 {
		t.Fatal(prompt, n, err)
	}
}
