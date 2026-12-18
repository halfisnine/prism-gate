package diagnostic

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestFullBodyRoundTripLimitAndCorruption(t *testing.T) {
	raw := bytes.Repeat([]byte("abcdef01"), BodyLimit/8)
	copy(raw[len(raw)-25:], []byte(`"reasoning_effort":"xhigh"`))
	b := Compress(raw)
	if b.State != "pending" || !b.Complete || b.OriginalBytes != BodyLimit || b.CompressedBytes >= BodyLimit {
		t.Fatal(b.State, b.OriginalBytes, b.CompressedBytes)
	}
	got, e := Decode(b)
	if e != nil || !bytes.Equal(got, raw) {
		t.Fatal("full 8MiB body did not survive", e)
	}
	b.SHA256 = strings.Repeat("0", 64)
	if _, e = Decode(b); e == nil {
		t.Fatal("checksum corruption accepted")
	}
	if b = Compress(append(raw, 1)); b.State != "body_limit" || b.Data != nil {
		t.Fatal("oversize captured")
	}
}
func TestEventsDistinguishWhitespaceToolsAndCancellation(t *testing.T) {
	r := New("local", "trace", "caller", 1)
	r.Inspect([]byte(`{"messages":[{"role":"user","content":"x"}],"tools":[{}],"stop":["END"],"reasoning_effort":"xhigh"}`))
	for _, raw := range []string{`{"id":"provider","choices":[{"delta":{"role":"assistant"}}]}`, `{"choices":[{"delta":{"content":" "}}]}`, `{"choices":[{"delta":{"tool_calls":[{"function":{"name":"search","arguments":"{}"}}]}}]}`} {
		r.Frame([]byte(raw), []byte(raw), false, false)
	}
	r.Frame([]byte("data: [DONE]\n\n"), []byte("[DONE]"), false, true)
	ctx, cancel := context.WithCancel(context.Background())
	stop := r.Watch(ctx, "inbound_context_done")
	cancel()
	stop()
	d := r.Finish("canceled")
	if d.EffectiveEvents != 1 || d.ReceivedEvents != 4 || !d.TerminalSeen || d.ProviderRequestID != "provider" || d.Parameters["reasoning_effort"] != "xhigh" {
		t.Fatal(d)
	}
	found := false
	for _, e := range d.Events {
		if e.Name == "inbound_context_done" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing observed cancellation")
	}
	for range 100 {
		r.Event("bounded", "")
	}
	if d = r.Finish("done"); len(d.Events) != MaxEvents || d.DroppedEvents == 0 {
		t.Fatal("unbounded event history")
	}
}

func TestDiagnosticNativeProtocolContentAndUsage(t *testing.T) {
	for _, tc := range []struct {
		name, raw        string
		effective, usage bool
	}{
		{"responses_text", `{"type":"response.output_text.delta","delta":"hello"}`, true, false},
		{"responses_tool", `{"type":"response.function_call_arguments.delta","delta":"{}"}`, true, false},
		{"responses_audio", `{"type":"response.audio.delta","delta":"YWJj"}`, true, false},
		{"responses_usage", `{"type":"response.completed","response":{"usage":{"input_tokens":2,"output_tokens":1}}}`, false, true},
		{"messages_usage", `{"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":2}}}`, false, true},
		{"messages_thinking", `{"type":"content_block_delta","delta":{"thinking":"think"}}`, true, false},
		{"gemini_audio", `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"audio/wav","data":"YWJj"}}]}}]}`, true, false},
		{"whitespace", `{"type":"response.output_text.delta","delta":"  "}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New("id", "", "", 1)
			r.Frame([]byte(tc.raw), []byte(tc.raw), false, false)
			d := r.Finish("test")
			if (d.EffectiveEvents > 0) != tc.effective || d.UsageSeen != tc.usage {
				t.Fatal(d)
			}
		})
	}
}
