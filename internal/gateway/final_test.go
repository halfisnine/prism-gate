package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func (f *engineFixture) rules(global, channel []domain.ErrorRule, q *domain.QuotaResponse) {
	f.t.Helper()
	in := f.channelInput()
	in.ErrorRules = channel
	in.QuotaErrorResponse = q
	f.changeChannel(in)
	d, _ := f.repo.Draft(context.Background())
	_, err := f.repo.MutateDraft(context.Background(), d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.ErrorRules = global
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.publish()
}
func TestFinalErrorOnlyUsesLastDownstreamAttemptAndKeepsRawRecord(t *testing.T) {
	var calls atomic.Int32
	const modelError = `{"error":{"code":"model_not_found","message":"original model fault $0.12"}}`
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			writeQuota(w, walletError)
			return
		}
		w.WriteHeader(404)
		_, _ = io.WriteString(w, modelError)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	f.rules(domain.DefaultErrorRules(), nil, nil)
	status, raw, m := f.call(`{"model":"public-a","private":"request-body"}`, http.Header{"Authorization": {"Bearer raw-auth"}})
	if status != 503 || m.Attempts != 2 || calls.Load() != 2 || !strings.Contains(string(raw), "当前模型暂不可用") || m.Final == nil {
		t.Fatal(status, string(raw), m)
	}
	record := m.Final
	if record.Error.Source != "downstream" || record.Error.Attempt != 2 || record.Error.Code != "model_not_found" || record.Error.Body != modelError || record.Response.RuleID != "model_code" || record.RequestHeaders.Get("Authorization") != "Bearer raw-auth" || record.DownstreamHeaders.Get("Authorization") != "Bearer downstream-b" || !strings.Contains(string(record.RequestBody), "request-body") || record.Version != m.Version {
		t.Fatal(record)
	}
	// A later publication never recomputes the retained record.
	before, _ := json.Marshal(record)
	rules := domain.DefaultErrorRules()
	rules[2].Response.Message = "new message"
	f.rules(rules, nil, nil)
	after, _ := json.Marshal(record)
	if string(before) != string(after) {
		t.Fatal("history mutated")
	}
	assertReleased(t, f)
}
func TestFinalQuotaExhaustionAndInitialEmptyPoolHaveDistinctSources(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeQuota(w, walletError) }))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	f.rules(domain.DefaultErrorRules(), nil, nil)
	status, raw, m := f.call(`{"model":"public-a"}`, nil)
	if status != 503 || m.Attempts != 2 || m.Final.Error.Source != "downstream" || m.Final.Error.Category != "quota" || m.Final.Response.RuleID != "builtin_quota" || !strings.Contains(string(raw), "quota_exhausted") {
		t.Fatal(status, string(raw), m)
	}
	status, _, m = f.call(`{"model":"public-a"}`, nil)
	if status != 503 || m.Attempts != 0 || m.Final.Error.Source != "local" || m.Final.Error.LocalReason != "no_available_key" || m.Final.Response.RuleID != "no_keys" {
		t.Fatal(m)
	}
	assertReleased(t, f)
}
func TestFinalQuotaOverrideAndClosedRawFallbackThroughHTTP(t *testing.T) {
	for _, mode := range []string{"channel_override", "channel_off", "global_off", "inherit"} {
		t.Run(mode, func(t *testing.T) {
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeQuota(w, walletError) }))
			defer down.Close()
			f := setupEngine(t, down.URL, nil)
			rules := domain.DefaultErrorRules()
			var q *domain.QuotaResponse
			switch mode {
			case "channel_override":
				q = &domain.QuotaResponse{Enabled: true, Message: "专用欠费消息"}
			case "channel_off":
				q = &domain.QuotaResponse{Enabled: false}
			case "global_off":
				rules[0].Enabled = false
			}
			channel := []domain.ErrorRule{{ID: "generic403", Name: "普通403", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Statuses: []int{403}}, Response: domain.RuleResponse{Message: "通用403"}}}
			f.rules(rules, channel, q)
			status, raw, m := f.call(`{"model":"public-a"}`, nil)
			if mode == "channel_off" || mode == "global_off" {
				if status != 403 || withoutRequestID(t, string(raw), m.RequestID) != walletError || m.Final.Response.RuleID != "" {
					t.Fatal(status, string(raw), m.Final)
				}
			} else if status != 503 || mode == "channel_override" && m.Final.Response.Origin != "channel_override" || mode == "inherit" && m.Final.Response.RuleID != "generic403" {
				t.Fatal(status, string(raw), m.Final)
			}
			if m.Attempts != 2 {
				t.Fatal("rewrite affected retries", m)
			}
			assertReleased(t, f)
		})
	}
}
func TestFinalLocalDeadlineReplacesEarlierQuotaAndCanceledClientHasNoFinalRule(t *testing.T) {
	for _, clientCancel := range []bool{false, true} {
		t.Run(map[bool]string{false: "deadline", true: "client"}[clientCancel], func(t *testing.T) {
			var calls atomic.Int32
			bStarted := make(chan struct{})
			down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if calls.Add(1) == 1 {
					writeQuota(w, walletError)
					return
				}
				close(bStarted)
				<-r.Context().Done()
			}))
			defer down.Close()
			f := setupEngine(t, down.URL, func(c *bootstrap.Config) { c.Limits.MaxRequestDuration = 150 * time.Millisecond })
			f.rules(domain.DefaultErrorRules(), nil, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", f.server.URL, strings.NewReader(`{"model":"public-a"}`))
			done := make(chan struct{})
			go func() {
				res, err := f.server.Client().Do(req)
				if err == nil {
					_, _ = io.Copy(io.Discard, res.Body)
					res.Body.Close()
				}
				close(done)
			}()
			<-bStarted
			if clientCancel {
				cancel()
			}
			<-done
			m := <-f.events
			if clientCancel {
				if m.Final != nil || m.Reason != "client_canceled" {
					t.Fatal(m)
				}
			} else if m.Final == nil || m.Final.Error.Source != "local" || m.Final.Error.LocalReason != "total_timeout" || m.Final.Response.RuleID != "request_timeout" {
				t.Fatal(m)
			}
			if calls.Load() != 2 {
				t.Fatal(calls.Load())
			}
			assertReleased(t, f)
		})
	}
}
func TestFinalInboundValidationAndSuccessBypassRules(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"ok":true}`) }))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	rules := domain.DefaultErrorRules()
	rules = append(rules, domain.ErrorRule{ID: "bad_request", Name: "下游400", Enabled: true, Source: "downstream", Match: domain.ErrorMatch{Statuses: []int{400}}, Response: domain.RuleResponse{Message: "改写"}})
	f.rules(rules, nil, nil)
	for _, body := range []string{`{"model":"public-a"}`, `{"model":`} {
		status, _, m := f.call(body, nil)
		if status != 200 && status != 400 || m.Final != nil {
			t.Fatal(status, m)
		}
	}
}

func TestFinalLargeNativeErrorPassesFullBodyWithBoundedRecord(t *testing.T) {
	const size = 8 << 20
	prefix, suffix := `{"error":{"message":"`, `"}}`
	body := prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(500)
		_, _ = io.WriteString(w, body)
	}))
	defer down.Close()
	f := setupEngine(t, down.URL, nil)
	status, raw, m := f.call(`{"model":"public-a"}`, nil)
	if status != 500 || len(withoutRequestID(t, string(raw), m.RequestID)) != size || withoutRequestID(t, string(raw), m.RequestID) != body || m.Final == nil || !m.Final.Response.Passthrough || !m.Final.ResponseBodyTruncated || len(m.Final.Response.Body) > 64<<10 || len(m.Final.Error.Body) > 64<<10 {
		t.Fatal(status, len(raw), m)
	}
	assertReleased(t, f)
}

func TestFinalRawNonUTF8ErrorBytesArePreserved(t *testing.T) {
	for _, body := range [][]byte{{'a', 0xff, 'z'}, {0x1f, 0x8b, 8, 0, 0xff, 'z'}} {
		down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(500)
			_, _ = w.Write(body)
		}))
		f := setupEngine(t, down.URL, nil)
		_, _, m := f.call(`{"model":"public-a"}`, nil)
		if m.Final == nil || !bytes.Equal(m.Final.RawErrorBody, body) || m.Final.RawErrorBodyTruncated {
			t.Fatal(m.Final)
		}
		// JSON persistence retains raw bytes as base64 even though the text preview is a prefix.
		raw, _ := json.Marshal(m.Final)
		var restored FinalRecord
		if err := json.Unmarshal(raw, &restored); err != nil || !bytes.Equal(restored.RawErrorBody, body) {
			t.Fatal(err, restored)
		}
		down.Close()
	}
}
