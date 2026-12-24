// Package gateway implements bounded inference against immutable published configuration.
package gateway

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/halfisnine/prism-gate/internal/snapshot"
)

type Repository interface {
	ResolveSecret(context.Context, string, string) (string, error)
}
type Metadata struct {
	Diagnostic                   *domain.Diagnostic
	TestConfigSource             string
	TestBaseVersion              *domain.VersionID
	Source                       string
	DraftRevision                *domain.DraftRevision
	TestCapture                  *FinalRecord
	RoutingPolicy                *domain.RoutingPolicy
	ChannelsTried                int
	StopReason                   string
	LastAttempt                  *int
	RoutingAction, RoutingReason string
	AssociationID                string
	Stream                       bool
	// Committed tracks SSE headers/data committed before terminal handling.

	Committed       bool
	BusinessStarted bool

	FailureCapture                                            *FinalRecord
	RequestID                                                 string
	StartedAt                                                 time.Time
	Protocol                                                  domain.Protocol
	Accepted                                                  bool
	Usage                                                     domain.LogUsage
	FirstResponseMS                                           *int64
	InboundURL, OutboundURL                                   string
	Final                                                     *FinalRecord
	Version                                                   domain.VersionID
	Model, Channel, TargetID, TargetName, KeyID, UpstreamSlot string
	StateRevision                                             domain.StateRevision
	Attempts, Status                                          int
	Reason                                                    string
	Duration                                                  time.Duration
}
type dialTimeoutKey struct{}
type Engine struct {
	config         bootstrap.Config
	snapshots      *snapshot.Manager
	states         *keystate.Service
	repo           Repository
	admission      admission
	parse, disk    budget
	dir            string
	transport      *http.Transport
	client         *http.Client
	selectors      selectors
	initErr        error
	Observe        func(Metadata)
	ObserveAttempt func(Attempt)
}

func New(c bootstrap.Config, snapshots *snapshot.Manager, states *keystate.Service, repo Repository) *Engine {
	e := &Engine{config: c, snapshots: snapshots, states: states, repo: repo, admission: admission{running: make(chan struct{}, c.Limits.InferenceConcurrency), waiting: make(chan struct{}, c.Limits.AdmissionQueue), wait: c.Limits.AdmissionWait}, parse: budget{limit: c.Limits.ParseMemoryBytes}, disk: budget{limit: c.Limits.TemporaryBytes}, dir: filepath.Join(c.Storage.DataDir, "tmp"), selectors: selectors{routes: map[string]selectorEntry{}, keys: map[string]*keyCursor{}}}
	e.initErr = cleanSpools(e.dir)
	e.transport = &http.Transport{Proxy: nil, MaxIdleConns: 32, MaxIdleConnsPerHost: 2, MaxConnsPerHost: c.Limits.InferenceConcurrency, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ExpectContinueTimeout: time.Second, ForceAttemptHTTP2: true, DisableCompression: true, MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			timeout, _ := ctx.Value(dialTimeoutKey{}).(time.Duration)
			return (&net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}).DialContext(ctx, network, address)
		}}
	e.client = &http.Client{Transport: e.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return e
}
func (e *Engine) Close() { e.transport.CloseIdleConnections() }
func (e *Engine) Ready(ctx context.Context) bool {
	if e.initErr != nil || !e.states.Healthy() {
		return false
	}
	h, err := e.snapshots.AcquireActive(ctx)
	if err != nil {
		return false
	}
	h.Release()
	return true
}
func (e *Engine) Usage() (int, int, int64, int64) {
	return len(e.admission.running), len(e.admission.waiting), e.parse.usage(), e.disk.usage()
}
func minimumDeadline(ctx context.Context, d time.Time) time.Time {
	if current, ok := ctx.Deadline(); ok && current.Before(d) {
		return current
	}
	return d
}
func (e *Engine) Chat(w http.ResponseWriter, r *http.Request, slot string) {
	e.Inference(w, r, slot, domain.Chat)
}
func (e *Engine) Inference(w http.ResponseWriter, r *http.Request, slot string, protocol domain.Protocol) {
	started := time.Now()
	test, _ := r.Context().Value(managementTestKey{}).(*managementTestCall)
	draftTest := test != nil && test.draft != nil
	routeSelectors := &e.selectors
	if draftTest {
		routeSelectors = &selectors{routes: map[string]selectorEntry{}, keys: map[string]*keyCursor{}}
	}
	meta := Metadata{UpstreamSlot: slot, RequestID: newRequestID(), StartedAt: started, Protocol: protocol, InboundURL: inboundURL(r)}
	if test != nil && adapter.ProbeIdentity(r.Context()) != "" {
		meta.RequestID = adapter.ProbeIdentity(r.Context())
	}
	if test != nil && !draftTest {
		meta.TestConfigSource = "current"
	}
	if draftTest {
		meta.DraftRevision = test.revision
		if test.baseVersion > 0 {
			meta.DraftRevision = nil
			meta.TestConfigSource = "editing"
			meta.TestBaseVersion = &test.baseVersion
		}
	}
	diag := diagnostic.New(meta.RequestID, r.Header.Get("X-Diagnostic-Trace-ID"), r.Header.Get("X-Silvermoon-Request-ID"), 0)
	diag.RequestInfo(r)
	diag.Event("request_arrived", "")
	stopDiagnostic := diag.Watch(r.Context(), "inbound_context_done")
	if diagnostic.ID(r.Header.Get("X-Silvermoon-Request-ID")) != "" {
		w.Header().Set("X-PrismGate-Request-ID", meta.RequestID)
	}
	var pinned *snapshot.Snapshot
	var original []byte
	diagnosticAbnormal := false
	bodyReadComplete := false
	var lastHeaders http.Header
	var lastResponseHeaders http.Header
	var lastBody []byte
	outboundDiagnosticSaved := false
	var lastResponseDiagnostic *diagnostic.Recorder
	w = diag.ObserveWriter(w)
	captureDownstream := func(f *FinalRecord) {
		f.DownstreamBody, f.DownstreamBodyTruncated = boundedCopy(lastBody)
		f.DownstreamLength = int64(len(lastBody))
		f.DownstreamHeaders, f.DownstreamHeadersTruncated = boundedHeaders(lastHeaders)
		f.DownstreamHeaderLength = headerBytes(lastHeaders)
		f.ResponseHeaders, f.ResponseHeadersTruncated = boundedHeaders(lastResponseHeaders)
		f.ResponseHeaderLength = headerBytes(lastResponseHeaders)
	}
	var localEvidence string
	var localIncomplete bool
	var root context.Context
	output := &streamOutput{}
	finalized := false
	defer func() {
		if output.committed {
			meta.Status, meta.Committed = output.status, true
		}
		meta.BusinessStarted = output.businessStarted
		if meta.StopReason == "" {
			meta.StopReason = meta.Reason
			if meta.StopReason == "" && meta.Status > 0 && meta.Status < 400 {
				meta.StopReason = "success"
			}
		}
		if test != nil {
			if meta.Status >= 200 && meta.Status < 300 && meta.Reason == "" {
				description := test.writer.describe(protocol)
				if description.Truncated && !description.Stream {
					meta.Reason, meta.StopReason = "response_limit", "response_limit"
				} else if !description.Success {
					meta.Reason, meta.StopReason = description.Category, description.Category
				}
			}
		}
		stopDiagnostic()
		diag.Event("request_ended", meta.Reason)
		meta.Duration = time.Since(started)
		reason := meta.Reason
		if reason == "" && meta.Status > 0 && meta.Status < 400 {
			reason = "success"
		}
		if meta.Reason == "" && diagnosticAbnormal {
			reason = "missing_terminal"
		}
		record := diag.Finish(reason)
		if lastResponseDiagnostic != nil {
			record.Response, record.ResponsePreview, record.ResponseReadComplete = lastResponseDiagnostic.TakeResponse(meta.Reason != "" || meta.Status >= 400 || diagnosticAbnormal)
			if record.Response != nil {
				record.ResponseAttempt = meta.Attempts
			}
		}
		if meta.Reason != "" || meta.Status >= 400 || diagnosticAbnormal {
			record.Inbound = diagnostic.Compress(original)
			record.Inbound.Complete = bodyReadComplete && record.Inbound.Complete
			if len(lastBody) > 0 && !outboundDiagnosticSaved {
				record.Outbound = diagnostic.Compress(lastBody)
			}
		}
		meta.Diagnostic = &record
		if test != nil {
			meta.Source = "model_test"
			meta.TestCapture = makeFinal(meta.Version, finalerror.Error{}, finalerror.Result{Status: meta.Status, Body: string(test.writer.body)}, r, original)
			meta.TestCapture.ResponseLength = test.writer.size
			captureDownstream(meta.TestCapture)
			test.metadata = meta
		}
		if e.Observe != nil {
			e.Observe(meta)
		}
	}()
	fail := func(status int, reason, message string) {
		if finalized {
			return
		}
		finalized = true
		meta.Status, meta.Reason = status, reason
		if meta.StopReason == "" || reason != "routing_exhausted" {
			meta.StopReason = reason
		}
		deadlinePassed := false
		if root != nil {
			if deadline, ok := root.Deadline(); ok {
				deadlinePassed = !time.Now().Before(deadline)
			}
		}
		if r.Context().Err() != nil && !deadlinePassed && (root == nil || !errors.Is(root.Err(), context.DeadlineExceeded)) {
			meta.Reason = "client_canceled"
			return
		}
		if status < 500 || status == 501 {
			result := finalerror.Result{Status: status, Body: inboundErrorBody(protocol, status, reason, message), Passthrough: true, Reason: "outside_scope"}
			if output.committed {
				terminal := finalerror.Error{Source: "inbound", Status: status, Code: reason}
				e.sendStreamFinal(root, w, r, protocol, &meta, output, terminal, result, original, nil, nil, captureDownstream)
				return
			}
			result.Body = finalerror.WithRequestID(protocol, result.Body, meta.RequestID)
			meta.FailureCapture = makeFinal(meta.Version, finalerror.Error{Source: "inbound", Status: status, Code: reason}, result, r, original)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			if _, err := io.WriteString(w, result.Body); err != nil {
				meta.FailureCapture.WriteError = err.Error()
			}
			return
		}
		local := "internal_error"
		switch reason {
		case "routing_exhausted":
			local = "routing_exhausted"
		case "total_timeout", "first_response_timeout", "stream_idle_timeout":
			local = "total_timeout"
		case "no_available_key":
			local = "no_available_key"
		case "downstream_unavailable":
			local = "connect_failed"
		}
		terminal := finalerror.Error{Source: "local", Category: "other", Attempt: meta.Attempts, LocalReason: local, Status: status, Body: localEvidence, Incomplete: localIncomplete}
		result := finalerror.Resolve(protocol, terminal, nil, nil, nil)
		if pinned != nil {
			result = pinned.ResolveFinal(meta.Channel, protocol, terminal)
		}
		if output.committed {
			e.sendStreamFinal(root, w, r, protocol, &meta, output, terminal, result, original, nil, nil, captureDownstream)
			return
		}
		result.Body = finalerror.WithRequestID(protocol, result.Body, meta.RequestID)
		meta.Status = result.Status
		meta.Final = makeFinal(meta.Version, terminal, result, r, original)
		captureDownstream(meta.Final)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(result.Status)
		if _, writeErr := io.WriteString(w, result.Body); writeErr != nil {
			meta.Final.WriteError = writeErr.Error()
		}
	}
	if e.initErr != nil || !e.states.Healthy() {
		fail(503, "state_unavailable", "运行状态尚未确认，请稍后重试。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), e.config.Limits.MaxRequestDuration)
	root = ctx
	defer cancel()
	// An overall cancellation must interrupt both inbound reads and blocked writes.
	controller := http.NewResponseController(w)
	stop := context.AfterFunc(ctx, func() {
		_ = controller.SetReadDeadline(time.Now())
		_ = controller.SetWriteDeadline(time.Now())
		_ = r.Body.Close()
	})
	defer stop()
	_ = controller.SetReadDeadline(minimumDeadline(ctx, started.Add(60*time.Second)))
	release, err := e.admission.acquire(ctx)
	if err != nil {
		fail(503, "admission_unavailable", "请求并发或排队已达上限。")
		return
	}
	defer release()
	meta.Accepted = true
	var requestSnapshot *snapshot.Snapshot
	if draftTest {
		requestSnapshot = test.draft
	} else {
		h, acquireErr := e.snapshots.AcquireActive(ctx)
		err = acquireErr
		if err != nil {
			fail(503, "config_unavailable", "无法加载活动配置。")
			return
		}
		defer h.Release()
		requestSnapshot = h.Snapshot
	}
	pinned = requestSnapshot
	meta.Version = requestSnapshot.Version()
	if test != nil && !draftTest && meta.Version != test.expected {
		fail(409, "active_version_changed", "活动配置已变化，请刷新后重新测试。")
		return
	}
	settings := requestSnapshot.Settings()
	if r.ContentLength > e.config.Limits.RequestBodyBytes {
		fail(413, "request_too_large", "请求正文超过限制。")
		return
	}
	if encoding := r.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		fail(415, "unsupported_encoding", "请求正文编码不支持。")
		return
	}
	request := &spool{disk: &e.disk, dir: e.dir, limit: e.config.Limits.RequestBodyBytes}
	defer request.close()
	diag.Event("request_body_read_start", "")
	if _, err = io.CopyBuffer(request, r.Body, make([]byte, 32<<10)); err != nil {
		original, _ = request.prefix(min(request.size, int64(diagnostic.BodyLimit)))
		deadline, hasDeadline := ctx.Deadline()
		if ctx.Err() != nil || hasDeadline && !time.Now().Before(deadline) {
			fail(504, "total_timeout", "请求总时长已到期。")
		} else if errors.Is(err, ErrLimit) {
			fail(413, "request_too_large", "请求正文或临时空间超过限制。")
		} else {
			fail(400, "request_read_failed", "无法读取请求正文。")
		}
		return
	}
	diag.Event("request_body_read_done", "")
	reserve := request.size*3 + (512 << 10)
	if e.ObserveAttempt != nil {
		reserve += 512 << 10
	}
	if !e.parse.take(reserve) {
		fail(503, "parse_budget_exhausted", "正文解析内存预算不足。")
		return
	}
	defer e.parse.give(reserve)
	raw, err := request.bytes()
	if err != nil {
		fail(503, "request_read_failed", "无法读取请求副本。")
		return
	}
	original = raw
	bodyReadComplete = true
	diag.Inspect(raw)
	diag.Event("parse_start", "")
	fields, model, stream, err := parseInference(protocol, r, raw)
	if err != nil {
		fail(400, "invalid_request", "需要合法JSON对象和非空model字段。")
		return
	}
	diag.Event("parse_done", "")
	meta.Model = model
	meta.Stream = stream
	if protocol == domain.Responses {
		query, queryErr := url.ParseQuery(r.URL.RawQuery)
		for name := range query {
			if name != "key" {
				queryErr = errors.New("unsupported Responses query")
			}
		}
		if queryErr != nil {
			fail(400, "unsupported_request_query", "Responses请求URL仅支持接入key；账号路由参数请配置在渠道Base URL。")
			return
		}
	}
	if externalReference(protocol, raw) {
		fail(400, "unsupported_resource_reference", "不支持未登记的下游文件或缓存资源引用。")
		return
	}
	var affinity *domain.ResponseAffinity
	if protocol == domain.Responses {
		affinity, err = e.previousResponse(ctx, requestSnapshot, slot, model, raw)
		if a, ok := affinityFailure(err); ok {
			fail(a.status, a.code, "无法续接此响应，请检查会话关联或新建会话。")
			return
		}
	}
	m, ok := requestSnapshot.Model(model)
	if !ok {
		fail(404, "model_not_found", "对外模型未发布。")
		return
	}
	if !hasProtocol(m.Protocols, protocol) {
		fail(400, "protocol_mismatch", "模型不支持此协议。")
		return
	}
	publicModel := m
	routing := m.RoutingPolicy
	meta.RoutingPolicy = routing.Clone()
	failover := routing != nil && routing.Mode == "failover"
	var plan *routingPlan
	if failover {
		var stopBusiness context.CancelFunc
		ctx, stopBusiness = context.WithDeadline(ctx, started.Add(time.Duration(routing.TotalSeconds)*time.Second))
		defer stopBusiness()
		root = ctx
		if ctx.Err() != nil {
			fail(504, "total_timeout", "请求总时长已到期。")
			return
		}
		if affinity == nil {
			plan, err = e.planRouting(ctx, requestSnapshot, m, protocol, func() *domain.DraftRevision {
				if draftTest {
					return test.revision
				}
				return nil
			}())
			if err != nil {
				if errors.Is(err, domain.ErrConflict) {
					fail(409, "draft_revision_changed", "草稿已变化，请重新打开测试。")
				} else if ctx.Err() != nil {
					fail(504, "total_timeout", "请求总时长已到期。")
				} else if errors.Is(err, ErrLimit) {
					fail(503, "parse_budget_exhausted", "路由候选内存预算不足。")
				} else {
					fail(503, "state_unavailable", "无法确认初始Key状态。")
				}
				return
			}
			defer plan.release()
		}
	}
	var last *attemptResponse
	var lastClass adapter.Classification
	defer func() {
		if last != nil {
			last.close()
		}
	}()
routingLoop:
	for {
		m = publicModel
		var allowed map[string]bool
		if plan != nil {
			if ctx.Err() != nil {
				fail(504, "total_timeout", "请求总时长已到期。")
				return
			}
			meta.StopReason = ""
			switch {
			case reached(routing.MaxCalls, meta.Attempts):
				meta.StopReason = "call_limit"
			case reached(routing.MaxChannels, meta.ChannelsTried):
				meta.StopReason = "channel_limit"
			default:
				allowed = plan.allowed(publicModel)
				if len(allowed) == 0 {
					meta.StopReason = "candidates_exhausted"
					if meta.Attempts == 0 {
						meta.StopReason = "no_eligible_channel"
					}
				}
			}
			if meta.StopReason != "" {
				fail(503, "routing_exhausted", "当前模型暂时不可用，请稍后重试。")
				return
			}
		}
		binding, ok := routeSelectors.chooseChannelAllowed(meta.Version, m, protocol, affinity, requestSnapshot, allowed)
		if !ok {
			fail(503, "channel_unavailable", "没有可承接本协议的启用渠道关联。")
			return
		}
		// Quota retries keep their target; priority associations may advance targets.
		if plan != nil {
			plan.visited[binding.ID] = true
		}
		m.ID, m.ChannelID, m.RoutingStrategy, m.Routes = binding.ID, binding.ChannelID, binding.RoutingStrategy, binding.Routes
		m.ChannelBindings = nil
		m.ChannelStrategy = ""
		if !failover {
			meta.AssociationID = binding.ID
		}
		ch, ok := requestSnapshot.ForwardChannel(m.ChannelID)
		if !ok || !ch.Enabled || !hasProtocol(ch.Protocols, protocol) {
			fail(503, "channel_unavailable", "模型所属渠道不可用。")
			return
		}
		if !failover {
			meta.Channel = ch.ID
		}
		timeouts := ch.Timeouts.Resolve(settings.Timeouts)
		// Before model/channel discovery the startup protection deadline applies.
		// Resolve the channel's effective total from the original arrival, never restart the clock.
		if !failover {
			var stopBusiness context.CancelFunc
			ctx, stopBusiness = context.WithDeadline(ctx, started.Add(time.Duration(timeouts.Total)*time.Second))
			defer stopBusiness()
			root = ctx
		}
		if ctx.Err() != nil {
			fail(504, "total_timeout", "请求总时长已到期。")
			return
		}
		var target domain.TargetRoute
		var candidates []domain.KeyConfig
		if affinity != nil {
			target = domain.TargetRoute{ID: affinity.TargetID, DownstreamName: affinity.DownstreamModel, Enabled: true}
			candidates = []domain.KeyConfig{{ID: affinity.KeyID, ChannelID: ch.ID}}
		} else {
			targetSelector, keySelector := routeSelectors.get(meta.Version, m, requestSnapshot.EntityIDs)
			target, ok = targetSelector.next()
			if binding.RoutingStrategy == domain.Priority {
				ok = false
				for _, route := range binding.Routes {
					if route.Enabled {
						target, ok = route, true
						break
					}
				}
			}
			if !ok {
				fail(503, "no_available_target", "没有启用的目标模型。")
				return
			}
			if plan != nil {
				candidates = keySelector.order(plan.keys[ch.ID])
			} else {
				candidateBudget := int64(requestSnapshot.ChannelKeyCount(ch.ID)) * 512
				if !e.parse.take(candidateBudget) {
					fail(503, "parse_budget_exhausted", "候选Key内存预算不足。")
					return
				}
				defer e.parse.give(candidateBudget)
				var initialStates map[string]domain.KeyState
				if draftTest {
					authority, ok := e.repo.(interface {
						InitialDraftModelStates(context.Context, domain.DraftRevision, []string) (map[string]domain.KeyState, error)
					})
					if !ok {
						fail(503, "state_unavailable", "无法读取草稿Key状态。")
						return
					}
					initialStates, err = authority.InitialDraftModelStates(ctx, *test.revision, []string{ch.ID})
					if err != nil {
						if errors.Is(err, domain.ErrConflict) {
							fail(409, "draft_revision_changed", "草稿已变化，请重新打开测试。")
						} else {
							fail(503, "state_unavailable", "无法确认草稿Key状态。")
						}
						return
					}
				} else if authority, ok := e.repo.(interface {
					InitialStates(context.Context, domain.VersionID, string) (map[string]domain.KeyState, error)
				}); ok && e.states.Shared() && !draftTest {
					initialStates, err = authority.InitialStates(ctx, meta.Version, ch.ID)
					if err != nil {
						fail(503, "state_unavailable", "无法确认共享Key状态。")
						return
					}
				}
				for _, key := range requestSnapshot.ChannelKeys(ch.ID) {
					var state domain.KeyState
					var known bool
					if initialStates != nil {
						state, known = initialStates[key.ID]
						if !known {
							continue
						}
					} else {
						state, known = e.states.Selection(ctx, key.ID)
					}
					if !known {
						state, err = e.states.Read(ctx, key.ID)
						if err != nil {
							fail(503, "state_unavailable", "无法确认Key运行状态。")
							return
						}
					}
					if state.Enabled {
						candidates = append(candidates, key)
					}
				}
				candidates = keySelector.order(candidates)
			}
		}
		if !failover {
			meta.TargetID, meta.TargetName = target.ID, target.DownstreamName
		}
		if len(candidates) == 0 {
			if plan != nil {
				continue routingLoop
			}
			fail(503, "no_available_key", "当前渠道没有可用Key。")
			return
		}
		targets := []domain.TargetRoute{target}
		if binding.RoutingStrategy == domain.Priority && affinity == nil {
			targets = nil
			for _, route := range binding.Routes {
				if route.Enabled {
					targets = append(targets, route)
				}
			}
		}
		channelCalls, candidateIndex := 0, 0
		usedKeys := map[string]bool{}
		advance := false
	targetLoop:
		for targetIndex := 0; targetIndex < len(targets); targetIndex++ {
			target = targets[targetIndex]
			advanceTarget := false
			body := raw
			if protocol != domain.Gemini {
				body, err = fields.replaceModel(target.DownstreamName)
			}
			if err == nil && binding.RemoveOutputTokenLimit {
				body, err = removeOutputLimits(body)
			}
			if err != nil {
				fail(400, "invalid_request", "无法改写模型字段。")
				return
			}
			destination, err := inferenceURL(ch.BaseURL, protocol, target.DownstreamName, stream, r.URL)
			if err != nil {
				fail(503, "invalid_destination", "下游地址无效。")
				return
			}
			policy := settings.AttemptPolicy
			if ch.AttemptPolicy != nil {
				policy = *ch.AttemptPolicy
			}
			maximum := len(candidates)
			if policy.Mode == domain.Limited && policy.MaxAttempts < maximum {
				maximum = policy.MaxAttempts
			}
			for ; candidateIndex < len(candidates); candidateIndex++ {
				selected := candidates[candidateIndex]
				if ctx.Err() != nil {
					fail(504, "total_timeout", "请求总时长已到期。")
					return
				}
				if plan != nil {
					if reached(routing.MaxCalls, meta.Attempts) || (!usedKeys[selected.ID] && reached(routing.MaxKeysPerChannel, len(usedKeys))) {
						advance = true
						break
					}
				} else if channelCalls >= maximum {
					break
				}
				state, known := e.states.Selection(ctx, selected.ID)
				if failover {
					state, err = e.states.Read(ctx, selected.ID)
					known = err == nil
					if errors.Is(err, domain.ErrNotFound) && affinity == nil {
						continue
					}
				}
				if !known && !e.states.Shared() && e.states.Healthy() {
					state, err = e.states.Read(ctx, selected.ID)
					known = err == nil
				}
				if !known || !e.states.Healthy() {
					fail(503, "state_unavailable", "Key运行状态尚未确认。")
					return
				}
				if !state.Enabled {
					if affinity != nil {
						fail(409, "conversation_key_disabled", "原Key已停用。")
						return
					}
					continue
				}
				secret, resolveErr := e.repo.ResolveSecret(ctx, selected.ID, ch.ID)
				if resolveErr != nil {
					if affinity != nil {
						fail(409, "conversation_key_unavailable", "原Key凭证不可读取，无法续接。")
						return
					}
					fail(503, "credential_unavailable", "无法读取下游凭证。")
					return
				}
				// Never reuse A's bindings/authentication when moving to B.
				ch.IPRewrite.Bindings = nil
				if ip := requestSnapshot.Binding(ch.ID, selected.ID); ip != "" {
					ch.IPRewrite.Bindings = map[string]string{selected.ID: ip}
				}
				incoming := r.Header
				if stream && r.Header.Get("Accept") == "" {
					incoming = r.Header.Clone()
					incoming.Set("Accept", "text/event-stream")
				}
				headers, headerErr := domain.CompileHeaders(protocol, incoming, ch, secret, selected.ID)
				if headerErr != nil {
					fail(503, "header_policy_failed", "无法生成下游请求头。")
					return
				}
				remainingAuthorization := time.Duration(1<<63 - 1)
				if draftTest {
					authority, ok := e.repo.(interface {
						AuthorizeDraftAttempt(context.Context, domain.DraftRevision, string, string) (domain.KeyState, error)
					})
					if !ok {
						fail(503, "state_unavailable", "无法确认草稿测试授权。")
						return
					}
					state, err = authority.AuthorizeDraftAttempt(ctx, *test.revision, selected.ID, ch.ID)
					known = err == nil
					if err != nil {
						if errors.Is(err, domain.ErrConflict) {
							fail(409, "draft_revision_changed", "草稿已变化，请重新打开测试。")
							return
						}
						fail(503, "state_unavailable", "无法确认草稿、维护标记或Key状态。")
						return
					}
				} else if authority, ok := e.repo.(interface {
					AuthorizeAttempt(context.Context, domain.VersionID, string, string) (domain.KeyState, time.Duration, error)
				}); ok {
					state, remainingAuthorization, err = authority.AuthorizeAttempt(ctx, meta.Version, selected.ID, ch.ID)
					known = err == nil
					if err != nil {
						if errors.Is(err, domain.ErrNotFound) {
							if affinity != nil {
								fail(409, "conversation_key_retired", "原Key已经退役。")
								return
							}
							continue
						}
						fail(503, "state_unavailable", "无法确认共享状态、维护标记或版本保留授权。")
						return
					}
				} else {
					state, known = e.states.Selection(ctx, selected.ID)
				}
				if !known || !e.states.Healthy() {
					fail(503, "state_unavailable", "Key运行状态尚未确认。")
					return
				}
				if !state.Enabled {
					if affinity != nil {
						fail(409, "conversation_key_disabled", "原Key已停用。")
						return
					}
					continue
				}
				if ctx.Err() != nil {
					fail(504, "total_timeout", "请求总时长已到期。")
					return
				}
				if last != nil {
					last.close()
					last = nil
				}
				meta.AssociationID, meta.Channel, meta.TargetID, meta.TargetName = binding.ID, ch.ID, target.ID, target.DownstreamName
				meta.KeyID, meta.StateRevision = selected.ID, state.Revision
				if channelCalls == 0 {
					meta.ChannelsTried++
				}
				channelCalls++
				usedKeys[selected.ID] = true
				meta.Attempts++
				seq := meta.Attempts
				meta.LastAttempt = &seq
				meta.Usage = domain.LogUsage{}
				meta.FirstResponseMS = nil
				meta.RoutingAction, meta.RoutingReason = "", ""
				meta.Reason = ""
				attemptStarted := time.Now()
				diagnosticAbnormal = false
				meta.OutboundURL = destination
				lastHeaders = outboundHeaders(headers, destination, len(body))
				lastBody = body
				outboundDiagnosticSaved = false
				lastResponseHeaders = nil
				var result *attemptResponse
				var attemptErr error
				var persistedID string
				attemptDiag := diagnostic.New(meta.RequestID, r.Header.Get("X-Diagnostic-Trace-ID"), r.Header.Get("X-Silvermoon-Request-ID"), seq)
				if lastResponseDiagnostic != nil {
					lastResponseDiagnostic.TakeResponse(false)
				}
				lastResponseDiagnostic = attemptDiag
				attemptDiag.Timeouts(timeouts)
				diag.Event("attempt_start", strconv.Itoa(seq))
				callCtx, callCancel := context.WithTimeout(diagnostic.With(ctx, attemptDiag), remainingAuthorization)
				if stream {
					result, attemptErr = e.callStream(callCtx, w, output, destination, headers, body, timeouts, protocol, publicModel.PublicName, func(status int, raw []byte) adapter.Classification {
						return requestSnapshot.Classify(ch.ID, status, raw)
					}, func(event []byte) error {
						if protocol == domain.Responses && test == nil {
							return e.saveResponseIDs(callCtx, event, true, responseAssociation(meta, ch), &persistedID)
						}
						return nil
					})
				} else {
					result, attemptErr = e.call(callCtx, destination, headers, body, timeouts)
				}
				var recoveredReadErr error
				if callCtx.Err() == nil && result.recoverJSONError(attemptErr, func(status int, raw []byte) adapter.Classification {
					return requestSnapshot.Classify(ch.ID, status, raw)
				}) {
					recoveredReadErr, attemptErr = attemptErr, nil
				}
				callCancel()
				if result != nil {
					lastResponseHeaders = result.response.Header
				}
				var attemptFirst *int64
				var usage domain.LogUsage
				if result != nil && result.firstByte > 0 {
					value := result.firstByte.Milliseconds()
					attemptFirst = &value
					first := (attemptStarted.Sub(started) + result.firstByte).Milliseconds()
					meta.FirstResponseMS = &first
				}
				if result != nil {
					last = result
				}
				classification := adapter.Classification{Category: "provider_error"}
				if attemptErr == nil {
					if result.response.StatusCode < 400 {
						classification.Category = "success"
					}
					if result.response.Header.Get("Content-Encoding") == "" || result.response.Header.Get("Content-Encoding") == "identity" {
						probe, _ := result.body.prefix(adapter.MaxErrorBytes + 1)
						classification = requestSnapshot.Classify(ch.ID, result.response.StatusCode, probe)
					}
				}
				if result != nil && result.sse {
					classification = result.classification
				}
				meta.Committed, meta.BusinessStarted = output.committed, output.businessStarted
				lastClass = classification
				if result != nil && result.sse {
					usage = result.usage
					meta.Usage = usage
				}
				if result != nil && classification.Category == "success" && attemptErr == nil {
					probe, _ := result.body.prefix(snapshotBodyLimit + 1)
					usage = responseUsageFor(protocol, probe)
					if result.sse {
						usage = result.usage
					}
					meta.Usage = usage
				}
				_, associationFailed := affinityFailure(attemptErr)
				classified := attemptErr == nil || associationFailed
				if protocol == domain.Responses && result != nil && !result.sse && attemptErr == nil {
					amount := result.body.size*3 + 1024
					if !e.parse.take(amount) {
						attemptErr = ErrLimit
					} else {
						data, readErr := result.body.bytes()
						if readErr != nil {
							attemptErr = readErr
						} else {
							if test == nil && (classification.Category == "success" || json.Valid(data)) {
								attemptErr = e.saveResponseIDs(ctx, data, false, responseAssociation(meta, ch))
							}
						}
						e.parse.give(amount)
					}
				}
				var changeErr error
				var quotaProtection *bool
				quotaAction := ""
				if !draftTest && classified && classification.Category == "quota_insufficient" && ctx.Err() == nil {
					updated, err := e.states.Change(ctx, selected.ID, state.Revision, false, classification.Reason+":"+classification.RuleID, true)
					changeErr = err
					quotaAction = "state_unavailable"
					if err == nil || errors.Is(err, domain.ErrConflict) {
						value := updated.PreventAutoDisable
						quotaProtection = &value
						if err != nil {
							quotaAction = "state_conflict"
						} else if updated.PreventAutoDisable {
							quotaAction = "protected_skip"
						} else {
							quotaAction = "disabled"
						}
					}
				}
				switchWhy := ""
				if plan != nil && ctx.Err() == nil && changeErr == nil && output.canSwitch() {
					switchWhy = switchReason(routing, classification, attemptErr)
				}
				// A reconciled CAS conflict never permits revisiting this Key, but does allow progression.
				if plan != nil && errors.Is(changeErr, domain.ErrConflict) && ctx.Err() == nil && output.canSwitch() {
					switchWhy = switchReason(routing, classification, attemptErr)
				}
				if plan != nil && binding.RoutingStrategy == domain.Priority && attemptErr == nil && result != nil && output.canSwitch() && ctx.Err() == nil && changeErr == nil && classification.Category != "quota_insufficient" && binding.SwitchTargetOn(result.response.StatusCode) && targetIndex+1 < len(targets) {
					switchWhy = "target_status"
				}
				meta.RoutingAction, meta.RoutingReason = "stop", classification.Category
				if attemptErr != nil {
					meta.RoutingReason = resultReason(attemptErr)
				}
				if classification.Category == "success" && attemptErr == nil {
					meta.RoutingAction = "success"
					meta.StopReason = "success"
				}
				if switchWhy != "" {
					meta.RoutingAction, meta.RoutingReason = "next_channel", switchWhy
					if switchWhy == "target_status" {
						meta.RoutingAction, meta.RoutingReason = "next_target", "http_status"
					}
					if switchWhy == "quota" && candidateIndex+1 < len(candidates) && !reached(routing.MaxKeysPerChannel, len(usedKeys)) && !reached(routing.MaxCalls, meta.Attempts) {
						meta.RoutingAction = "next_key"
					}
				}
				if e.ObserveAttempt != nil {
					if test != nil {
						meta.Source = "model_test"
					}
					attempt := Attempt{Metadata: meta, StartedAt: attemptStarted, Classification: classification, Duration: time.Since(attemptStarted)}
					attempt.QuotaProtection, attempt.QuotaAction = quotaProtection, quotaAction
					attempt.FirstResponseMS, attempt.Usage = attemptFirst, usage
					endReason := classification.Category
					if attemptErr != nil {
						endReason = resultReason(attemptErr)
						attemptDiag.Event("attempt_error", attemptErr.Error())
					}
					if r.Context().Err() != nil {
						attemptDiag.Event("inbound_context_done", r.Context().Err().Error())
					}
					attemptRecord := attemptDiag.Finish(endReason)
					if result != nil && result.sse && !attemptRecord.TerminalSeen && attemptErr == nil {
						attemptRecord.EndReason = "missing_terminal"
						diagnosticAbnormal = true
					}
					if test != nil || attemptErr != nil || classification.Category != "success" || attemptRecord.EndReason == "missing_terminal" {
						attemptRecord.Outbound = diagnostic.Compress(body)
						outboundDiagnosticSaved = attemptRecord.Outbound.State == "pending"
					}
					if attemptRecord.EndReason == "success" {
						attemptRecord.Samples = nil
					}
					attempt.Diagnostic = &attemptRecord
					if result != nil {
						attempt.Status = result.response.StatusCode
					}
					if observedErr := errors.Join(attemptErr, recoveredReadErr); observedErr != nil {
						attempt.Error = observedErr.Error()
					}
					if test != nil || attemptErr != nil || classification.Category != "success" {
						inbound := inboundHeaders(r)
						outbound := outboundHeaders(headers, destination, len(body))
						attempt.RequestHeaders, attempt.RequestHeadersTruncated = boundedHeaders(inbound)
						attempt.RequestHeaderBytes = headerBytes(inbound)
						attempt.DownstreamHeaders, attempt.DownstreamHeadersTruncated = boundedHeaders(outbound)
						attempt.DownstreamHeaderBytes = headerBytes(outbound)
						attempt.RequestBody, attempt.RequestTruncated = boundedCopy(raw)
						attempt.RequestBytes = int64(len(raw))
						attempt.DownstreamBody, attempt.DownstreamTruncated = boundedCopy(body)
						attempt.DownstreamBytes = int64(len(body))
						if result != nil {
							attempt.ResponseHeaders, attempt.ResponseHeadersTruncated = boundedHeaders(result.response.Header)
							attempt.ResponseHeaderBytes = headerBytes(result.response.Header)
							attempt.ResponseBody, _ = result.body.prefix(snapshotBodyLimit)
							attempt.ResponseBytes = result.body.size
							if result.sse {
								attempt.ResponseBytes = result.totalBytes
							}
							attempt.ResponseTruncated = attempt.ResponseBytes > int64(len(attempt.ResponseBody))
						}
					}
					e.ObserveAttempt(attempt)
				}
				if result != nil && result.sse && (output.businessStarted || output.writeFailed || attemptErr == nil && classification.Category == "success") {
					if changeErr != nil && !errors.Is(changeErr, domain.ErrConflict) && !errors.Is(changeErr, domain.ErrNotFound) {
						attemptErr = errors.Join(attemptErr, changeErr)
					}
					e.finishStream(ctx, w, r, protocol, &meta, output, result, attemptErr, pinned, ch.ID, original, captureDownstream)
					finalized = true
					return
				}
				if ctx.Err() != nil {
					fail(504, "total_timeout", "请求总时长已到期。")
					return
				}
				if a, ok := affinityFailure(attemptErr); ok {
					fail(a.status, a.code, "无法持久保存响应关联，未输出该响应ID。")
					return
				}
				if changeErr != nil && !errors.Is(changeErr, domain.ErrConflict) && !errors.Is(changeErr, domain.ErrNotFound) {
					fail(503, "state_unavailable", "欠费状态无法确认。")
					return
				}
				if switchWhy == "target_status" {
					advanceTarget = true
					break
				}
				if switchWhy != "" && switchWhy != "quota" {
					advance = true
					break
				}
				if attemptErr != nil {
					if result != nil {
						fragment, _ := result.body.prefix(snapshotBodyLimit)
						localEvidence = string(fragment)
						localIncomplete = true
					}
					if output.committed {
						localEvidence, localIncomplete = attemptErr.Error(), false
					}
					status := 502
					if errors.Is(attemptErr, errFirstResponse) || errors.Is(attemptErr, errStreamIdle) {
						status = 504
					}
					fail(status, resultReason(attemptErr), "无法获得完整下游响应。")
					return
				}
				meta.Status = result.response.StatusCode
				if classification.Category != "quota_insufficient" {
					if classification.Category != "success" {
						meta.Reason = "downstream_error"
					}
					break
				}
				meta.Reason = "quota_insufficient"
				if failover && (plan == nil || switchWhy == "") {
					break
				}
				if changeErr != nil && !errors.Is(changeErr, domain.ErrConflict) && !errors.Is(changeErr, domain.ErrNotFound) {
					if ctx.Err() != nil {
						fail(504, "total_timeout", "请求总时长已到期。")
					} else {
						fail(503, "state_unavailable", "欠费状态无法确认。")
					}
					return
				}
			}
			if advanceTarget {
				continue targetLoop
			}
			if plan != nil && (advance || last == nil || lastClass.Category == "quota_insufficient" && routing.Triggers.Quota) {
				if last != nil {
					last.close()
					last = nil
				}
				continue routingLoop
			}
			if last == nil {
				fail(503, "no_available_key", "当前渠道没有可用Key。")
				return
			}
			if ctx.Err() != nil {
				fail(504, "total_timeout", "请求总时长已到期。")
				return
			}
			response, responseBody := last.response, last.body
			if lastClass.Category != "success" {
				captureBudget := responseBody.size*3 + (128 << 10)
				if last.sse {
					captureBudget += int64(len(last.errorData)) * 6
				}
				if !e.parse.take(captureBudget) {
					fail(503, "parse_budget_exhausted", "错误响应内存预算不足。")
					return
				}
				defer e.parse.give(captureBudget)
				rawError, readErr := responseBody.bytes()
				if last.sse {
					rawError = last.errorData
				}
				if readErr != nil {
					fail(502, "response_read_failed", "无法读取原始错误。")
					return
				}
				category, code := finalClassification(lastClass)
				terminal := finalerror.Error{Source: "downstream", Category: category, Attempt: meta.Attempts, Status: response.StatusCode, Code: code, Body: string(rawError)}
				result := pinned.ResolveFinal(ch.ID, protocol, terminal)
				if r.Context().Err() != nil {
					meta.Reason = "client_canceled"
					return
				}
				if ctx.Err() != nil {
					fail(504, "total_timeout", "请求总时长已到期。")
					return
				}
				finalized = true
				if output.committed {
					e.sendStreamFinal(ctx, w, r, protocol, &meta, output, terminal, result, original, last.errorFrame, nil, captureDownstream)
					return
				}
				result.Body = finalerror.WithRequestID(protocol, result.Body, meta.RequestID)
				passthroughSSE := last.sse && result.Passthrough && len(last.errorFrame) > 0
				if passthroughSSE {
					result.Body = string(replaceErrorFrameData(last.errorFrame, result.Body))
				}
				meta.Final = makeFinal(meta.Version, terminal, result, r, original)
				captureDownstream(meta.Final)
				meta.Status = result.Status
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_ = controller.SetWriteDeadline(minimumDeadline(ctx, time.Now().Add(120*time.Second)))
				if passthroughSSE {
					w.Header().Set("Content-Type", "text/event-stream")
				}
				w.WriteHeader(result.Status)
				_, writeErr := io.WriteString(w, result.Body)
				if writeErr != nil {
					meta.Final.WriteError = writeErr.Error()
					meta.Reason = "client_write_failed"
				}
				return
			}
			aliasResponse := lastClass.Category == "success"
			var aliasInput io.Reader
			if aliasResponse {
				if !e.parse.take(128 << 10) {
					fail(503, "parse_budget_exhausted", "响应模型标识改写预算不足。")
					return
				}
				defer e.parse.give(128 << 10)
				aliasInput, err = responseBody.reader()
				if err != nil {
					fail(502, "response_read_failed", "无法读取响应。")
					return
				}
				encoding := response.Header.Get("Content-Encoding")
				if encoding == "gzip" {
					decoded, decodeErr := gzip.NewReader(aliasInput)
					if decodeErr != nil {
						fail(502, "response_read_failed", "无法解压响应。")
						return
					}
					defer decoded.Close()
					aliasInput = decoded
				} else if encoding != "" && encoding != "identity" {
					fail(502, "response_read_failed", "不支持此响应压缩格式。")
					return
				}
			}
			// Only content metadata is returned; downstream credentials and connection headers are not.
			if contentType := response.Header.Get("Content-Type"); contentType != "" {
				w.Header().Set("Content-Type", contentType)
			} else {
				w.Header().Set("Content-Type", "application/json")
			}
			if encoding := response.Header.Get("Content-Encoding"); encoding != "" && !aliasResponse {
				w.Header().Set("Content-Encoding", encoding)
			}
			_ = controller.SetWriteDeadline(minimumDeadline(ctx, time.Now().Add(120*time.Second)))
			meta.Status = response.StatusCode
			if response.StatusCode < 400 && meta.Reason != "quota_insufficient" {
				meta.Reason = ""
			}
			w.WriteHeader(response.StatusCode)
			if aliasResponse {
				err = copyPublicResponse(ctx, w, aliasInput, protocol, publicModel.PublicName)
			} else {
				var output io.Reader
				output, err = responseBody.reader()
				if err == nil {
					_, err = io.CopyBuffer(w, output, make([]byte, 32<<10))
				}
			}
			if err != nil {
				meta.Reason = "client_write_failed"
				fragment, _ := responseBody.prefix(snapshotBodyLimit)
				meta.Final = makeFinal(meta.Version, finalerror.Error{Source: "local", LocalReason: "internal_error", Attempt: meta.Attempts, Body: err.Error()}, finalerror.Result{Status: response.StatusCode, Body: string(fragment), Passthrough: true, Reason: "committed_write_failed"}, r, original)
				captureDownstream(meta.Final)
				meta.Final.WriteError = err.Error()
				meta.Final.ResponseLength = responseBody.size
				meta.Final.ResponseBodyTruncated = responseBody.size > snapshotBodyLimit
			}
			return
		} // targetLoop
	} // routingLoop
}
func hasProtocol(protocols []domain.Protocol, p domain.Protocol) bool {
	for _, item := range protocols {
		if item == p {
			return true
		}
	}
	return false
}
func chatURL(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	p := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(p, "/v1") {
		u.Path = p + "/chat/completions"
	} else {
		u.Path = p + "/v1/chat/completions"
	}
	u.RawPath = ""
	query := u.Query()
	query.Del("key")
	u.RawQuery = query.Encode()
	return u.String(), nil
}
