package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/halfisnine/prism-gate/internal/domain"
)

// editObject changes only selected direct members. All other value bytes,
// including duplicate fields, large numbers and tool arguments, are retained.
func editObject(raw []byte, edit func(string, []byte) ([]byte, bool)) []byte {
	if !json.Valid(raw) {
		return raw
	}
	open := skipSpace(raw, 0)
	if open >= len(raw) || raw[open] != '{' {
		return raw
	}
	cursor := open + 1
	out := make([]byte, 0, len(raw))
	out = append(out, raw[:open+1]...)
	kept := false
	changed := false
	end := cursor
	for {
		keyStart := skipSpace(raw, cursor)
		if raw[keyStart] == '}' {
			end = cursor
			break
		}
		keyEnd := endString(raw, keyStart)
		key := parameterKey(raw[keyStart:keyEnd])
		valueStart := skipSpace(raw, skipSpace(raw, keyEnd)+1)
		valueEnd := endValue(raw, valueStart)
		value, keep := edit(key, raw[valueStart:valueEnd])
		if !keep {
			changed = true
		} else {
			changed = changed || !bytes.Equal(value, raw[valueStart:valueEnd])
			if kept {
				out = append(out, ',')
			}
			kept = true
			out = append(out, raw[cursor:valueStart]...)
			out = append(out, value...)
		}
		end = skipSpace(raw, valueEnd)
		if raw[end] == '}' {
			break
		}
		cursor = end + 1
	}
	if !changed {
		return raw
	}

	return append(out, raw[end:]...)
}
func removeOutputLimits(raw []byte) ([]byte, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid request JSON")
	}
	return editObject(raw, func(key string, value []byte) ([]byte, bool) {
		switch key {
		case "max_tokens", "max_completion_tokens":
			return nil, false
		case "generationConfig":
			return editObject(value, func(k string, v []byte) ([]byte, bool) { return v, k != "maxOutputTokens" }), true
		}
		return value, true
	}), nil
}
func publicResponseModel(p domain.Protocol, raw []byte, model string) []byte {
	alias, _ := json.Marshal(model)
	replace := func(key string, value []byte) ([]byte, bool) {
		field := "model"
		if p == domain.Gemini {
			field = "modelVersion"
		}
		if key == field && len(value) > 0 && value[0] == '"' {
			return alias, true
		}
		return value, true
	}
	return editObject(raw, func(key string, value []byte) ([]byte, bool) {
		if p == domain.Responses && key == "response" || p == domain.Messages && key == "message" {
			return editObject(value, replace), true
		}
		return replace(key, value)
	})
}
func publicResponseFrame(p domain.Protocol, frame sseFrame, model string) []byte {
	if len(frame.data) == 0 || frame.done && bytes.Equal(frame.data, []byte("[DONE]")) {
		return frame.raw
	}
	data := publicResponseModel(p, frame.data, model)
	if bytes.Equal(data, frame.data) {
		return frame.raw
	}
	var compact bytes.Buffer
	if json.Compact(&compact, data) != nil {
		return frame.raw
	}
	// Re-encode only data lines; retain event/id/retry/comments and frame boundary.
	out := make([]byte, 0, len(frame.raw)+len(model))
	emitted := false
	for pos := 0; pos < len(frame.raw); {
		end := pos
		for end < len(frame.raw) && frame.raw[end] != '\r' && frame.raw[end] != '\n' {
			end++
		}
		next := end
		if next < len(frame.raw) {
			next++
			if frame.raw[end] == '\r' && next < len(frame.raw) && frame.raw[next] == '\n' {
				next++
			}
		}
		line := frame.raw[pos:end]
		if bytes.HasPrefix(line, []byte("data:")) || bytes.Equal(line, []byte("data")) {
			if !emitted {
				out = append(out, []byte("data: ")...)
				out = append(out, compact.Bytes()...)
				out = append(out, frame.raw[end:next]...)
				emitted = true
			}
		} else {
			out = append(out, frame.raw[pos:next]...)
		}
		pos = next
	}
	return out
}

// Reserve expansion before replacing duplicated model fields with a longer alias.
func responseModelGrowth(p domain.Protocol, raw []byte, model string) int64 {
	if !json.Valid(raw) {
		return 0
	}
	alias, _ := json.Marshal(model)
	var growth int64
	field := "model"
	if p == domain.Gemini {
		field = "modelVersion"
	}
	count := func(v []byte) bool {
		if len(v) > 0 && v[0] == '"' && len(alias) > len(v) {
			growth += int64(len(alias) - len(v))
		}
		return true
	}
	eachField(raw, field, count)
	nested := ""
	if p == domain.Responses {
		nested = "response"
	}
	if p == domain.Messages {
		nested = "message"
	}
	if nested != "" {
		eachField(raw, nested, func(v []byte) bool { eachField(v, field, count); return true })
	}
	return growth
}

// copyPublicResponse rewrites only direct protocol model strings with bounded
// buffers. Large content/tool values are copied incrementally, never decoded.
func copyPublicResponse(ctx context.Context, w io.Writer, input io.Reader, p domain.Protocol, model string) error {
	reader := bufio.NewReaderSize(input, 16<<10)
	readCount := 0
	readByte := func() (byte, error) {
		if readCount%4096 == 0 && ctx.Err() != nil {
			return 0, ctx.Err()
		}
		readCount++
		return reader.ReadByte()
	}
	output := bufio.NewWriterSize(w, 32<<10)
	alias, _ := json.Marshal(model)
	type objectState struct {
		object, keyExpected, valueExpected, allowed bool
		key                                         string
	}
	var states [3]objectState
	depth := 0
	field := "model"
	if p == domain.Gemini {
		field = "modelVersion"
	}
	var keyBuffer [256]byte
	readString := func(emit, capture bool) ([]byte, error) {
		var saved []byte
		if capture {
			saved = keyBuffer[:0]
			saved = append(saved, '"')
		}
		if emit {
			if e := output.WriteByte('"'); e != nil {
				return nil, e
			}
		}
		escaped := false
		for {
			b, e := readByte()
			if e != nil {
				return nil, e
			}
			if emit {
				if e = output.WriteByte(b); e != nil {
					return nil, e
				}
			}
			if capture && len(saved) < 256 {
				saved = append(saved, b)
			} else if capture {
				capture = false
				saved = nil
			}
			if !escaped && b == '"' {
				return saved, nil
			}
			if !escaped && b == '\\' {
				escaped = true
			} else {
				escaped = false
			}
		}
	}
	for {
		b, e := readByte()
		if e == io.EOF {
			return output.Flush()
		}
		if e != nil {
			return e
		}
		var state *objectState
		if depth > 0 && depth <= 2 {
			state = &states[depth]
		}
		if b == '"' {
			key := state != nil && state.object && state.keyExpected
			replace := state != nil && state.allowed && state.valueExpected && state.key == field
			saved, err := readString(!replace, key)
			if err != nil {
				return err
			}
			if key {
				state.key = parameterKey(saved)
				state.keyExpected = false
			} else if state != nil {
				state.valueExpected = false
			}
			if replace {
				if _, err = output.Write(alias); err != nil {
					return err
				}
			}
			continue
		}
		switch b {
		case '{', '[':
			allowed := depth == 0 && b == '{'
			if depth == 1 && state != nil && state.valueExpected && b == '{' {
				allowed = p == domain.Responses && state.key == "response" || p == domain.Messages && state.key == "message"
			}
			if state != nil {
				state.valueExpected = false
			}
			depth++
			if depth <= 2 {
				states[depth] = objectState{object: b == '{', keyExpected: b == '{', allowed: allowed}
			}
		case '}', ']':
			if depth > 0 {
				depth--
			}
		case ':':
			if state != nil && state.object {
				state.valueExpected = true
			}
		case ',':
			if state != nil && state.object {
				state.keyExpected = true
				state.valueExpected = false
			}
		default:
			if state != nil && !space(b) {
				state.valueExpected = false
			}
		}
		if e = output.WriteByte(b); e != nil {
			return e
		}
	}
}

func parameterKey(raw []byte) string {
	switch string(raw) {
	case `"model"`:
		return "model"
	case `"modelVersion"`:
		return "modelVersion"
	case `"response"`:
		return "response"
	case `"message"`:
		return "message"
	case `"max_tokens"`:
		return "max_tokens"
	case `"max_completion_tokens"`:
		return "max_completion_tokens"
	case `"generationConfig"`:
		return "generationConfig"
	case `"maxOutputTokens"`:
		return "maxOutputTokens"
	}
	if len(raw) <= 128 && bytes.IndexByte(raw, '\\') >= 0 {
		var key string
		if json.Unmarshal(raw, &key) == nil {
			switch key {
			case "model", "modelVersion", "response", "message", "max_tokens", "max_completion_tokens", "generationConfig", "maxOutputTokens":
				return key
			}
		}
	}
	return ""
}
