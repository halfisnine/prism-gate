package requestlog

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"testing"
)

func TestFragmentedBinaryAndBadJSONStayBounded(t *testing.T) {
	c := NewCollector(BodyLimit)
	raw := append([]byte("<script>window.bad=1</script>"), 0xff)
	for i := 0; i < 3000; i++ {
		_, _ = c.Write(raw)
	}
	f := c.Fragment()
	saved, _ := base64.StdEncoding.DecodeString(f.Base64)
	if len(saved) != BodyLimit || f.OriginalBytes != int64(len(raw)*3000) || !f.Truncated || f.JSON || f.UTF8 || !bytes.Contains(saved, []byte("<script>")) {
		t.Fatal(f)
	}
	b := NewBuilder("snap", "req", 1, "attempt")
	for _, key := range []string{"inbound_url", "outbound_url"} {
		b.Add(key, bytes.Repeat([]byte("u"), URLLimit+500), URLLimit+500, false, URLLimit)
	}
	for _, key := range []string{"inbound_headers", "outbound_headers", "response_headers"} {
		b.Headers(key, http.Header{"Authorization": {string(bytes.Repeat([]byte("secret"), 3000))}}, 0, false)
	}
	for _, key := range []string{"inbound_body", "outbound_body", "response_body", "upstream_response"} {
		b.Add(key, bytes.Repeat([]byte("b"), BodyLimit+99), BodyLimit+99, false, BodyLimit)
	}
	b.Add("missing", nil, 0, true, BodyLimit)
	s := b.Finish()
	total := 0
	for key, f := range s.Fields {
		total += f.CapturedBytes
		if key != "missing" && (!f.Truncated || f.OriginalBytes <= int64(f.CapturedBytes)) {
			t.Fatal(key, f)
		}
	}
	if total != SnapshotLimit || s.PayloadBytes != total || !s.Fields["missing"].Missing {
		t.Fatal(s.PayloadBytes, total)
	}
	if !bytes.Contains(mustDecode(s.Fields["inbound_headers"].Base64), []byte("Authorization: secret")) {
		t.Fatal("credential changed")
	}
}
func mustDecode(s string) []byte { raw, _ := base64.StdEncoding.DecodeString(s); return raw }
