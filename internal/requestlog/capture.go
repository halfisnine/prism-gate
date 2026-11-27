// Package requestlog contains bounded snapshot collection and asynchronous logging.
package requestlog

import (
	"encoding/base64"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"
)

const BodyLimit = 32 << 10
const HeaderLimit = 8 << 10
const URLLimit = 8 << 10
const SnapshotLimit = 160 << 10

// Collector never retains more than its field limit, even for fragmented/binary input.
type Collector struct {
	limit   int
	raw     []byte
	total   int64
	missing bool
}

func NewCollector(limit int) *Collector {
	if limit < 0 {
		limit = 0
	}
	if limit > SnapshotLimit {
		limit = SnapshotLimit
	}
	return &Collector{limit: limit}
}
func (c *Collector) Write(raw []byte) (int, error) {
	c.total += int64(len(raw))
	n := c.limit - len(c.raw)
	if n > len(raw) {
		n = len(raw)
	}
	c.raw = append(c.raw, raw[:n]...)
	return len(raw), nil
}
func (c *Collector) Fragment() domain.LogFragment { return fragment(c.raw, c.total, c.missing) }
func fragment(raw []byte, total int64, missing bool) domain.LogFragment {
	return domain.LogFragment{Base64: base64.StdEncoding.EncodeToString(raw), OriginalBytes: total, CapturedBytes: len(raw), Truncated: int64(len(raw)) < total, Missing: missing, UTF8: utf8.Valid(raw), JSON: utf8.Valid(raw) && json.Valid(raw)}
}

type Builder struct {
	snapshot  domain.FailureSnapshot
	remaining int
}

func NewBuilder(id, request string, attempt int, kind string) *Builder {
	return &Builder{snapshot: domain.FailureSnapshot{ID: id, RequestID: request, Attempt: attempt, Kind: kind, Fields: map[string]domain.LogFragment{}}, remaining: SnapshotLimit}
}
func (b *Builder) Add(name string, raw []byte, total int64, missing bool, limit int) {
	if total < int64(len(raw)) {
		total = int64(len(raw))
	}
	if limit > b.remaining {
		limit = b.remaining
	}
	if len(raw) > limit {
		raw = raw[:limit]
	}
	b.snapshot.Fields[name] = fragment(raw, total, missing)
	b.remaining -= len(raw)
	b.snapshot.PayloadBytes += len(raw)
}

// Header values are retained verbatim in deterministic name order; no credential filtering.
func (b *Builder) Headers(name string, h http.Header, total int64, missing bool) {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	c := NewCollector(HeaderLimit)
	for _, k := range keys {
		for _, v := range h[k] {
			_, _ = c.Write([]byte(k + ": " + v + "\r\n"))
		}
	}
	if total < c.total {
		total = c.total
	}
	b.Add(name, c.raw, total, missing, HeaderLimit)
}
func (b *Builder) Finish() domain.FailureSnapshot { return b.snapshot }
func HeaderBytes(h http.Header) int64 {
	var n int64
	for k, vs := range h {
		for _, v := range vs {
			n += int64(len(k) + len(v) + 4)
		}
	}
	return n
}
func URL(r *http.Request) string {
	if r.URL.IsAbs() {
		return r.URL.String()
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + r.URL.RequestURI()
}
func CaptureText(f domain.LogFragment) string {
	raw, _ := base64.StdEncoding.DecodeString(f.Base64)
	return strings.ToValidUTF8(string(raw), "�")
}
