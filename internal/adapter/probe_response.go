package adapter

import (
	"encoding/json"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
)

// TestInput bounds paid management calls independently from client requests.
func TestInput(prompt string, maximum int) (string, int, error) {
	if prompt == "" {
		prompt = "Reply OK."
	}
	if maximum == 0 {
		maximum = 64
	}
	if strings.TrimSpace(prompt) == "" || len(prompt) > 4096 || maximum < 16 || maximum > 512 {
		return "", 0, domain.Invalid("test_input", "invalid")
	}
	return prompt, maximum, nil
}
func TestBody(p domain.Protocol, model, prompt string, maximum int) ([]byte, error) {
	var value any
	switch p {
	case domain.Chat, domain.Messages:
		value = map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": prompt}}, "max_tokens": maximum, "stream": false}
	case domain.Responses:
		value = map[string]any{"model": model, "input": prompt, "max_output_tokens": maximum, "store": false, "stream": false}
	case domain.Gemini:
		value = map[string]any{"contents": []any{map[string]any{"parts": []any{map[string]string{"text": prompt}}}}, "generationConfig": map[string]int{"maxOutputTokens": maximum}}
	default:
		return nil, ErrUnsupported
	}
	return json.Marshal(value)
}

// DescribeProbe validates protocol shape without guessing missing token counts.
// Empty/refused/length-limited answers are visible warnings, not retry triggers.
func DescribeProbe(p domain.Protocol, status int, raw []byte, truncated bool) domain.ProbeResult {
	out := domain.ProbeResult{Status: status, ResponseBody: string(raw), Truncated: truncated, Category: "provider_error"}
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil || root == nil {
		out.Warning = "响应不是完整的 JSON 协议正文。"
		return out
	}
	if status < 200 || status >= 300 {
		out.ErrorBody = string(raw)
		return out
	}
	var text, reasoning []string
	var reasons []string
	incomplete := false
	hasArray := func(name string) bool { v := strings.TrimSpace(string(root[name])); return strings.HasPrefix(v, "[") }
	partText := func(parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}) {
		for _, v := range parts {
			if v.Text != "" {
				text = append(text, v.Text)
			}
		}
	}
	switch p {
	case domain.Chat:
		out.ResponseValid = hasArray("choices")
		var choices []struct {
			Message struct {
				Content          json.RawMessage `json:"content"`
				Refusal          string          `json:"refusal"`
				ReasoningContent string          `json:"reasoning_content"`
				Reasoning        string          `json:"reasoning"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		}
		if json.Unmarshal(root["choices"], &choices) != nil {
			out.ResponseValid = false
		}
		for _, c := range choices {
			if c.Message.ReasoningContent != "" {
				reasoning = append(reasoning, c.Message.ReasoningContent)
			} else if c.Message.Reasoning != "" {
				reasoning = append(reasoning, c.Message.Reasoning)
			}
			var s string
			if json.Unmarshal(c.Message.Content, &s) == nil && s != "" {
				text = append(text, s)
			} else {
				var parts []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				_ = json.Unmarshal(c.Message.Content, &parts)
				partText(parts)
			}
			if c.Message.Refusal != "" {
				reasons = append(reasons, "拒绝："+c.Message.Refusal)
			}
			if c.Finish == "length" {
				incomplete = true
				reasons = append(reasons, "输出已达到上限，回答可能不完整。")
			}
		}
	case domain.Responses:
		out.ResponseValid = hasArray("output")
		var output []struct {
			Summary []struct {
				Text string `json:"text"`
			} `json:"summary"`
			Content []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		}
		if json.Unmarshal(root["output"], &output) != nil {
			out.ResponseValid = false
		}
		for _, o := range output {
			for _, v := range o.Summary {
				if v.Text != "" {
					reasoning = append(reasoning, v.Text)
				}
			}
			for _, v := range o.Content {
				if v.Text != "" {
					text = append(text, v.Text)
				}
				if v.Refusal != "" {
					reasons = append(reasons, "拒绝："+v.Refusal)
				}
			}
		}
		var state string
		_ = json.Unmarshal(root["status"], &state)
		if state != "" && state != "completed" {
			incomplete = true
			reasons = append(reasons, "响应状态："+state+"，请查看原始响应。")
		}
	case domain.Messages:
		out.ResponseValid = hasArray("content")
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		}
		if json.Unmarshal(root["content"], &parts) != nil {
			out.ResponseValid = false
		}
		for _, part := range parts {
			if part.Text != "" {
				text = append(text, part.Text)
			}
			if part.Thinking != "" {
				reasoning = append(reasoning, part.Thinking)
			}
		}
		var stop string
		_ = json.Unmarshal(root["stop_reason"], &stop)
		if stop == "max_tokens" {
			incomplete = true
			reasons = append(reasons, "输出已达到上限，回答可能不完整。")
		}
	case domain.Gemini:
		out.ResponseValid = hasArray("candidates") || root["promptFeedback"] != nil
		var candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
			Finish string `json:"finishReason"`
		}
		if hasArray("candidates") && json.Unmarshal(root["candidates"], &candidates) != nil {
			out.ResponseValid = false
		}
		for _, c := range candidates {
			for _, v := range c.Content.Parts {
				if v.Text != "" {
					if v.Thought {
						reasoning = append(reasoning, v.Text)
					} else {
						text = append(text, v.Text)
					}
				}
			}
			if c.Finish != "" && c.Finish != "STOP" {
				incomplete = true
				reasons = append(reasons, "结束原因："+c.Finish)
			}
		}
	}
	if root["error"] != nil && string(root["error"]) != "null" {
		out.ResponseValid = false
	}
	usageName := "usage"
	if p == domain.Gemini {
		usageName = "usageMetadata"
	}
	var u map[string]json.RawMessage
	_ = json.Unmarshal(root[usageName], &u)
	count := func(names ...string) *int64 {
		for _, name := range names {
			var n int64
			if v, ok := u[name]; ok && string(v) != "null" && json.Unmarshal(v, &n) == nil && n >= 0 && n <= 1e12 {
				return &n
			}
		}
		return nil
	}
	out.Usage = domain.LogUsage{Input: count("input_tokens", "prompt_tokens", "promptTokenCount"), Output: count("output_tokens", "completion_tokens", "candidatesTokenCount"), CacheRead: count("cache_read_input_tokens", "cachedContentTokenCount"), CacheWrite: count("cache_creation_input_tokens")}
	for _, name := range []string{"prompt_tokens_details", "input_tokens_details"} {
		var d map[string]json.RawMessage
		_ = json.Unmarshal(u[name], &d)
		var n int64
		if out.Usage.CacheRead == nil && d["cached_tokens"] != nil && string(d["cached_tokens"]) != "null" && json.Unmarshal(d["cached_tokens"], &n) == nil && n >= 0 && n <= 1e12 {
			out.Usage.CacheRead = &n
		}
	}
	out.Text = strings.Join(text, "\n")
	out.Reasoning = strings.Join(reasoning, "\n")
	if truncated {
		reasons = append(reasons, "响应超过32 KiB展示上限，已截断。")
	}
	if !out.ResponseValid {
		out.Category = "invalid_response"
		reasons = append(reasons, fmt.Sprintf("响应不符合所选协议 %s，请检查原始响应。", p))
	} else {
		out.Category = "success"
		out.Success = !truncated && !incomplete
		if incomplete {
			out.Category = "incomplete_response"
			out.ErrorBody = string(raw)
		}
		if strings.TrimSpace(out.Text) == "" {
			reasons = append(reasons, "服务商已响应，但没有可展示的文本；请查看原始响应（可能为空回答、拒绝或仅推理内容）。")
		}
	}
	out.Warning = strings.Join(reasons, " ")
	return out
}
