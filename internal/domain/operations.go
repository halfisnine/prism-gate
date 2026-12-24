package domain

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"
)

const MaxIPs = 10000

type IPInput struct {
	Enabled    bool     `json:"enabled"`
	Headers    []string `json:"headers"`
	Addresses  []string `json:"addresses"`
	RebindKeys []string `json:"rebind_keys,omitempty"`
}
type KeyState struct {
	PreventAutoDisable bool          `json:"prevent_auto_disable"`
	KeyID              string        `json:"key_id"`
	Enabled            bool          `json:"enabled"`
	Revision           StateRevision `json:"revision"`
	Reason             string        `json:"reason"`
	UpdatedAt          string        `json:"updated_at"`
}
type KeyProtectionWrite struct {
	ExpectedRevision   StateRevision `json:"expected_revision"`
	PreventAutoDisable *bool         `json:"prevent_auto_disable"`
}
type StateItem struct {
	KeyID            string        `json:"key_id"`
	ExpectedRevision StateRevision `json:"expected_revision"`
}
type StateWrite struct {
	Enabled bool        `json:"enabled"`
	Items   []StateItem `json:"items"`
}
type StateResult struct {
	KeyID  string    `json:"key_id"`
	Status string    `json:"status"`
	State  *KeyState `json:"state,omitempty"`
}
type StateResults struct {
	Items   []StateResult `json:"items"`
	Healthy bool          `json:"healthy"`
}

var ErrStateUncertain = errors.New("key state authority uncertain")

func HeaderNameOK(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, c := range []byte(name) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c))) {
			return false
		}
	}
	return true
}
func IsIPHeader(name string) bool {
	switch strings.ToLower(name) {
	case "forwarded", "x-forwarded-for", "x-real-ip", "cf-connecting-ip", "true-client-ip", "fastly-client-ip", "x-client-ip", "x-cluster-client-ip", "x-original-forwarded-for", "x-envoy-external-address":
		return true
	}
	return strings.HasPrefix(strings.ToLower(name), "x-forwarded-")
}
func IsIPTarget(name string) bool {
	switch strings.ToLower(name) {
	case "x-forwarded-for", "x-real-ip", "cf-connecting-ip", "true-client-ip", "fastly-client-ip", "x-client-ip", "x-cluster-client-ip", "x-original-forwarded-for", "x-envoy-external-address":
		return true
	}
	return false
}
func ProtectedHeader(name string) bool {
	n := strings.ToLower(name)
	if IsIPHeader(n) {
		return true
	}
	switch n {
	case "content-type", "content-encoding", "authorization", "proxy-authorization", "x-api-key", "x-goog-api-key", "api-key", "host", "content-length", "connection", "keep-alive", "proxy-connection", "proxy-authenticate", "te", "trailer", "transfer-encoding", "upgrade", "cookie", "set-cookie", "origin", "referer":
		return true
	}
	return false
}
func NormalizeHeaderRules(set map[string]string, remove []string) (map[string]string, []string, error) {
	if len(set)+len(remove) > 128 {
		return nil, nil, Invalid("headers", "too_many")
	}
	out := map[string]string{}
	deleted := []string{}
	seen := map[string]bool{}
	for name, value := range set {
		n := http.CanonicalHeaderKey(name)
		if !HeaderNameOK(name) || ProtectedHeader(name) || seen[strings.ToLower(name)] || len(value) > 8192 {
			return nil, nil, Invalid("header_set", "invalid_or_protected")
		}
		for _, c := range []byte(value) {
			if c == 127 || c < 32 && c != '\t' {
				return nil, nil, Invalid("header_set", "invalid_value")
			}
		}
		out[n] = value
		seen[strings.ToLower(name)] = true
	}
	for _, name := range remove {
		if !HeaderNameOK(name) || ProtectedHeader(name) {
			return nil, nil, Invalid("header_remove", "invalid_or_protected")
		}
		n := http.CanonicalHeaderKey(name)
		if seen[strings.ToLower(name)] {
			return nil, nil, Invalid("header_remove", "duplicate_or_conflicting")
		}
		seen[strings.ToLower(name)] = true
		deleted = append(deleted, n)
	}
	return out, deleted, nil
}
func NormalizeIPInput(in IPInput) (IPInput, error) {
	if len(in.Addresses) > MaxIPs || len(in.RebindKeys) > MaxImportItems || len(in.Headers) > 8 {
		return in, Invalid("ip_rewrite", "too_many")
	}
	out := in
	out.Headers = []string{}
	out.Addresses = []string{}
	seen := map[string]bool{}
	for _, h := range in.Headers {
		if !HeaderNameOK(h) || !IsIPTarget(h) {
			return in, Invalid("ip_headers", "invalid")
		}
		n := http.CanonicalHeaderKey(h)
		if seen[n] {
			return in, Invalid("ip_headers", "duplicate")
		}
		seen[n] = true
		out.Headers = append(out.Headers, n)
	}
	if in.Enabled && len(out.Headers) == 0 {
		return in, Invalid("ip_headers", "missing")
	}
	seen = map[string]bool{}
	for _, raw := range in.Addresses {
		ip, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || ip.Zone() != "" {
			return in, Invalid("ip_addresses", "invalid")
		}
		n := ip.Unmap().String()
		if !seen[n] {
			seen[n] = true
			out.Addresses = append(out.Addresses, n)
		}
	}
	seen = map[string]bool{}
	for _, id := range in.RebindKeys {
		if !ValidID(id) || seen[id] {
			return in, Invalid("rebind_keys", "invalid_or_duplicate")
		}
		seen[id] = true
	}
	return out, nil
}

// CompileHeaders starts from an allowlist, never forwards upstream authentication.
// Channel rules affect only ordinary fields; authentication and IP use dedicated inputs.
func CompileHeaders(protocol Protocol, incoming http.Header, channel Channel, credential, keyID string) (http.Header, error) {
	set, remove, err := NormalizeHeaderRules(channel.HeaderSet, channel.HeaderRemove)
	if err != nil {
		return nil, err
	}
	out := make(http.Header)
	out.Set("Content-Type", "application/json")
	out.Set("Accept", "application/json")
	out.Set("User-Agent", BrowserUserAgent)
	hop := map[string]bool{}
	for _, v := range incoming.Values("Connection") {
		for _, h := range strings.Split(v, ",") {
			hop[strings.ToLower(strings.TrimSpace(h))] = true
		}
	}
	allowed := []string{"Accept"}
	if protocol == Messages {
		allowed = append(allowed, "Anthropic-Version", "Anthropic-Beta")
		out.Set("Anthropic-Version", "2023-06-01")
	}
	for _, name := range allowed {
		if hop[strings.ToLower(name)] {
			continue
		}
		if values := incoming.Values(name); len(values) > 0 {
			out.Del(name)
			for _, v := range values {
				if strings.ContainsAny(v, "\r\n") {
					return nil, Invalid("headers", "invalid_value")
				}
				out.Add(name, v)
			}
		}
	}
	for name, value := range set {
		out.Set(name, value)
	}
	for _, name := range remove {
		out.Del(name)
	}
	switch protocol {
	case Messages:
		if out.Get("Anthropic-Version") == "" {
			out.Set("Anthropic-Version", "2023-06-01")
		}
		out.Set("X-Api-Key", credential)
	case Gemini:
		out.Set("X-Goog-Api-Key", credential)
	case Chat, Responses:
		out.Set("Authorization", "Bearer "+credential)
	default:
		return nil, Invalid("protocol", "unsupported")
	}
	if channel.IPRewrite.Enabled {
		if ip := channel.IPRewrite.Bindings[keyID]; ip != "" {
			parsed, e := netip.ParseAddr(ip)
			if e != nil {
				return nil, Invalid("ip_binding", "invalid")
			}
			for _, h := range channel.IPRewrite.Headers {
				if !IsIPTarget(h) {
					return nil, Invalid("ip_headers", "invalid")
				}
				out.Set(h, parsed.Unmap().String())
			}
		}
	}
	return out, nil
}
