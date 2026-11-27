package domain

import (
	"net/http"
	"testing"
)

func TestHeaderPolicyAndDedicatedIP(t *testing.T) {
	for _, name := range []string{"Authorization", "aUtHoRiZaTiOn", "Host", "Content-Length", "Connection", "TE", "Upgrade", "X-Api-Key", "X-Goog-Api-Key", "X-Real-IP", "X-Forwarded-For", "CF-Connecting-IP", "X-Forwarded-Proto", "Cookie", "bad name", "X\r\nY"} {
		if _, _, err := NormalizeHeaderRules(map[string]string{name: "value"}, nil); err == nil {
			t.Errorf("accepted protected/invalid %q", name)
		}
	}
	for _, value := range []string{"ok\r\nx: yes", "\x00", "\x7f"} {
		if _, _, err := NormalizeHeaderRules(map[string]string{"X-Test": value}, nil); err == nil {
			t.Error("accepted invalid value")
		}
	}
	if _, _, err := NormalizeHeaderRules(map[string]string{"user-agent": "a", "User-Agent": "b"}, nil); err == nil {
		t.Fatal("case duplicate")
	}
	if _, _, err := NormalizeHeaderRules(map[string]string{"X-Foo": "a"}, []string{"x-foo"}); err == nil {
		t.Fatal("set/remove collision")
	}
	ch := Channel{HeaderSet: map[string]string{"User-Agent": "custom-agent", "X-Custom": "configured"}, HeaderRemove: []string{"Anthropic-Beta"}, IPRewrite: IPRewrite{Enabled: true, Headers: []string{"X-Real-IP", "X-Forwarded-For"}, Bindings: map[string]string{"key_a": "2001:db8::1"}}}
	incoming := http.Header{"Authorization": {"Bearer upstream-secret"}, "X-Api-Key": {"upstream-secret"}, "X-Real-Ip": {"198.51.100.8"}, "X-Forwarded-For": {"198.51.100.9"}, "Cookie": {"private"}, "Origin": {"https://browser"}, "X-Client-Id": {"sdk"}, "Accept": {"text/event-stream"}, "Anthropic-Version": {"2023-06-01"}, "Anthropic-Beta": {"feature"}, "Connection": {"Accept, X-Client-Id"}}
	for _, p := range []Protocol{Chat, Responses, Messages, Gemini} {
		out, err := CompileHeaders(p, incoming, ch, "downstream-key", "key_a")
		if err != nil {
			t.Fatal(err)
		}
		if out.Get("X-Real-IP") != "2001:db8::1" || out.Get("X-Forwarded-For") != "2001:db8::1" || out.Get("User-Agent") != "custom-agent" || out.Get("X-Custom") != "configured" {
			t.Fatal(out)
		}
		for _, n := range []string{"Cookie", "Origin", "X-Client-Id", "Connection", "Anthropic-Beta"} {
			if out.Get(n) != "" {
				t.Fatal("unexpected field", out)
			}
		}
		for _, values := range out {
			for _, v := range values {
				if v == "upstream-secret" || v == "Bearer upstream-secret" {
					t.Fatal("upstream credential leak")
				}
			}
		}
		if p == Messages && out.Get("X-Api-Key") != "downstream-key" {
			t.Fatal(out)
		}
		if p == Gemini && out.Get("X-Goog-Api-Key") != "downstream-key" {
			t.Fatal(out)
		}
	}
	ch.IPRewrite.Enabled = false
	out, _ := CompileHeaders(Chat, incoming, ch, "new-key", "key_a")
	if out.Get("X-Real-IP") != "" {
		t.Fatal("disabled injects")
	}
	ch.IPRewrite.Enabled = true
	out, _ = CompileHeaders(Chat, incoming, ch, "new-key", "missing")
	if out.Get("X-Forwarded-For") != "" {
		t.Fatal("unbound forwards incoming")
	}
}
func TestNormalizeIPOrderAndMappedDuplicates(t *testing.T) {
	in, err := NormalizeIPInput(IPInput{Enabled: true, Headers: []string{"x-real-ip"}, Addresses: []string{"2001:0db8:0:0::1", "::ffff:192.0.2.1", "192.0.2.1", "2001:db8::1"}})
	if err != nil || len(in.Addresses) != 2 || in.Addresses[0] != "2001:db8::1" || in.Addresses[1] != "192.0.2.1" {
		t.Fatal(in, err)
	}
	for _, raw := range []string{"host.example", "10.0.0.1:80", "10.0.0.0/8", "fe80::1%eth0", ""} {
		if _, err := NormalizeIPInput(IPInput{Addresses: []string{raw}}); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
