package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
)

type QualitySource struct {
	Enabled     bool     `json:"enabled"`
	Format      string   `json:"format"`
	URL         string   `json:"url"`
	Hours       int      `json:"hours"`
	Auth        string   `json:"auth"`
	SecretRef   string   `json:"secret_ref,omitempty"`
	HeaderNames []string `json:"header_names,omitempty"`
}
type QualitySourceWrite struct {
	DraftRevision DraftRevision      `json:"draft_revision"`
	Source        QualitySource      `json:"source"`
	Headers       map[string]*string `json:"headers,omitempty"`
	ClearHeaders  bool               `json:"clear_headers,omitempty"`
}
type QualityFetchRequest struct {
	DraftRevision DraftRevision       `json:"draft_revision"`
	Hours         int                 `json:"hours,omitempty"`
	Candidate     *QualitySourceWrite `json:"candidate,omitempty"`
}

// QualityDetailTestRequest reads details with the same unsaved source used by
// a successful summary test. It never writes configuration or snapshots.
type QualityDetailTestRequest struct {
	DraftRevision DraftRevision       `json:"draft_revision"`
	Hours         int                 `json:"hours,omitempty"`
	Model         string              `json:"model"`
	Candidate     *QualitySourceWrite `json:"candidate,omitempty"`
}
type QualityMetrics struct {
	SuccessRate  *float64 `json:"success_rate"`
	AvgLatencyMS *float64 `json:"avg_latency_ms"`
	AvgTPS       *float64 `json:"avg_tps"`
	AvgTTFTMS    *float64 `json:"avg_ttft_ms"`
}
type QualityPoint struct {
	TS int64 `json:"ts"`
	QualityMetrics
}
type QualityModel struct {
	ModelName string `json:"model_name"`
	QualityMetrics
	RecentSuccessRates  []*float64     `json:"recent_success_rates,omitempty"`
	RecentSuccessSeries []QualityPoint `json:"recent_success_series,omitempty"`
}
type QualityResult struct {
	FetchedAt   string         `json:"fetched_at"`
	Hours       int            `json:"hours"`
	WindowStart *int64         `json:"window_start,omitempty"`
	WindowEnd   *int64         `json:"window_end,omitempty"`
	Models      []QualityModel `json:"models"`
}
type QualitySnapshot struct {
	Result        *QualityResult `json:"result"`
	LastAttemptAt string         `json:"last_attempt_at"`
	Error         string         `json:"error,omitempty"`
}
type QualityGroup struct {
	Group string `json:"group"`
	QualityMetrics
	Series []QualityPoint `json:"series"`
}
type QualityDetail struct {
	ModelName string          `json:"model_name"`
	Hours     int             `json:"hours"`
	FetchedAt string          `json:"fetched_at"`
	Summary   *QualityMetrics `json:"summary,omitempty"`
	Series    []QualityPoint  `json:"series,omitempty"`
	Groups    []QualityGroup  `json:"groups"`
}

func ValidQualityHours(h int) bool {
	switch h {
	case 1, 3, 6, 12, 24, 168:
		return true
	}
	return false
}
func SameOrigin(a, b string) bool {
	x, e := url.Parse(a)
	if e != nil {
		return false
	}
	y, e := url.Parse(b)
	if e != nil || x.Host == "" || y.Host == "" {
		return false
	}
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return strings.EqualFold(x.Scheme, y.Scheme) && strings.EqualFold(x.Hostname(), y.Hostname()) && port(x) == port(y)
}
func (s QualitySource) Validate() error {
	if s.Format != "newapi_perf" || !ValidQualityHours(s.Hours) || (s.Auth != "none" && s.Auth != "pricing" && s.Auth != "custom") {
		return Invalid("quality_source", "invalid_source_or_range")
	}
	u, e := url.Parse(s.URL)
	if e != nil || len(s.URL) > 2048 || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" || u.RawQuery != "" || strings.ContainsAny(s.URL, "\r\n\t ") {
		return Invalid("quality_source", "invalid_url")
	}
	if !strings.HasSuffix(u.Path, "/api/perf-metrics/summary") {
		return Invalid("quality_source", "invalid_summary_path")
	}
	return nil
}
func QualityFingerprint(ch Channel) string {
	if ch.QualitySource == nil {
		return ""
	}
	// Bind inherited authentication to its actual origin/ref, not unrelated prices.
	v := struct {
		Source                 *QualitySource
		PricingURL, PricingRef string
		Adapter                Adapter
	}{Source: ch.QualitySource, Adapter: ch.Adapter}
	if ch.QualitySource.Auth == "pricing" && ch.PricingSource != nil {
		v.PricingURL = ch.PricingSource.URL
		v.PricingRef = ch.PricingSource.SecretRef
	}
	raw, _ := json.Marshal(v)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

// PrepareQualitySource ignores client supplied secret references and metadata.
func PrepareQualitySource(ch Channel, req QualitySourceWrite) (QualitySource, error) {
	s := req.Source
	s.SecretRef = ""
	s.HeaderNames = nil
	if s.Format == "" {
		s.Format = "newapi_perf"
	}
	if s.Hours == 0 {
		s.Hours = 24
	}
	if s.Auth == "" {
		s.Auth = "none"
	}
	if s.URL == "" {
		u, e := url.Parse(ch.BaseURL)
		if e != nil {
			return s, Invalid("quality_source", "invalid_url")
		}
		u.Path = "/api/perf-metrics/summary"
		u.RawQuery = ""
		u.Fragment = ""
		s.URL = u.String()
	}
	if e := s.Validate(); e != nil {
		return s, e
	}
	if ch.Adapter != NewAPI && s.Enabled {
		return s, Invalid("quality_source", "unsupported_adapter")
	}
	if s.Auth == "pricing" && (ch.PricingSource == nil || !SameOrigin(s.URL, ch.PricingSource.URL)) {
		return s, Invalid("quality_source", "pricing_auth_requires_same_origin")
	}
	if s.Auth != "custom" && len(req.Headers) > 0 {
		return s, Invalid("quality_headers", "custom_auth_required")
	}
	if old := ch.QualitySource; old != nil && s.Auth == "custom" && old.Auth == "custom" && !req.ClearHeaders {
		if old.SecretRef != "" && !SameOrigin(s.URL, old.URL) {
			return s, Invalid("quality_headers", "clear_for_new_origin")
		}
		s.SecretRef = old.SecretRef
		s.HeaderNames = old.HeaderNames
	}
	return s, nil
}
