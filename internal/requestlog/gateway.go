package requestlog

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/gateway"
	"strconv"
	"time"
)

func (l *Logger) Request(m gateway.Metadata) {
	if m.Diagnostic != nil {
		l.SubmitDiagnostic(*m.Diagnostic)
	}
	result := "error"
	if m.Status > 0 && m.Status < 400 && m.Reason == "" {
		result = "success"
	}
	if m.Reason == "client_canceled" {
		result = "canceled"
	}
	if !m.Accepted {
		result = "rejected"
	}
	if m.Reason == "total_timeout" || m.Reason == "first_response_timeout" || m.Reason == "stream_idle_timeout" {
		result = "timeout"
	}
	r := &domain.LogRequest{TestConfigSource: m.TestConfigSource, TestBaseVersion: m.TestBaseVersion, Source: m.Source, DraftRevision: m.DraftRevision, RoutingPolicy: m.RoutingPolicy.Clone(), StopReason: m.StopReason, LastAttempt: m.LastAttempt, AssociationID: m.AssociationID, Stream: m.Stream, ResponseCommitted: m.Committed, ID: m.RequestID, StartedAt: m.StartedAt.UTC().Format(time.RFC3339Nano), UpstreamSlot: m.UpstreamSlot, Protocol: m.Protocol, Model: m.Model, ChannelID: m.Channel, TargetID: m.TargetID, TargetName: m.TargetName, KeyID: m.KeyID, Result: result, Status: m.Status, Reason: m.Reason, DurationMS: m.Duration.Milliseconds(), FirstResponseMS: m.FirstResponseMS, Attempts: m.Attempts, Accepted: m.Accepted, Usage: m.Usage}
	if m.Stream {
		started := m.BusinessStarted
		r.BusinessStarted = &started
	}
	if m.RoutingPolicy != nil {
		n := m.ChannelsTried
		r.ChannelsTried = &n
	}
	if m.Version > 0 {
		version := m.Version
		r.Version = &version
	}
	var snap *domain.FailureSnapshot
	f := m.Final
	if f == nil {
		f = m.FailureCapture
	}
	if f != nil {
		r.Final = &domain.LogFinal{Source: f.Error.Source, Category: f.Error.Category, Attempt: f.Error.Attempt, Status: f.Error.Status, Code: f.Error.Code, LocalReason: f.Error.LocalReason, RuleID: f.Response.RuleID, RuleName: f.Response.RuleName, RuleOrigin: f.Response.Origin, ResponseStatus: f.Response.Status, MatchTruncated: f.Response.MatchBodyTruncated, WriteError: f.WriteError}
	}
	if f == nil && m.TestCapture != nil {
		f = m.TestCapture
	}
	if f != nil {
		r.SnapshotID = m.RequestID + ":final"
		b := NewBuilder(r.SnapshotID, m.RequestID, m.Attempts, "final")
		b.Add("inbound_url", []byte(m.InboundURL), int64(len(m.InboundURL)), false, URLLimit)
		b.Add("outbound_url", []byte(m.OutboundURL), int64(len(m.OutboundURL)), m.OutboundURL == "", URLLimit)
		b.Headers("inbound_headers", f.RequestHeaders, f.RequestHeaderLength, false)
		b.Headers("outbound_headers", f.DownstreamHeaders, f.DownstreamHeaderLength, len(f.DownstreamHeaders) == 0)
		b.Headers("response_headers", f.ResponseHeaders, f.ResponseHeaderLength, len(f.ResponseHeaders) == 0)
		b.Add("inbound_body", f.RequestBody, f.RequestLength, f.RequestBody == nil, BodyLimit)
		b.Add("outbound_body", f.DownstreamBody, f.DownstreamLength, f.DownstreamBody == nil, BodyLimit)
		b.Add("raw_error", f.RawErrorBody, f.RawErrorLength, len(f.RawErrorBody) == 0, BodyLimit)
		b.Add("upstream_response", []byte(f.Response.Body), f.ResponseLength, false, BodyLimit)
		value := b.Finish()
		snap = &value
	}
	l.Submit(domain.LogEvent{Request: r}, snap)
}
func (l *Logger) Attempt(a gateway.Attempt) {
	if a.Diagnostic != nil {
		l.SubmitDiagnostic(*a.Diagnostic)
	}
	r := &domain.LogAttempt{TestConfigSource: a.TestConfigSource, TestBaseVersion: a.TestBaseVersion, DraftRevision: a.DraftRevision, Source: a.Source, ClassificationEvidence: a.Classification.Evidence, RoutingAction: a.RoutingAction, RoutingReason: a.RoutingReason, AssociationID: a.AssociationID, Stream: a.Stream, ResponseCommitted: a.Committed, RequestID: a.RequestID, Sequence: a.Attempts, StartedAt: a.StartedAt.UTC().Format(time.RFC3339Nano), ChannelID: a.Channel, TargetID: a.TargetID, TargetName: a.TargetName, KeyID: a.KeyID, Version: a.Version, StateRevision: a.StateRevision, Status: a.Status, Category: a.Classification.Category, ClassificationRule: a.Classification.RuleID, Reason: a.Classification.Reason, DurationMS: a.Duration.Milliseconds(), FirstResponseMS: a.FirstResponseMS, Usage: a.Usage}
	r.QuotaProtection, r.QuotaAction = a.QuotaProtection, a.QuotaAction
	if a.Stream {
		started := a.BusinessStarted
		r.BusinessStarted = &started
	}
	for _, key := range []string{"error.code", "response.error.code", "data.error.code"} {
		if code := a.Classification.Evidence[key]; code != "" {
			r.ErrorCode = code
			break
		}
	}
	if a.Error != "" {
		r.Reason = "transport_error"
	}
	var snap *domain.FailureSnapshot
	if a.Source != "" || a.Error != "" || a.Classification.Category != "success" {
		r.SnapshotID = a.RequestID + ":" + strconv.Itoa(a.Attempts)
		b := NewBuilder(r.SnapshotID, a.RequestID, a.Attempts, "attempt")
		b.Add("inbound_url", []byte(a.InboundURL), int64(len(a.InboundURL)), false, URLLimit)
		b.Add("outbound_url", []byte(a.OutboundURL), int64(len(a.OutboundURL)), false, URLLimit)
		b.Headers("inbound_headers", a.RequestHeaders, a.RequestHeaderBytes, false)
		b.Headers("outbound_headers", a.DownstreamHeaders, a.DownstreamHeaderBytes, false)
		b.Headers("response_headers", a.ResponseHeaders, a.ResponseHeaderBytes, a.ResponseHeaders == nil)
		b.Add("inbound_body", a.RequestBody, a.RequestBytes, a.RequestBody == nil, BodyLimit)
		b.Add("outbound_body", a.DownstreamBody, a.DownstreamBytes, a.DownstreamBody == nil, BodyLimit)
		b.Add("response_body", a.ResponseBody, a.ResponseBytes, a.ResponseBody == nil, BodyLimit)
		b.Add("transport_error", []byte(a.Error), int64(len(a.Error)), a.Error == "", BodyLimit)
		value := b.Finish()
		snap = &value
	}
	l.Submit(domain.LogEvent{Attempt: r}, snap)
}
