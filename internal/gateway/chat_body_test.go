package gateway

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestChatBodyOnlyReplacesModelBytes(t *testing.T) {
	for _, raw := range []string{
		` { "model" : "public-a", "stream" : false, "nested": [ {"model":"inner", "quote":"\\\"[}"} ], "unknown":1, "unknown":2 } `,
		`{"\u006dodel":"public-a","stream":false,"a":{"x":[true,null,-1.23e+8]}}`,
	} {
		body, model, stream, err := parseChat([]byte(raw))
		if err != nil || model != "public-a" || stream {
			t.Fatal(raw, model, stream, err)
		}
		rewritten, err := body.replaceModel("target-a")
		if err != nil {
			t.Fatal(err)
		}
		expected := bytes.Replace([]byte(raw), []byte(`"public-a"`), []byte(`"target-a"`), 1)
		if !bytes.Equal(rewritten, expected) {
			t.Fatal("unknown bytes changed", string(rewritten))
		}
	}
	for _, raw := range []string{`null`, `[]`, `{}`, `{"model":null}`, `{"model":"a","stream":null}`, `{"model":"a","\u006dodel":"b"}`, `{"model":"a","stream":false,"stream":true}`, `{"model":"a"} {}`, `{"model":"a","unterminated":[`} {
		if _, _, _, err := parseChat([]byte(raw)); err == nil {
			t.Fatal("invalid body accepted", raw)
		}
	}
}

func FuzzChatBodyRewrite(f *testing.F) {
	for _, seed := range []string{`{"model":"a"}`, `{"model":"a","nested":[{"quote":"\\\"}"}],"stream":false}`, `{"\u006dodel":"a","number":1e+99}`, `{}`, `null`, ``} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		body, _, _, err := parseChat(raw)
		if err != nil {
			return
		}
		changed, err := body.replaceModel("target-\"\\")
		if err != nil || !json.Valid(changed) {
			t.Fatal("rewrite invalid", err)
		}
		var before, after map[string]json.RawMessage
		if json.Unmarshal(raw, &before) != nil || json.Unmarshal(changed, &after) != nil {
			t.Fatal("body not object")
		}
		for key, value := range before {
			if key != "model" && !bytes.Equal(value, after[key]) {
				t.Fatal("unknown field altered", key)
			}
		}
		var model string
		if json.Unmarshal(after["model"], &model) != nil || model != "target-\"\\" {
			t.Fatal("model not replaced")
		}
	})
}
