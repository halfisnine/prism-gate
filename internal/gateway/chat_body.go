package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
)

// chatBody indexes just the routing field. Unknown fields, including their byte
// representation and order, are retained without allocating a map entry per field.
type chatBody struct {
	raw                  []byte
	modelStart, modelEnd int
}

func (b chatBody) replaceModel(model string) ([]byte, error) {
	replacement, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(b.raw)-(b.modelEnd-b.modelStart)+len(replacement))
	out = append(out, b.raw[:b.modelStart]...)
	out = append(out, replacement...)
	out = append(out, b.raw[b.modelEnd:]...)
	return out, nil
}
func space(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }
func skipSpace(raw []byte, i int) int {
	for i < len(raw) && space(raw[i]) {
		i++
	}
	return i
}

// Helpers run only after json.Valid has established complete structural validity.
func endString(raw []byte, start int) int {
	for i := start + 1; i < len(raw); i++ {
		if raw[i] == '\\' {
			i++
			continue
		}
		if raw[i] == '"' {
			return i + 1
		}
	}
	return len(raw)
}
func endValue(raw []byte, start int) int {
	if raw[start] == '"' {
		return endString(raw, start)
	}
	if raw[start] == '{' || raw[start] == '[' {
		depth := 1
		for i := start + 1; i < len(raw); i++ {
			switch raw[i] {
			case '"':
				i = endString(raw, i) - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
		return len(raw)
	}
	i := start
	for i < len(raw) && raw[i] != ',' && raw[i] != '}' && raw[i] != ']' && !space(raw[i]) {
		i++
	}
	return i
}
func routingField(raw []byte) string {
	if bytes.Equal(raw, []byte(`"model"`)) {
		return "model"
	}
	if bytes.Equal(raw, []byte(`"stream"`)) {
		return "stream"
	}
	// ASCII routing names can occupy at most six bytes per escaped character.
	// Longer unknown names need no allocation or decoding.
	if len(raw) <= 38 && bytes.IndexByte(raw, '\\') >= 0 {
		var name string
		if json.Unmarshal(raw, &name) == nil && (name == "model" || name == "stream") {
			return name
		}
	}
	return ""
}
func parseChat(raw []byte) (chatBody, string, bool, error) {
	invalid := errors.New("invalid Chat body")
	if !json.Valid(raw) {
		return chatBody{}, "", false, invalid
	}
	i := skipSpace(raw, 0)
	if i == len(raw) || raw[i] != '{' {
		return chatBody{}, "", false, invalid
	}
	i++
	out := chatBody{raw: raw}
	var model string
	var stream, seenModel, seenStream bool
	for {
		i = skipSpace(raw, i)
		if raw[i] == '}' {
			break
		}
		keyEnd := endString(raw, i)
		name := routingField(raw[i:keyEnd])
		i = skipSpace(raw, keyEnd)
		i = skipSpace(raw, i+1)
		end := endValue(raw, i)
		switch name {
		case "model":
			if seenModel || json.Unmarshal(raw[i:end], &model) != nil || model == "" {
				return chatBody{}, "", false, invalid
			}
			seenModel = true
			out.modelStart = i
			out.modelEnd = end
		case "stream":
			if seenStream {
				return chatBody{}, "", false, invalid
			}
			seenStream = true
			if bytes.Equal(raw[i:end], []byte("true")) {
				stream = true
			} else if !bytes.Equal(raw[i:end], []byte("false")) {
				return chatBody{}, "", false, invalid
			}
		}
		i = skipSpace(raw, end)
		if raw[i] == '}' {
			break
		}
		i++
	}
	if !seenModel {
		return chatBody{}, "", false, invalid
	}
	return out, model, stream, nil
}
