package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

const probeDisplayLimit = 32 << 10

type probeDeltaKey struct{}
type probeIdentityKey struct{}

func WithProbeIdentity(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, probeIdentityKey{}, id)
}
func ProbeIdentity(ctx context.Context) string {
	id, _ := ctx.Value(probeIdentityKey{}).(string)
	return id
}

func WithProbeDelta(ctx context.Context, sink func(domain.ProbeDelta) error) context.Context {
	return context.WithValue(ctx, probeDeltaKey{}, sink)
}
func ProbeDeltaSink(ctx context.Context) func(domain.ProbeDelta) error {
	sink, _ := ctx.Value(probeDeltaKey{}).(func(domain.ProbeDelta) error)
	return sink
}

// ProbeStream decodes native SSE only for the management presentation. It does
// not make scheduling decisions or alter the native inference stream.
type ProbeStream struct {
	protocol                         domain.Protocol
	started                          time.Time
	onDelta                          func(domain.ProbeDelta) error
	line, data, raw                  []byte
	text, reasoning                  strings.Builder
	event                            string
	done, invalid, failed, truncated bool
	incomplete                       bool
	skipLF                           bool
	warning, errorBody               string
	first                            *int64
	usage                            domain.LogUsage
}

func NewProbeStream(p domain.Protocol, onDelta func(domain.ProbeDelta) error) *ProbeStream {
	return &ProbeStream{protocol: p, started: time.Now(), onDelta: onDelta}
}

func (s *ProbeStream) Write(raw []byte) (int, error) {
	remaining := probeDisplayLimit - len(s.raw)
	if len(raw) > remaining {
		s.truncated = true
	}
	s.raw = append(s.raw, raw[:min(len(raw), remaining)]...)
	for _, b := range raw {
		if s.skipLF {
			s.skipLF = false
			if b == '\n' {
				continue
			}
		}
		if b != '\n' && b != '\r' {
			s.line = append(s.line, b)
			if len(s.line)+len(s.data) > 128<<10 {
				s.invalid = true
				return 0, errors.New("拨测流式事件超过128 KiB上限")
			}
			continue
		}
		s.skipLF = b == '\r'
		line := s.line
		if len(line) == 0 {
			if len(s.data) > 0 {
				if err := s.dispatch(bytes.TrimSuffix(s.data, []byte{'\n'})); err != nil {
					return 0, err
				}
			}
			s.data, s.event = nil, ""
		} else if bytes.HasPrefix(line, []byte("data:")) {
			s.data = append(s.data, bytes.TrimPrefix(line[5:], []byte{' '})...)
			s.data = append(s.data, '\n')
		} else if bytes.HasPrefix(line, []byte("event:")) {
			s.event = strings.TrimSpace(string(line[6:]))
		}
		s.line = s.line[:0]
	}
	return len(raw), nil
}

func object(v any) map[string]any  { m, _ := v.(map[string]any); return m }
func field(v any, name string) any { return object(v)[name] }
func str(v any) string             { s, _ := v.(string); return s }
func list(v any) []any             { a, _ := v.([]any); return a }

func (s *ProbeStream) dispatch(data []byte) error {
	if bytes.Equal(data, []byte("[DONE]")) {
		if s.protocol == domain.Chat {
			s.done = true
		} else {
			s.invalid = true
		}
		return nil
	}
	var root map[string]any
	if json.Unmarshal(data, &root) != nil || root == nil {
		s.invalid = true
		return nil
	}
	typ := str(root["type"])
	if typ == "" {
		typ = s.event
	}
	if root["error"] != nil || typ == "error" || typ == "response.failed" {
		s.failed, s.errorBody = true, string(data[:min(len(data), probeDisplayLimit)])
		return nil
	}
	s.mergeUsage(data)
	for _, name := range []string{"message", "response"} {
		if nested := object(root[name]); nested != nil {
			raw, _ := json.Marshal(nested)
			s.mergeUsage(raw)
		}
	}
	delta := domain.ProbeDelta{}
	switch s.protocol {
	case domain.Chat:
		for _, choice := range list(root["choices"]) {
			// The probe requests a single completion; do not combine alternatives.
			if index, ok := field(choice, "index").(float64); ok && index != 0 {
				continue
			}
			d := field(choice, "delta")
			delta.Text += str(field(d, "content"))
			delta.Reasoning += str(field(d, "reasoning_content"))
			if field(d, "reasoning_content") == nil {
				delta.Reasoning += str(field(d, "reasoning"))
			}
			if refusal := str(field(d, "refusal")); refusal != "" {
				s.warning = "服务商拒绝回答：" + refusal
			}
			if str(field(choice, "finish_reason")) == "length" {
				s.incomplete = true
				s.warning = "输出已达到上限，回答可能不完整。"
			}
		}
	case domain.Responses:
		switch typ {
		case "response.output_text.delta":
			delta.Text = str(root["delta"])
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			delta.Reasoning = str(root["delta"])
		case "response.refusal.delta":
			s.warning = "服务商拒绝回答：" + str(root["delta"])
		case "response.completed":
			s.done = true
		case "response.incomplete":
			s.incomplete = true
			s.done, s.warning = true, "服务商标记响应不完整，请查看原始响应。"
		}
	case domain.Messages:
		switch typ {
		case "content_block_start":
			delta.Text = str(field(root["content_block"], "text"))
			delta.Reasoning = str(field(root["content_block"], "thinking"))
		case "content_block_delta":
			delta.Text = str(field(root["delta"], "text"))
			delta.Reasoning = str(field(root["delta"], "thinking"))
		case "message_delta":
			if str(field(root["delta"], "stop_reason")) == "max_tokens" {
				s.incomplete = true
				s.warning = "输出已达到上限，回答可能不完整。"
			}
		case "message_stop":
			s.done = true
		}
	case domain.Gemini:
		for _, candidate := range list(root["candidates"]) {
			if index, ok := field(candidate, "index").(float64); ok && index != 0 {
				continue
			}
			for _, part := range list(field(field(candidate, "content"), "parts")) {
				if field(part, "thought") == true {
					delta.Reasoning += str(field(part, "text"))
				} else {
					delta.Text += str(field(part, "text"))
				}
			}
			if finish := str(field(candidate, "finishReason")); finish != "" {
				s.done = true
				if finish != "STOP" {
					s.incomplete = true
					s.warning = "结束原因：" + finish
				}
			}
		}
	}
	if delta.Text == "" && delta.Reasoning == "" {
		return nil
	}
	if s.first == nil {
		ms := time.Since(s.started).Milliseconds()
		s.first = &ms
	}
	if s.text.Len()+len(delta.Text) > probeDisplayLimit || s.reasoning.Len()+len(delta.Reasoning) > probeDisplayLimit {
		s.invalid = true
		return errors.New("拨测回答超过32 KiB上限，请新建对话或降低输出上限")
	}
	s.text.WriteString(delta.Text)
	s.reasoning.WriteString(delta.Reasoning)
	if s.onDelta != nil {
		return s.onDelta(delta)
	}
	return nil
}

func (s *ProbeStream) mergeUsage(raw []byte) {
	u := DescribeProbe(s.protocol, 200, raw, false).Usage
	if u.Input != nil {
		s.usage.Input = u.Input
	}
	if u.Output != nil {
		s.usage.Output = u.Output
	}
	if u.CacheRead != nil {
		s.usage.CacheRead = u.CacheRead
	}
	if u.CacheWrite != nil {
		s.usage.CacheWrite = u.CacheWrite
	}
}

func (s *ProbeStream) Result(status int) domain.ProbeResult {
	valid := s.done && !s.invalid && !s.failed && len(s.line) == 0 && len(s.data) == 0
	out := domain.ProbeResult{Stream: true, Status: status, Text: s.text.String(), Reasoning: s.reasoning.String(), ResponseBody: string(s.raw), Truncated: s.truncated, FirstContentMS: s.first, Usage: s.usage, Warning: s.warning, ResponseValid: valid, Success: valid && status >= 200 && status < 300, Category: "success", ErrorBody: s.errorBody}
	if !out.Success {
		out.Category = "stream_protocol_error"
		if s.failed {
			out.Category = "provider_error"
		}
		out.Warning = strings.TrimSpace(out.Warning + " 流式响应失败或缺少完整结束标记，已收到的内容可能不完整。")
		if out.ErrorBody == "" {
			out.ErrorBody = out.Warning
		}
	}
	if valid && s.incomplete {
		out.Success, out.Category = false, "incomplete_response"
		out.ErrorBody = out.Warning
	}
	if out.Success && strings.TrimSpace(out.Text) == "" {
		out.Warning = strings.TrimSpace(out.Warning + " 服务商已响应，但没有可展示的正文；请查看原始响应。")
	}
	if s.truncated {
		out.Warning = strings.TrimSpace(out.Warning + " 原始响应超过32 KiB，仅展示前缀。")
	}
	return out
}
