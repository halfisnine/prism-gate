package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"strings"
	"testing"
)

func TestRemoveOutputLimitsPreservesOtherBytesAndDuplicateFields(t *testing.T) {
	for _, raw := range []string{
		`{ "max_tokens": 1,"max_tokens":2,"max_completion_tokens":3,"generationConfig":{"maxOutputTokens":4,"temperature":0.70},"messages":[{"content":"max_tokens","max_tokens":8}],"future":1234567890123456789 }`,
		`{"max_tokens":1}`, `{"generationConfig":{"maxOutputTokens":4}}`, `{"max_tokens":1,"a":2,"max_completion_tokens":3}`, `{}`,
	} {
		out, err := removeOutputLimits([]byte(raw))
		if err != nil || !json.Valid(out) {
			t.Fatal(string(out), err)
		}
		var b map[string]json.RawMessage
		json.Unmarshal(out, &b)
		if b["max_tokens"] != nil || b["max_completion_tokens"] != nil {
			t.Fatal(string(out))
		}
		if strings.Contains(raw, "future") && (!bytes.Contains(out, []byte(`1234567890123456789`)) || !bytes.Contains(out, []byte(`"max_tokens":8`)) || !bytes.Contains(out, []byte(`0.70`))) {
			t.Fatal("unrelated bytes changed", string(out))
		}
	}
}
func TestPublicModelAliasPreservesToolsAndFrameMetadata(t *testing.T) {
	raw := []byte(`{"model":"secret","model":"second","response":{"model":"secret","id":"resp_original","tools":[{"model":"do-not-change"}]},"text":"secret"}`)
	out := publicResponseModel(domain.Responses, raw, "public")
	if bytes.Count(out, []byte(`"model":"public"`)) != 3 || !bytes.Contains(out, []byte(`"model":"do-not-change"`)) || !bytes.Contains(out, []byte(`"text":"secret"`)) {
		t.Fatal(string(out))
	}
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		data := []byte("{\n\"model\":\"secret\"}")
		f := sseFrame{data: data, raw: []byte("event: vendor" + ending + "id: keep" + ending + "data: {" + ending + "data: \"model\":\"secret\"}" + ending + ending)}
		result := publicResponseFrame(domain.Chat, f, "public")
		if !bytes.Contains(result, []byte(`data: {"model":"public"}`)) || !bytes.Contains(result, []byte("event: vendor"+ending+"id: keep")) {
			t.Fatal(string(result))
		}
	}
}
func TestBoundedResponseAliasPreservesLargeContentAndNestedKeys(t *testing.T) {
	raw := `{"model":"private","content":"` + strings.Repeat("x", 2<<20) + `","tools":[{"model":"private"}],"response":{"id":"resp_original","model":"private"},"m\u006fdel":"private","unknown":{"response":{"model":"private"}}}`
	var out bytes.Buffer
	if err := copyPublicResponse(context.Background(), &out, strings.NewReader(raw), domain.Responses, "public"); err != nil {
		t.Fatal(err)
	}
	expected := publicResponseModel(domain.Responses, []byte(raw), "public")
	if !bytes.Equal(out.Bytes(), expected) {
		t.Fatal("buffered JSON differs from protocol field rewrite")
	}
}
func TestPublicResponseAliasCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyPublicResponse(ctx, io.Discard, strings.NewReader(`{"model":"private"}`), domain.Chat, "public"); err != context.Canceled {
		t.Fatal(err)
	}
}
