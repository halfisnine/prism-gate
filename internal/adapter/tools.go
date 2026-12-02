package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

const DiscoveryTimeout = 30 * time.Second
const ProbeTimeout = 60 * time.Second

var ErrUnsupported = errors.New("adapter capability unsupported")
var ErrDiscovery = errors.New("downstream discovery failed")
var ErrToolAuthorization = errors.New("downstream tool authorization unavailable")

type toolAuthorizationKey struct{}

// WithToolAuthorization carries a per-operation check, avoiding mutable shared
// client state. Discover invokes it for every page immediately before HTTP IO.
func WithToolAuthorization(ctx context.Context, check func(context.Context) error) context.Context {
	return context.WithValue(ctx, toolAuthorizationKey{}, check)
}

// ToolClient is separate from inference admission/statistics and has no retries.
type ToolClient struct {
	client    *http.Client
	transport *http.Transport
}

func NewToolClient() *ToolClient {
	tr := &http.Transport{Proxy: nil, MaxIdleConns: 4, MaxIdleConnsPerHost: 1, MaxConnsPerHost: 2, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 20 * time.Second, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true, IdleConnTimeout: 30 * time.Second}
	return &ToolClient{&http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, tr}
}
func (c *ToolClient) Close() { c.transport.CloseIdleConnections() }
func toolURL(ch domain.Channel, p domain.Protocol, model string, discovery bool) (string, error) {
	if ch.Adapter != domain.NewAPI && ch.Adapter != domain.Sub2API && ch.Adapter != domain.Compatible {
		return "", ErrUnsupported
	}
	if p != domain.Chat && p != domain.Responses && p != domain.Messages && p != domain.Gemini {
		return "", ErrUnsupported
	}
	// Compatible is the standard OpenAI adapter, not a claim of native vendor discovery.
	if ch.Adapter == domain.Compatible && p != domain.Chat && p != domain.Responses {
		return "", ErrUnsupported
	}
	u, err := url.Parse(ch.BaseURL)
	if err != nil {
		return "", ErrDiscovery
	}
	path := strings.TrimRight(u.Path, "/")
	version := "/v1"
	if p == domain.Gemini {
		version = "/v1beta"
	}
	if !strings.HasSuffix(path, version) {
		path += version
	}
	endpoint := "/models"
	if !discovery {
		switch p {
		case domain.Chat:
			endpoint = "/chat/completions"
		case domain.Responses:
			endpoint = "/responses"
		case domain.Messages:
			endpoint = "/messages"
		case domain.Gemini:
			if strings.ContainsAny(model, "/:?#\\") {
				return "", ErrUnsupported
			}
			endpoint = "/models/" + model + ":generateContent"
		}
	}
	u.Path = path + endpoint
	u.RawPath = ""
	q := u.Query()
	q.Del("key")
	u.RawQuery = q.Encode()
	return u.String(), nil
}
func (c *ToolClient) do(ctx context.Context, ch domain.Channel, p domain.Protocol, keyID, secret, model string, discovery bool, token string) (*http.Response, error) {
	endpoint, err := toolURL(ch, p, model, discovery)
	if err != nil {
		return nil, err
	}
	var body []byte
	method := "GET"
	if !discovery {
		method = "POST"
		if options, ok := ctx.Value(probeOptionsKey{}).(*ProbeTrace); ok {
			if options.Messages != nil {
				body, err = ConversationBody(p, model, options.Messages, options.Maximum, options.Stream)
			} else {
				body, err = TestBody(p, model, options.Prompt, options.Maximum)
			}
			if options.Stream && p == domain.Gemini {
				endpoint = strings.TrimSuffix(endpoint, ":generateContent") + ":streamGenerateContent"
			}
		} else {
			body, err = TestBody(p, model, "Reply OK.", 16)
		}
		if err != nil {
			return nil, err
		}
	}
	u, _ := url.Parse(endpoint)
	q := u.Query()
	if options, ok := ctx.Value(probeOptionsKey{}).(*ProbeTrace); ok && options.Stream && p == domain.Gemini {
		q.Set("alt", "sse")
	}
	if discovery {
		if p == domain.Gemini {
			q.Set("pageSize", "1000")
			if token != "" {
				q.Set("pageToken", token)
			}
		} else if p == domain.Messages {
			q.Set("limit", "1000")
			if token != "" {
				q.Set("after_id", token)
			}
		}
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil
	incoming := http.Header{}
	if p == domain.Messages {
		incoming.Set("Anthropic-Version", "2023-06-01")
	}
	req.Header, err = domain.CompileHeaders(p, incoming, ch, secret, keyID)
	if err != nil {
		return nil, err
	}
	if check, ok := ctx.Value(toolAuthorizationKey{}).(func(context.Context) error); ok {
		if err = check(ctx); err != nil {
			return nil, errors.Join(ErrToolAuthorization, err)
		}
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return nil, context.DeadlineExceeded
	}
	if trace, ok := ctx.Value(probeOptionsKey{}).(*ProbeTrace); ok {
		trace.URL = req.URL.String()
		trace.Headers = req.Header.Clone()
		trace.Headers.Set("Host", req.URL.Host)
		trace.Headers.Set("Content-Length", fmt.Sprint(len(body)))
		trace.Body = body
		trace.Sent = true
	}
	return c.client.Do(req)
}
func (c *ToolClient) Discover(ctx context.Context, ch domain.Channel, p domain.Protocol, keyID, secret string) ([]domain.DiscoveredModel, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, DiscoveryTimeout)
	defer cancel()
	out := []domain.DiscoveredModel{}
	seen := map[string]bool{}
	token := ""
	tokens := map[string]bool{}
	remaining := int64(2 << 20)
	for page := 0; page < 20; page++ {
		response, err := c.do(ctx, ch, p, keyID, secret, "", true, token)
		if err != nil {
			return nil, false, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, remaining+1))
		response.Body.Close()
		if readErr != nil || int64(len(raw)) > remaining {
			return nil, false, ErrDiscovery
		}
		remaining -= int64(len(raw))
		if response.StatusCode == 404 || response.StatusCode == 405 || response.StatusCode == 501 {
			return nil, false, ErrUnsupported
		}
		if response.StatusCode != 200 {
			return nil, false, ErrDiscovery
		}
		var body struct {
			Data []struct {
				ID        string   `json:"id"`
				Endpoints []string `json:"supported_endpoint_types"`
			} `json:"data"`
			Models []struct {
				Name    string   `json:"name"`
				Methods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
			NextPage string `json:"nextPageToken"`
			HasMore  bool   `json:"has_more"`
			LastID   string `json:"last_id"`
		}
		if json.Unmarshal(raw, &body) != nil {
			return nil, false, ErrDiscovery
		}
		if p == domain.Gemini && body.Models == nil || p != domain.Gemini && body.Data == nil {
			return nil, false, ErrDiscovery
		}
		entries := []domain.DiscoveredModel{}
		for _, m := range body.Data {
			ps := []domain.Protocol{}
			for _, ep := range m.Endpoints {
				switch ep {
				case "openai":
					ps = append(ps, domain.Chat)
				case "openai-response":
					ps = append(ps, domain.Responses)
				case "anthropic":
					ps = append(ps, domain.Messages)
				case "gemini":
					ps = append(ps, domain.Gemini)
				}
			}
			reported := len(ps) > 0
			if !reported {
				ps = []domain.Protocol{p}
			}
			entries = append(entries, domain.DiscoveredModel{Name: m.ID, Protocols: ps, ReportedCapabilities: reported})
		}
		if p == domain.Gemini {
			entries = nil
			for _, m := range body.Models {
				generate := false
				for _, method := range m.Methods {
					if method == "generateContent" {
						generate = true
					}
				}
				if generate {
					entries = append(entries, domain.DiscoveredModel{Name: strings.TrimPrefix(m.Name, "models/"), Protocols: []domain.Protocol{domain.Gemini}, ReportedCapabilities: true})
				}
			}
		}
		for _, m := range entries {
			if !domain.ValidName(m.Name, 200) || seen[m.Name] {
				continue
			}
			seen[m.Name] = true
			if len(out) >= 2000 {
				return out, true, nil
			}
			out = append(out, m)
		}
		next := ""
		if p == domain.Gemini {
			next = body.NextPage
		} else if p == domain.Messages && body.HasMore {
			next = body.LastID
			if next == "" {
				return nil, false, ErrDiscovery
			}
		}
		if next == "" {
			sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
			return out, false, nil
		}
		if len(next) > 4096 || tokens[next] {
			return nil, false, ErrDiscovery
		}
		tokens[next] = true
		token = next
	}
	return out, true, nil
}
func (c *ToolClient) Probe(ctx context.Context, ch domain.Channel, p domain.Protocol, keyID, secret, model string) (domain.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	started := time.Now()
	out := domain.ProbeResult{}
	response, err := c.do(ctx, ch, p, keyID, secret, model, false, "")
	out.DurationMS = time.Since(started).Milliseconds()
	if err != nil {
		if errors.Is(err, ErrUnsupported) || errors.Is(err, ErrToolAuthorization) {
			return out, err
		}
		out.Category = "transport_error"
		out.ErrorBody = err.Error()
		if len(out.ErrorBody) > 4096 {
			out.ErrorBody = out.ErrorBody[:4096]
			out.Truncated = true
		}
		if ctx.Err() != nil {
			out.Category = "timeout"
		}
		return out, nil
	}
	defer response.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, (32<<10)+1))
	out.DurationMS = time.Since(started).Milliseconds()
	out.Status = response.StatusCode
	if trace, ok := ctx.Value(probeOptionsKey{}).(*ProbeTrace); ok {
		trace.ResponseHeaders = response.Header.Clone()
		trace.ResponseBytes = int64(len(raw))
		trace.Raw = append([]byte(nil), raw...)
	}
	out.Truncated = len(raw) > 32<<10
	if out.Truncated {
		raw = raw[:32<<10]
	}
	rules, _ := domain.CompileQuotaRules(ch.QuotaRules)
	classification := Classify(ch.Adapter, response.StatusCode, raw, rules)
	if trace, ok := ctx.Value(probeOptionsKey{}).(*ProbeTrace); ok {
		trace.Classification = classification
	}
	out.Category = classification.Category
	out.Success = readErr == nil && !out.Truncated && response.StatusCode >= 200 && response.StatusCode < 300 && classification.Category == "success"
	if !out.Success {
		out.ErrorBody = string(raw)
		if readErr != nil {
			out.Category = "read_error"
		}
		if out.Truncated {
			out.Category = "response_limit"
		}
	}
	described := DescribeProbe(p, out.Status, raw, out.Truncated)
	out.ResponseBody, out.Text, out.Reasoning, out.Warning, out.ResponseValid, out.Usage = described.ResponseBody, described.Text, described.Reasoning, described.Warning, described.ResponseValid, described.Usage
	if out.Success && !described.Success {
		out.Success = false
		out.Category = described.Category
		out.ErrorBody = string(raw)
	}
	return out, nil
}

// ProbeTrace holds only one bounded management call; never shared between requests.
type probeOptionsKey struct{}
type ProbeTrace struct {
	Messages                 []domain.ProbeMessage
	Stream                   bool
	Classification           Classification
	Prompt                   string
	Maximum                  int
	URL                      string
	Headers, ResponseHeaders http.Header
	Body, Raw                []byte
	ResponseBytes            int64
	Sent                     bool
}

func (c *ToolClient) ProbeDetailed(ctx context.Context, ch domain.Channel, p domain.Protocol, keyID, secret, model, prompt string, maximum int) (domain.ProbeResult, ProbeTrace, error) {
	trace := ProbeTrace{Prompt: prompt, Maximum: maximum}
	result, err := c.Probe(context.WithValue(ctx, probeOptionsKey{}, &trace), ch, p, keyID, secret, model)
	return result, trace, err
}
