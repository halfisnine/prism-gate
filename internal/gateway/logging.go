package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/jsonfield"
	"net/http"
	"net/url"
	"strconv"
)

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("cannot generate request ID")
	}
	return hex.EncodeToString(b[:])
}
func inboundURL(r *http.Request) string {
	if r.URL.IsAbs() {
		return r.URL.String()
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + r.URL.RequestURI()
}
func headerBytes(h http.Header) int64 {
	var n int64
	for k, vs := range h {
		for _, v := range vs {
			n += int64(len(k) + len(v) + 4)
		}
	}
	return n
}
func responseUsage(raw []byte) domain.LogUsage {
	var out domain.LogUsage
	if len(raw) > snapshotBodyLimit || !json.Valid(raw) {
		return out
	}
	node, ok := jsonfield.Field(raw, "usage")
	if !ok {
		return out
	}
	var u struct {
		Prompt     *int64 `json:"prompt_tokens"`
		Completion *int64 `json:"completion_tokens"`
		Input      *int64 `json:"input_tokens"`
		Output     *int64 `json:"output_tokens"`
		Details    struct {
			Cached *int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		InputDetails struct {
			Cached *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		Read  *int64 `json:"cache_read_input_tokens"`
		Write *int64 `json:"cache_creation_input_tokens"`
	}
	if json.Unmarshal(node, &u) != nil {
		return out
	}
	if u.Input == nil {
		u.Input = u.Prompt
	}
	if u.Output == nil {
		u.Output = u.Completion
	}
	if u.Read == nil {
		u.Read = u.Details.Cached
		if u.Read == nil {
			u.Read = u.InputDetails.Cached
		}
	}
	nonnegative := func(p *int64) *int64 {
		if p != nil && *p >= 0 && *p <= 1e12 {
			return p
		}
		return nil
	}
	return domain.LogUsage{Input: nonnegative(u.Input), Output: nonnegative(u.Output), CacheRead: nonnegative(u.Read), CacheWrite: nonnegative(u.Write)}
}

func inboundHeaders(r *http.Request) http.Header {
	h := r.Header.Clone()
	h.Set("Host", r.Host)
	if r.ContentLength >= 0 {
		h.Set("Content-Length", strconv.FormatInt(r.ContentLength, 10))
	}
	return h
}
func outboundHeaders(h http.Header, destination string, size int) http.Header {
	result := h.Clone()
	u, _ := url.Parse(destination)
	if u != nil {
		result.Set("Host", u.Host)
	}
	result.Set("Content-Length", strconv.Itoa(size))
	if _, ok := result["User-Agent"]; !ok {
		result.Set("User-Agent", "Go-http-client/1.1")
	}
	return result
}

func mergeUsage(dst *domain.LogUsage, src domain.LogUsage) {
	if src.Input != nil {
		dst.Input = src.Input
	}
	if src.Output != nil {
		dst.Output = src.Output
	}
	if src.CacheRead != nil {
		dst.CacheRead = src.CacheRead
	}
	if src.CacheWrite != nil {
		dst.CacheWrite = src.CacheWrite
	}
}
func responseUsageFor(p domain.Protocol, raw []byte) domain.LogUsage {
	if len(raw) > snapshotBodyLimit || !json.Valid(raw) {
		return domain.LogUsage{}
	}
	if p == domain.Messages || p == domain.Responses {
		field := "message"
		if p == domain.Responses {
			field = "response"
		}
		message, ok := jsonfield.Field(raw, field)
		if ok {
			raw = message
		}
	}
	if p != domain.Gemini {
		return responseUsage(raw)
	}
	node, ok := jsonfield.Field(raw, "usageMetadata")
	if !ok {
		return domain.LogUsage{}
	}
	var usage struct {
		Input  *int64 `json:"promptTokenCount"`
		Output *int64 `json:"candidatesTokenCount"`
		Cache  *int64 `json:"cachedContentTokenCount"`
	}
	if json.Unmarshal(node, &usage) != nil {
		return domain.LogUsage{}
	}
	valid := func(n *int64) *int64 {
		if n != nil && *n >= 0 && *n <= 1e12 {
			return n
		}
		return nil
	}
	return domain.LogUsage{Input: valid(usage.Input), Output: valid(usage.Output), CacheRead: valid(usage.Cache)}
}
