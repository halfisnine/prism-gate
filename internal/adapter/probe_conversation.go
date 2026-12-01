package adapter

import (
	"encoding/json"
	"strings"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func ConversationInput(prompt string, maximum int, messages []domain.ProbeMessage) ([]domain.ProbeMessage, int, error) {
	prompt, maximum, err := TestInput(prompt, maximum)
	if err != nil {
		return nil, 0, err
	}
	if len(messages) == 0 {
		messages = []domain.ProbeMessage{{Role: "user", Content: prompt}}
	}
	if len(messages) > 31 || len(messages)%2 != 1 {
		return nil, 0, domain.Invalid("messages", "conversation_limit")
	}
	total := 0
	for i, m := range messages {
		role := "user"
		limit := 4096
		if i%2 == 1 {
			role, limit = "assistant", 16384
		}
		total += len(m.Content)
		if m.Role != role || strings.TrimSpace(m.Content) == "" || len(m.Content) > limit || total > 32768 {
			return nil, 0, domain.Invalid("messages", "conversation_limit")
		}
	}
	return messages, maximum, nil
}

func ConversationBody(p domain.Protocol, model string, messages []domain.ProbeMessage, maximum int, stream bool) ([]byte, error) {
	var value map[string]any
	switch p {
	case domain.Chat, domain.Messages:
		value = map[string]any{"model": model, "messages": messages, "max_tokens": maximum, "stream": stream}
		if p == domain.Chat && stream {
			value["stream_options"] = map[string]bool{"include_usage": true}
		}
	case domain.Responses:
		value = map[string]any{"model": model, "input": messages, "max_output_tokens": maximum, "store": false, "stream": stream}
	case domain.Gemini:
		contents := make([]any, 0, len(messages))
		for _, m := range messages {
			role := m.Role
			if role == "assistant" {
				role = "model"
			}
			contents = append(contents, map[string]any{"role": role, "parts": []any{map[string]string{"text": m.Content}}})
		}
		value = map[string]any{"contents": contents, "generationConfig": map[string]int{"maxOutputTokens": maximum}}
	default:
		return nil, ErrUnsupported
	}
	return json.Marshal(value)
}
