package httpapi

import (
	"bytes"
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"github.com/halfisnine/prism-gate/internal/gateway"
	"github.com/halfisnine/prism-gate/internal/requestlog"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"github.com/halfisnine/prism-gate/internal/store"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (s *Server) recordChannelTest(r *http.Request, started time.Time, revision domain.DraftRevision, ch domain.Channel, key string, p domain.Protocol, model string, result *domain.ProbeResult, trace adapter.ProbeTrace) {
	if result.RequestID == "" {
		result.RequestID = gateway.NewManagementRequestID()
	}
	result.Source = "channel_test"
	result.DraftRevision = &revision
	if store.Immediate(r.Context()) {
		result.DraftRevision = nil
		v := domain.VersionID(revision)
		if r.Context().Value(channelCandidateKey{}) != nil {
			result.TestConfigSource = "editing"
			result.TestBaseVersion = &v
		} else {
			result.TestConfigSource = "current"
			result.Version = &v
		}
	}
	result.ChannelID, result.TargetName, result.KeyID = ch.ID, model, key
	if trace.Sent {
		result.Attempts = 1
	}
	reason := ""
	if !result.Success {
		reason = result.Category
		if reason == "" {
			reason = "unsupported"
		}
	}
	m := gateway.Metadata{Source: "channel_test", DraftRevision: &revision, RequestID: result.RequestID, StartedAt: started, Protocol: p, Accepted: trace.Sent, Model: model, Channel: ch.ID, TargetName: model, KeyID: key, UpstreamSlot: "management", Attempts: result.Attempts, Status: result.Status, Reason: reason, Duration: time.Since(started), Usage: result.Usage, Stream: result.Stream, FirstResponseMS: result.FirstContentMS, InboundURL: requestlog.URL(r), OutboundURL: trace.URL}
	m.TestConfigSource = result.TestConfigSource
	m.TestBaseVersion = result.TestBaseVersion
	m.DraftRevision = result.DraftRevision
	if result.Version != nil {
		m.Version = *result.Version
	}
	m.TestCapture = &gateway.FinalRecord{RequestBody: trace.Body, RequestLength: int64(len(trace.Body)), RequestHeaders: r.Header.Clone(), RequestHeaderLength: requestlog.HeaderBytes(r.Header), DownstreamBody: trace.Body, DownstreamLength: int64(len(trace.Body)), DownstreamHeaders: trace.Headers, DownstreamHeaderLength: requestlog.HeaderBytes(trace.Headers), ResponseHeaders: trace.ResponseHeaders, ResponseHeaderLength: requestlog.HeaderBytes(trace.ResponseHeaders), Response: finalerror.Result{Status: result.Status, Body: result.ResponseBody}, ResponseLength: trace.ResponseBytes}
	if !result.Success {
		m.TestCapture.RawErrorBody = []byte(result.ErrorBody)
		m.TestCapture.RawErrorLength = int64(len(result.ErrorBody))
	}
	if trace.Sent {
		classification := trace.Classification
		if classification.Category == "" || result.Category == "invalid_response" || result.Category == "read_error" || result.Category == "response_limit" || result.Category == "incomplete_response" {
			classification.Category = result.Category
		}
		state, _ := s.repo.ReadState(r.Context(), key)
		a := gateway.Attempt{Metadata: m, StartedAt: started, Classification: classification, Duration: time.Since(started), RequestHeaders: r.Header.Clone(), RequestHeaderBytes: requestlog.HeaderBytes(r.Header), DownstreamHeaders: trace.Headers, DownstreamHeaderBytes: requestlog.HeaderBytes(trace.Headers), ResponseHeaders: trace.ResponseHeaders, ResponseHeaderBytes: requestlog.HeaderBytes(trace.ResponseHeaders), RequestBody: trace.Body, RequestBytes: int64(len(trace.Body)), DownstreamBody: trace.Body, DownstreamBytes: int64(len(trace.Body)), ResponseBody: trace.Raw, ResponseBytes: trace.ResponseBytes}
		a.StateRevision = state.Revision
		s.logs.Attempt(a)
	}
	s.logs.Request(m)
}

func (s *Server) manageModelTests(w http.ResponseWriter, r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/admin/"), "/")
	if len(parts) != 3 || parts[0] != "models" || !domain.ValidID(parts[1]) || !((r.Method == "GET" && parts[2] == "test-config") || (r.Method == "POST" && parts[2] == "probe")) {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.config.Limits.MaxRequestDuration)
	defer cancel()
	source := r.URL.Query().Get("config_source")
	var input domain.ModelProbeRequest
	if r.Method == "POST" {
		select {
		case s.managementSlots <- struct{}{}:
			defer func() { <-s.managementSlots }()
		default:
			writeError(w, 429, "management_busy", "管理操作繁忙，请稍后重试。")
			return true
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
		if !readManagementJSON(w, r, &input) {
			return true
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
		source = input.ConfigSource
	}
	if source == "" {
		source = "published"
	}
	if source != "published" && source != "draft" && !(store.Immediate(ctx) && source == "editing") {
		s.managementError(w, domain.Invalid("config_source", "invalid"))
		return true
	}
	if input.Candidate != nil && source != "editing" {
		s.managementError(w, domain.Invalid("candidate", "config_source_mismatch"))
		return true
	}
	var config domain.BusinessConfig
	var version domain.VersionID
	var revision domain.DraftRevision
	var draftSnapshot *snapshot.Snapshot
	if source == "editing" {
		if r.Method != "POST" || input.Candidate == nil || input.ExpectedActiveVersion < 1 || input.ExpectedDraftRevision != 0 {
			s.managementError(w, domain.Invalid("candidate", "required"))
			return true
		}
		if input.Candidate.DraftRevision != domain.DraftRevision(input.ExpectedActiveVersion) {
			s.managementError(w, domain.ErrConflict)
			return true
		}
		id := parts[1]
		if id == "new" {
			id = ""
		}
		d, err := s.repo.WriteModel(store.WithCandidate(ctx), id, *input.Candidate)
		if err != nil {
			s.managementError(w, err)
			return true
		}
		config = d.Config
		version = d.BaseVersionID
		revision = domain.DraftRevision(version)
		if id == "" {
			for _, model := range config.Models {
				if model.PublicName == input.Candidate.PublicName {
					parts[1] = model.ID
					break
				}
			}
		}
		h, err := s.snapshots.AcquireCandidate(config)
		if err != nil {
			s.managementError(w, err)
			return true
		}
		defer h.Release()
		draftSnapshot = h.Snapshot
	} else if source == "draft" {
		if store.Immediate(ctx) {
			s.managementError(w, domain.Invalid("config_source", "invalid"))
			return true
		}
		d, err := s.repo.Draft(ctx)
		if err != nil {
			s.managementError(w, err)
			return true
		}
		config, revision = d.Config, d.Revision
		if r.Method == "POST" {
			if input.ExpectedActiveVersion != 0 || input.ExpectedDraftRevision != revision {
				s.managementError(w, domain.ErrConflict)
				return true
			}
			h, err := s.snapshots.AcquireDraft(ctx, revision)
			if err != nil {
				s.managementError(w, err)
				return true
			}
			defer h.Release()
			draftSnapshot = h.Snapshot
		}
	} else {
		h, err := s.snapshots.AcquireActive(ctx)
		if err != nil {
			s.managementError(w, err)
			return true
		}
		defer h.Release()
		config, err = h.Snapshot.ConfigCopy()
		if err != nil {
			s.storageError(w)
			return true
		}
		version = h.Snapshot.Version()
		if r.Method == "POST" && (input.ExpectedDraftRevision != 0 || input.ExpectedActiveVersion != version) {
			s.managementError(w, domain.ErrConflict)
			return true
		}
	}
	var model domain.Model
	for _, m := range config.Models {
		if m.ID == parts[1] {
			model = m
			break
		}
	}
	if model.ID == "" {
		writeError(w, 422, "model_not_found_in_config", "所选配置中没有此模型，请保存草稿或确认发布版本后重试。")
		return true
	}
	if r.Method == "GET" {
		out := domain.ModelProbeConfig{ConfigSource: source, TimeoutSeconds: int(s.config.Limits.MaxRequestDuration.Seconds()), ModelID: model.ID, PublicName: model.PublicName, Protocols: model.Protocols, Version: version}
		if source == "draft" {
			out.DraftRevision = &revision
		}
		data(w, out)
		return true
	}
	messages, maximum, err := adapter.ConversationInput(input.Prompt, input.MaxOutputTokens, input.Messages)
	if err != nil {
		s.managementError(w, err)
		return true
	}
	allowed := false
	for _, p := range model.Protocols {
		if p == input.Protocol {
			allowed = true
		}
	}
	if !allowed {
		writeError(w, 422, "protocol_mismatch", "所选配置中的模型未配置此协议。")
		return true
	}
	body, err := adapter.ConversationBody(input.Protocol, model.PublicName, messages, maximum, input.Stream)
	if err != nil {
		s.managementError(w, domain.Invalid("protocol", "unsupported"))
		return true
	}
	path := "/v1/chat/completions"
	switch input.Protocol {
	case domain.Responses:
		path = "/v1/responses"
	case domain.Messages:
		path = "/v1/messages"
	case domain.Gemini:
		path = "/v1beta/models/" + url.PathEscape(model.PublicName) + ":generateContent"
		if input.Stream {
			path = "/v1beta/models/" + url.PathEscape(model.PublicName) + ":streamGenerateContent?alt=sse"
		}
	}
	inference, err := http.NewRequestWithContext(ctx, "POST", path, bytes.NewReader(body))
	if err != nil {
		s.storageError(w)
		return true
	}
	inference.Host = r.Host
	inference.Header.Set("Content-Type", "application/json")
	events := &probeEvents{w: w, ctx: ctx, id: gateway.NewManagementRequestID()}
	if input.Stream {
		inference = inference.WithContext(adapter.WithProbeIdentity(adapter.WithProbeDelta(inference.Context(), events.delta), events.id))
	}
	if input.Protocol == domain.Messages {
		inference.Header.Set("Anthropic-Version", "2023-06-01")
	}
	var result domain.ProbeResult
	if source == "editing" {
		result = s.engine.TestCandidateInference(inference, input.Protocol, draftSnapshot, version)
	} else if source == "draft" {
		result = s.engine.TestDraftInference(inference, input.Protocol, draftSnapshot, revision)
	} else {
		result = s.engine.TestInference(inference, input.Protocol, version)
	}
	if result.Category == "active_version_changed" || result.Category == "draft_revision_changed" {
		s.managementError(w, domain.ErrConflict)
		return true
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	if store.Immediate(ctx) && source == "published" {
		result.TestConfigSource = "current"
	}
	if input.Stream {
		_ = events.send("result", result)
	} else {
		data(w, result)
	}
	return true
}
