package adapter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

type toolRoundTrip func(*http.Request) (*http.Response, error)

func (f toolRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestToolsDeadlinesCancellationAndLimits(t *testing.T) {
	for _, discovery := range []bool{true, false} {
		t.Run(fmt.Sprint(discovery), func(t *testing.T) {
			c := NewToolClient()
			defer c.Close()
			maximum := ProbeTimeout
			if discovery {
				maximum = DiscoveryTimeout
			}
			observed := false
			c.client.Transport = toolRoundTrip(func(r *http.Request) (*http.Response, error) {
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) > maximum {
					t.Errorf("missing total deadline: %v", deadline)
				}
				observed = true
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[]}`)), Header: make(http.Header)}, nil
			})
			ch := domain.Channel{Adapter: domain.NewAPI, BaseURL: "https://example.test"}
			if discovery {
				_, _, err := c.Discover(context.Background(), ch, domain.Chat, "id", "secret")
				if err != nil {
					t.Fatal(err)
				}
			} else {
				_, err := c.Probe(context.Background(), ch, domain.Chat, "id", "secret", "m")
				if err != nil {
					t.Fatal(err)
				}
			}
			if !observed {
				t.Fatal("no request")
			}
			c.client.Transport = toolRoundTrip(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
			defer cancel()
			if discovery {
				_, _, err := c.Discover(ctx, ch, domain.Chat, "id", "secret")
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal(err)
				}
			} else {
				r, err := c.Probe(ctx, ch, domain.Chat, "id", "secret", "m")
				if err != nil || r.Category != "timeout" || r.Success {
					t.Fatalf("%+v %v", r, err)
				}
			}
		})
	}
}
func TestToolsNativePagesUnsupportedAndProbeBounds(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Messages, domain.Gemini} {
		t.Run(string(p), func(t *testing.T) {
			count := 0
			downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count++
				w.Header().Set("Content-Type", "application/json")
				if p == domain.Messages {
					if count == 1 {
						fmt.Fprint(w, `{"data":[{"id":"a","supported_endpoint_types":["anthropic"]}],"has_more":true,"last_id":"a"}`)
					} else {
						if r.URL.Query().Get("after_id") != "a" {
							t.Error("missing native after_id")
						}
						fmt.Fprint(w, `{"data":[{"id":"b"}],"has_more":false}`)
					}
				} else {
					if count == 1 {
						fmt.Fprint(w, `{"models":[{"name":"models/a","supportedGenerationMethods":["generateContent"]}],"nextPageToken":"native"}`)
					} else {
						if r.URL.Query().Get("pageToken") != "native" {
							t.Error("missing native page token")
						}
						fmt.Fprint(w, `{"models":[{"name":"models/b","supportedGenerationMethods":["generateContent"]}]}`)
					}
				}
			}))
			defer downstream.Close()
			c := NewToolClient()
			defer c.Close()
			ch := domain.Channel{Adapter: domain.NewAPI, BaseURL: downstream.URL}
			items, truncated, err := c.Discover(context.Background(), ch, p, "id", "secret")
			if err != nil || truncated || len(items) != 2 || count != 2 || !items[0].ReportedCapabilities {
				t.Fatalf("%+v %v %v", items, truncated, err)
			}
			ch.Adapter = domain.Compatible
			if _, _, err = c.Discover(context.Background(), ch, p, "id", "secret"); !errors.Is(err, ErrUnsupported) {
				t.Fatal(err)
			}
			if _, err = c.Probe(context.Background(), ch, p, "id", "secret", "m"); !errors.Is(err, ErrUnsupported) {
				t.Fatal(err)
			}
			if count != 2 {
				t.Fatal("unsupported must not call downstream")
			}
		})
	}
	for _, body := range []string{`{"data":[],"has_more":true}`, `{"data":[],"has_more":true,"last_id":"loop"}`} {
		downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		c := NewToolClient()
		_, _, err := c.Discover(context.Background(), domain.Channel{Adapter: domain.NewAPI, BaseURL: downstream.URL}, domain.Messages, "id", "secret")
		c.Close()
		downstream.Close()
		if !errors.Is(err, ErrDiscovery) {
			t.Fatalf("malformed pagination accepted: %v", err)
		}
	}
	calls := 0
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(400)
			fmt.Fprint(w, strings.Repeat("x", 40<<10))
		} else {
			w.Header().Set("Location", "/target")
			w.WriteHeader(307)
			fmt.Fprint(w, "redirect-body")
		}
	}))
	defer downstream.Close()
	c := NewToolClient()
	defer c.Close()
	ch := domain.Channel{Adapter: domain.NewAPI, BaseURL: downstream.URL}
	result, err := c.Probe(context.Background(), ch, domain.Chat, "id", "secret", "m")
	if err != nil || result.Success || !result.Truncated || len(result.ErrorBody) != 32<<10 || result.Category != "response_limit" {
		t.Fatalf("%+v %v", result, err)
	}
	result, err = c.Probe(context.Background(), ch, domain.Chat, "id", "secret", "m")
	if err != nil || result.Success || result.Status != 307 || result.ErrorBody != "redirect-body" || calls != 2 {
		t.Fatalf("%+v %v calls=%d", result, err, calls)
	}
}
