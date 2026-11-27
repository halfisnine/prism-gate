package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func parseInference(p domain.Protocol, r *http.Request, raw []byte) (chatBody, string, bool, error) {
	if !utf8.Valid(raw) {
		return chatBody{}, "", false, errors.New("invalid UTF-8")
	}
	if p != domain.Gemini {
		return parseChat(raw)
	}
	if !json.Valid(raw) || len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' {
		return chatBody{}, "", false, errors.New("invalid JSON object")
	}
	model, action, ok := geminiAction(r.URL.Path)
	if !ok || action != "generateContent" && action != "streamGenerateContent" {
		return chatBody{}, "", false, errors.New("unsupported action")
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["alt"]) > 1 || action == "streamGenerateContent" && q.Get("alt") != "" && q.Get("alt") != "sse" {
		return chatBody{}, "", false, errors.New("only SSE streaming is supported")
	}
	return chatBody{raw: raw}, model, action == "streamGenerateContent", nil
}
func geminiAction(path string) (string, string, bool) {
	tail, ok := strings.CutPrefix(path, "/v1beta/models/")
	if !ok {
		return "", "", false
	}
	model, action, ok := strings.Cut(tail, ":")
	return model, action, ok && model != "" && !strings.ContainsAny(model, "/:\\") && !strings.ContainsAny(action, "/:\\")
}
func inferenceURL(base string, p domain.Protocol, target string, stream bool, incoming *url.URL) (string, error) {
	if p == domain.Chat {
		return chatURL(base)
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	if p == domain.Messages || p == domain.Responses {
		if !strings.HasSuffix(path, "/v1") {
			path += "/v1"
		}
		u.Path = path + "/messages"
		if p == domain.Responses {
			u.Path = path + "/responses"
		}
	} else if p == domain.Gemini {
		if strings.ContainsAny(target, "/:\\?#") {
			return "", errors.New("invalid Gemini target model")
		}
		if !strings.HasSuffix(path, "/v1beta") {
			path += "/v1beta"
		}
		action := "generateContent"
		if stream {
			action = "streamGenerateContent"
		}
		u.Path = path + "/models/" + target + ":" + action
	} else {
		return "", errors.New("unsupported protocol")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", err
	}
	iq, err := url.ParseQuery(incoming.RawQuery)
	if err != nil {
		return "", err
	}
	for k, vs := range iq {
		if k != "key" && p != domain.Responses {
			q[k] = vs
		}
	}
	q.Del("key")
	if p == domain.Gemini && stream {
		q.Set("alt", "sse")
	}
	u.RawPath = ""
	u.RawQuery = q.Encode()
	return u.String(), nil
}
func inboundErrorBody(p domain.Protocol, status int, code, message string) string {
	var v any
	switch p {
	case domain.Messages:
		kind := "invalid_request_error"
		if status >= 500 {
			kind = "api_error"
		}
		v = map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": message, "code": code}}
	case domain.Gemini:
		kind := "INVALID_ARGUMENT"
		switch status {
		case 401:
			kind = "UNAUTHENTICATED"
		case 404:
			kind = "NOT_FOUND"
		case 413:
			kind = "RESOURCE_EXHAUSTED"
		case 501:
			kind = "UNIMPLEMENTED"
		}
		v = map[string]any{"error": map[string]any{"code": status, "status": kind, "message": message}}
	default:
		v = map[string]any{"error": map[string]any{"type": "server_error", "code": code, "message": message, "param": nil}}
	}
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}

// Only recognized provider resource references are rejected. Tool arguments and
// ordinary inline cache_control markers are opaque and are never scanned as IDs.
// eachField visits every selected occurrence, so a duplicate field cannot hide
// an account-bound resource from validation while a downstream uses its last value.
func eachField(raw []byte, name string, visit func([]byte) bool) bool {
	i := skipSpace(raw, 0)
	if i >= len(raw) || raw[i] != '{' {
		return false
	}
	i++
	for {
		i = skipSpace(raw, i)
		if raw[i] == '}' {
			return false
		}
		end := endString(raw, i)
		key := raw[i:end]
		match := len(key) == len(name)+2 && bytes.Equal(key[1:len(key)-1], []byte(name))
		if !match && len(key) <= len(name)*6+2 && bytes.IndexByte(key, '\\') >= 0 {
			var decoded string
			_ = json.Unmarshal(key, &decoded)
			match = decoded == name
		}
		i = skipSpace(raw, end)
		i = skipSpace(raw, i+1)
		end = endValue(raw, i)
		if match && visit(raw[i:end]) {
			return true
		}
		i = skipSpace(raw, end)
		if raw[i] == '}' {
			return false
		}
		i++
	}
}
func externalReference(p domain.Protocol, raw []byte) bool {
	present := func(v []byte, name string) bool {
		return eachField(v, name, func(f []byte) bool { return !bytes.Equal(f, []byte("null")) && !bytes.Equal(f, []byte(`""`)) })
	}
	walkArray := func(a []byte, visit func([]byte) bool) bool {
		i := skipSpace(a, 0)
		if i >= len(a) || a[i] != '[' {
			return false
		}
		i++
		for {
			i = skipSpace(a, i)
			if a[i] == ']' {
				return false
			}
			end := endValue(a, i)
			if visit(a[i:end]) {
				return true
			}
			i = skipSpace(a, end)
			if a[i] == ']' {
				return false
			}
			i++
		}
	}
	var content func([]byte, int) bool
	content = func(v []byte, depth int) bool {
		if depth > 64 {
			return true
		}
		for _, name := range []string{"file_id", "file_uri"} {
			if present(v, name) {
				return true
			}
		}
		for _, name := range []string{"source", "file", "fileData", "file_data"} {
			if eachField(v, name, func(node []byte) bool {
				for _, field := range []string{"file_id", "file_uri", "fileUri"} {
					if present(node, field) {
						return true
					}
				}
				return false
			}) {
				return true
			}
		}
		// Only nested content blocks are walked; tool input/arguments stay opaque.
		return eachField(v, "content", func(c []byte) bool { return walkArray(c, func(block []byte) bool { return content(block, depth+1) }) })
	}
	blocks := func(c []byte) bool { return walkArray(c, func(v []byte) bool { return content(v, 0) }) }
	if p == domain.Gemini {
		if present(raw, "cachedContent") || present(raw, "cached_content") {
			return true
		}
		parts := func(v []byte) bool { return eachField(v, "parts", blocks) }
		if eachField(raw, "systemInstruction", parts) || eachField(raw, "system_instruction", parts) {
			return true
		}
		return eachField(raw, "contents", func(c []byte) bool { return walkArray(c, parts) })
	}
	if p == domain.Responses {
		hasIDs := func(node []byte, name string) bool {
			return eachField(node, name, func(v []byte) bool {
				if bytes.Equal(v, []byte("null")) {
					return false
				}
				if len(v) > 0 && v[0] == '[' {
					i := skipSpace(v, 1)
					if i < len(v) && v[i] == ']' {
						return false
					}
				}
				return true
			})
		}
		typeIs := func(node []byte, want string) bool {
			return eachField(node, "type", func(v []byte) bool { var s string; return len(v) <= 1024 && json.Unmarshal(v, &s) == nil && s == want })
		}
		if eachField(raw, "tools", func(tools []byte) bool {
			return walkArray(tools, func(tool []byte) bool {
				if typeIs(tool, "file_search") && hasIDs(tool, "vector_store_ids") {
					return true
				}
				if typeIs(tool, "code_interpreter") {
					return eachField(tool, "container", func(container []byte) bool {
						if bytes.Equal(container, []byte("null")) {
							return false
						}
						if len(container) > 0 && container[0] == '"' {
							var value string
							return json.Unmarshal(container, &value) != nil || value != "auto"
						}
						return !typeIs(container, "auto") || hasIDs(container, "file_ids")
					})
				}
				return false
			})
		}) {
			return true
		}
		if eachField(raw, "prompt", func(prompt []byte) bool { return present(prompt, "id") }) {
			return true
		}
		if present(raw, "conversation") || eachField(raw, "input", func(v []byte) bool {
			if blocks(v) {
				return true
			}
			return walkArray(v, func(item []byte) bool {
				return eachField(item, "type", func(kind []byte) bool {
					var value string
					return json.Unmarshal(kind, &value) == nil && value == "item_reference"
				})
			})
		}) {
			return true
		}
	}
	if eachField(raw, "system", blocks) {
		return true
	}
	return eachField(raw, "messages", func(c []byte) bool {
		return walkArray(c, func(v []byte) bool { return eachField(v, "content", blocks) })
	})
}

// Valid complete event JSON can exceed the adapter quota-classification window.
// Detect its error envelope without authorizing quota or decoding a large message.
func hasErrorEnvelope(raw []byte) bool {
	check := func(node []byte) bool {
		return eachField(node, "error", func(value []byte) bool { return !bytes.Equal(value, []byte("null")) })
	}
	return check(raw) || eachField(raw, "response", check) || eachField(raw, "data", check)
}
