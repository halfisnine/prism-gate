package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/gateway"
	"github.com/halfisnine/prism-gate/internal/store"
)

type channelCandidateKey struct{}

func (s *Server) manageTools(w http.ResponseWriter, r *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/admin/"), "/")
	if len(parts) != 3 || r.Method != "POST" || !domain.ValidID(parts[1]) || !(parts[0] == "channels" && parts[2] == "discover-models" || parts[0] == "keys" && parts[2] == "probe") {
		return false
	}
	select {
	case s.managementSlots <- struct{}{}:
		defer func() { <-s.managementSlots }()
	default:
		writeError(w, 429, "management_busy", "管理操作繁忙，请稍后重试。")
		return true
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
	discovery := parts[0] == "channels"
	timeout := adapter.ProbeTimeout
	if discovery {
		timeout = adapter.DiscoveryTimeout
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var revision domain.DraftRevision
	var protocol domain.Protocol
	var keyID, model, channelID string
	var prompt string
	var maximum int
	var messages []domain.ProbeMessage
	var stream bool
	var candidate *domain.ChannelWrite
	if discovery {
		var req domain.DiscoveryRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		revision, protocol, keyID, channelID = req.DraftRevision, req.Protocol, req.KeyID, parts[1]
	} else {
		var req domain.ProbeRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		candidate = req.Candidate
		revision, protocol, model, keyID = req.DraftRevision, req.Protocol, req.Model, parts[1]
		var inputErr error
		prompt = req.Prompt
		stream = req.Stream
		messages, maximum, inputErr = adapter.ConversationInput(prompt, req.MaxOutputTokens, req.Messages)
		if inputErr != nil {
			s.managementError(w, inputErr)
			return true
		}
		if !domain.ValidName(model, 200) {
			s.managementError(w, domain.Invalid("model", "invalid"))
			return true
		}
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	d, err := s.repo.Draft(ctx)
	if err != nil {
		s.managementError(w, err)
		return true
	}
	if d.Revision != revision {
		s.managementError(w, domain.ErrConflict)
		return true
	}
	found := false
	for _, key := range d.Config.Keys {
		if (keyID == "" && key.ChannelID == channelID) || key.ID == keyID {
			if channelID != "" && key.ChannelID != channelID {
				continue
			}
			keyID = key.ID
			channelID = key.ChannelID
			found = true
			break
		}
	}
	if !found {
		s.managementError(w, domain.Invalid("key_id", "not_found"))
		return true
	}
	var channel domain.Channel
	for _, ch := range d.Config.Channels {
		if ch.ID == channelID {
			channel = ch
		}
	}
	if candidate != nil {
		if !store.Immediate(ctx) || candidate.DraftRevision != revision {
			s.managementError(w, domain.ErrConflict)
			return true
		}
		preview, err := s.repo.WriteChannel(store.WithCandidate(ctx), channelID, *candidate, int(s.config.Limits.MaxRequestDuration.Seconds()))
		if err != nil {
			s.managementError(w, err)
			return true
		}
		for _, ch := range preview.Config.Channels {
			if ch.ID == channelID {
				channel = ch
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), channelCandidateKey{}, true))
	}
	allowed := false
	for _, p := range channel.Protocols {
		if p == protocol {
			allowed = true
		}
	}
	if !allowed {
		writeError(w, 422, "protocol_mismatch", "渠道未配置此协议。")
		return true
	}
	secret, err := s.repo.ResolveSecret(ctx, keyID, channelID)
	if err != nil {
		s.storageError(w)
		return true
	}
	started := time.Now()
	ctx = adapter.WithToolAuthorization(ctx, func(attempt context.Context) error {
		return s.repo.AuthorizeTool(attempt, revision, keyID, channelID)
	})
	if discovery {
		items, truncated, err := s.toolClient.Discover(ctx, channel, protocol, keyID, secret)
		if errors.Is(err, adapter.ErrToolAuthorization) {
			s.managementError(w, err)
		} else if errors.Is(err, adapter.ErrUnsupported) {
			writeError(w, 501, "discovery_unsupported", "下游不支持此模型发现方式，请手工填写模型名。")
		} else if err != nil {
			writeError(w, 502, "discovery_failed", "模型发现失败或超时，仍可手工填写模型名。")
		} else {
			data(w, domain.DiscoveryResult{DraftRevision: d.Revision, Items: items, Truncated: truncated, DurationMS: time.Since(started).Milliseconds()})
		}
	} else {
		events := &probeEvents{w: w, ctx: ctx, id: gateway.NewManagementRequestID()}
		if stream {
			ctx = adapter.WithProbeDelta(ctx, events.delta)
		}
		effective, compileErr := domain.CompileEffectiveQuotaRules(channel, d.Config.Settings)
		if compileErr != nil {
			s.managementError(w, compileErr)
			return true
		}
		ctx = adapter.WithQuotaRules(ctx, effective)
		result, trace, err := s.toolClient.ProbeConversation(ctx, channel, protocol, keyID, secret, model, messages, maximum, stream)
		if stream {
			result.RequestID = events.id
		}
		if !errors.Is(err, adapter.ErrToolAuthorization) {
			s.recordChannelTest(r, started, d.Revision, channel, keyID, protocol, model, &result, trace)
		}
		if errors.Is(err, adapter.ErrToolAuthorization) {
			s.managementError(w, err)
		} else if errors.Is(err, adapter.ErrUnsupported) {
			writeError(w, 501, "probe_unsupported", "适配器不支持此协议拨测，请使用已支持协议。")
		} else if err != nil {
			s.storageError(w)
		} else if stream {
			_ = events.send("result", result)
		} else {
			data(w, result)
		}
	}
	return true
}
