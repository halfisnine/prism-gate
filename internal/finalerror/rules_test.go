package finalerror

import (
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func rule(id string, m domain.ErrorMatch) domain.ErrorRule {
	return domain.ErrorRule{ID: id, Name: id, Enabled: true, Source: "downstream", Match: m, Response: domain.RuleResponse{Message: id + " response"}}
}
func disabled() []domain.ErrorRule {
	r := domain.DefaultErrorRules()
	for i := range r {
		r[i].Enabled = false
	}
	return r
}
func TestFinalRulesANDWithinColumnsORPriorityAndRawValues(t *testing.T) {
	e := Error{Source: "downstream", Category: "model", Status: 404, Code: "ModelGone", Body: `{"error":{"message":"MODEL Missing 原始$0.12","code":"ModelGone"}}`}
	channel := []domain.ErrorRule{rule("off", domain.ErrorMatch{Statuses: []int{404}}), rule("all", domain.ErrorMatch{Category: "model", Statuses: []int{403, 404}, Codes: []string{"other", "ModelGone"}, Contains: []string{"nope", "model missing"}})}
	channel[0].Enabled = false
	global := append(disabled(), rule("global", domain.ErrorMatch{Statuses: []int{404}}))
	r := Resolve(domain.Chat, e, global, channel, nil)
	if r.RuleID != "all" || r.Origin != "channel" || r.Status != 503 {
		t.Fatal(r)
	}
	original := e
	for _, change := range []func(*Error){func(e *Error) { e.Code = "modelgone" }, func(e *Error) { e.Category = "other" }, func(e *Error) { e.Status = 503 }, func(e *Error) { e.Code = "" }, func(e *Error) { e.Body = "different" }} {
		e = original
		change(&e)
		r = Resolve(domain.Chat, e, global, channel, nil)
		if r.RuleID == "all" {
			t.Fatal("AND ignored", e, r)
		}
	}
	if !reflect.DeepEqual(original, Error{Source: "downstream", Category: "model", Status: 404, Code: "ModelGone", Body: `{"error":{"message":"MODEL Missing 原始$0.12","code":"ModelGone"}}`}) {
		t.Fatal("mutated source")
	}
}
func TestQuotaOverrideAndDisabledExceptions(t *testing.T) {
	global := domain.DefaultErrorRules()
	channel := []domain.ErrorRule{rule("catch", domain.ErrorMatch{Statuses: []int{403}})}
	e := Error{Source: "downstream", Category: "quota", Status: 403, Body: `{"error":{"message":"余额不足 $0.12"}}`}
	r := Resolve(domain.Chat, e, global, channel, &domain.QuotaResponse{Enabled: true, Message: "channel message"})
	if r.Origin != "channel_override" || !strings.Contains(r.Body, "channel message") {
		t.Fatal(r)
	}
	for _, off := range []bool{false, true} {
		g := append([]domain.ErrorRule(nil), global...)
		var q *domain.QuotaResponse
		if off {
			g[0].Enabled = false
		} else {
			q = &domain.QuotaResponse{Enabled: false}
		}
		r = Resolve(domain.Chat, e, g, channel, q)
		if r.RuleID != "" || r.Status != 403 || !r.Passthrough || r.Body != e.Body {
			t.Fatal("disabled did not bypass all", r)
		}
	}
	r = Resolve(domain.Chat, e, global, channel, nil)
	if r.RuleID != "catch" {
		t.Fatal("channel precedence", r)
	}
	e.Category = "auth"
	r = Resolve(domain.Chat, e, global, channel, &domain.QuotaResponse{Enabled: false})
	if r.RuleID != "catch" {
		t.Fatal("nonquota disabled", r)
	}
}
func TestUTF8MatchWindowAndFourProtocolFallback(t *testing.T) {
	global := disabled()
	global = append(global, rule("keyword", domain.ErrorMatch{Contains: []string{"尾词"}}))
	e := Error{Source: "downstream", Category: "other", Status: 500, Body: strings.Repeat("x", MatchBytes-1) + "中尾词"}
	r := Resolve(domain.Chat, e, global, nil, nil)
	if r.RuleID != "" || !r.MatchBodyTruncated {
		t.Fatal(r)
	}
	p, tr := Prefix(e.Body, MatchBytes)
	if !tr || !utf8.ValidString(p) || len(p) != MatchBytes-1 {
		t.Fatal(len(p), tr)
	}
	p, tr = Prefix(string([]byte{'a', 0xff, 'z'}), MatchBytes)
	if p != "a" || !tr {
		t.Fatal("invalid UTF8 prefix", p, tr)
	}
	for _, proto := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		e = Error{Source: "downstream", Category: "quota", Status: 403, Body: "secret raw $0.12"}
		r = Resolve(proto, e, domain.DefaultErrorRules(), nil, nil)
		if r.Status != 503 || !json.Valid([]byte(r.Body)) || !strings.Contains(r.Body, "quota_exhausted") {
			t.Fatal(proto, r)
		}
		if proto == domain.Messages && !strings.Contains(r.Body, `"type":"error"`) {
			t.Fatal(r)
		}
		if proto == domain.Gemini && !strings.Contains(r.Body, `"status":"UNAVAILABLE"`) {
			t.Fatal(r)
		}
		native := Envelope(proto, "test", "original $0.12")
		e = Error{Source: "downstream", Category: "other", Status: 418, Body: native}
		r = Resolve(proto, e, disabled(), nil, nil)
		if !r.Passthrough || r.Body != native || r.Status != 418 {
			t.Fatal(proto, r)
		}
		e.Body = "not JSON $0.12"
		r = Resolve(proto, e, disabled(), nil, nil)
		if r.Passthrough || r.Status != 418 || !strings.Contains(r.Body, "not JSON $0.12") || !json.Valid([]byte(r.Body)) {
			t.Fatal(proto, r)
		}
		e = Error{Source: "local", LocalReason: "total_timeout"}
		r = Resolve(proto, e, disabled(), nil, nil)
		if r.Status != 504 || !strings.Contains(r.Body, "gateway_total_timeout") {
			t.Fatal(proto, r)
		}
		if proto == domain.Gemini && !strings.Contains(r.Body, `"code":504`) {
			t.Fatal(r)
		}
	}
}
func TestNativeLargeErrorAndMalformedAreBounded(t *testing.T) {
	raw := `{"error":{"message":"` + strings.Repeat("x", 2<<20) + `"},"extra":{"arbitrary":[1,true]}}`
	if !NativeError(domain.Chat, raw) {
		t.Fatal("valid large native error rejected")
	}
	for _, s := range []string{`{"error":null}`, `{"error":{"message":2}}`, `{"error":{"message":"yes"},"error":{"message":"no"}}`, `{"error":{"message":"partial"}`, `{"choices":[]}`} {
		if NativeError(domain.Chat, s) {
			t.Fatal(s)
		}
	}
	r := Resolve(domain.Chat, Error{Source: "downstream", Category: "other", Status: 500, Body: strings.Repeat("z", 2<<20)}, disabled(), nil, nil)
	if len(r.Body) > RecordBytes+256 || !r.MatchBodyTruncated || !json.Valid([]byte(r.Body)) {
		t.Fatal(len(r.Body), r.MatchBodyTruncated)
	}
}

func TestInboundAndAssociationErrorsStayOutsideMapping(t *testing.T) {
	for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
		for _, source := range []string{"inbound", "association"} {
			e := Error{Source: source, Category: "auth", Status: 409, Body: `{"error":{"message":"原始关联冲突"}}`}
			r := Resolve(p, e, domain.DefaultErrorRules(), nil, nil)
			if r.RuleID != "" || r.Status != 409 || r.Body != e.Body || r.Reason != "outside_scope" {
				t.Fatal(p, r)
			}
		}
	}
}
func FuzzNativeErrorNeverPanics(f *testing.F) {
	for _, s := range []string{`{"error":{"message":"x"}}`, `{"error":null}`, `{"response":{"error":{"message":"x"}}}`, `{"type":"error","error":{"type":"api_error","message":"x"}}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 65536 {
			t.Skip()
		}
		for _, p := range []domain.Protocol{domain.Chat, domain.Responses, domain.Messages, domain.Gemini} {
			if NativeError(p, s) && !json.Valid([]byte(s)) {
				t.Fatal("accepted invalid JSON")
			}
		}
	})
}
