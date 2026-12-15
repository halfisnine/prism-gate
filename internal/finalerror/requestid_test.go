package finalerror

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestWithRequestIDKeepsProtocolAndProviderFields(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name string
		p    domain.Protocol
		body string
	}{
		{"chat", domain.Chat, `{"error":{"code":"native_code","message":"原始错误 $0.12","param":null},"future":123456789012345678901234567890}`},
		{"messages", domain.Messages, `{"type":"error","error":{"type":"authentication_error","message":"invalid key"}}`},
		{"gemini", domain.Gemini, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"busy","details":[{"x":1.2300}]}}`},
		{"responses_root", domain.Responses, `{"type":"error","code":"bad","message":"bad request","sequence_number":7}`},
		{"responses_root_with_metadata", domain.Responses, `{"type":"error","code":"bad","message":"bad request","response":{"id":"resp_metadata"}}`},
		{"responses_nested", domain.Responses, `{"type":"response.failed","response":{"id":"resp_123","error":{"code":"bad","message":"failed"}},"sequence_number":8}`},
		{"escaped_message", domain.Chat, " {\"error\": {\"mess\\u0061ge\": \"line\\n\\\"quoted\\\"\\u4e2d\"}}\n"},
		{"provider_request_id", domain.Chat, `{"request_id":"provider-id","error":{"message":"bad","request_id":"provider-inner"}}`},
		{"duplicate_provider_id", domain.Chat, `{"request_id":"first","request_\u0069d":"last","error":{"message":"bad"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := WithRequestID(tc.p, tc.body, id)
			if !json.Valid([]byte(out)) || !NativeError(tc.p, out) || strings.Count(out, "（请求编号："+id+"）") != 1 {
				t.Fatal(out)
			}
			var before, after map[string]json.RawMessage
			_ = json.Unmarshal([]byte(tc.body), &before)
			_ = json.Unmarshal([]byte(out), &after)
			if string(after["request_id"]) != fmt.Sprintf("%q", id) {
				t.Fatal("wrong gateway ID", out)
			}
			for _, key := range []string{"future", "sequence_number", "type"} {
				if string(before[key]) != string(after[key]) {
					t.Fatal("provider metadata changed", key, out)
				}
			}
			if tc.name == "gemini" && !strings.Contains(out, "1.2300") || tc.name == "responses_nested" && !strings.Contains(out, `"id":"resp_123"`) || tc.name == "provider_request_id" && !strings.Contains(out, `"request_id":"provider-inner"`) || tc.name == "duplicate_provider_id" && (strings.Contains(out, `"first"`) || strings.Contains(out, `"last"`)) {
				t.Fatal("provider fields or correlation changed", out)
			}
			if tc.name == "escaped_message" {
				var e struct{ Error struct{ Message string } }
				_ = json.Unmarshal([]byte(out), &e)
				if e.Error.Message != "line\n\"quoted\"中（请求编号："+id+"）" {
					t.Fatal(e.Error.Message)
				}
			}
		})
	}
}

func TestWithRequestIDDoesNotDecorateSuccessOrMalformedData(t *testing.T) {
	for _, body := range []string{`{"choices":[]}`, `{"error":{"message":`, `{"error":{"message":null}}`, `{"error":{"message":"a","message":"b"}}`, `{"error":{},"error":{"message":"b"}}`, `[]`, `null`, "\xff"} {
		if got := WithRequestID(domain.Chat, body, "test-id"); got != body {
			t.Fatal(body, got)
		}
	}
	const body = `{"error":{"message":"bad"}}`
	if got := WithRequestID(domain.Chat, body, ""); got != body {
		t.Fatal(got)
	}
}
