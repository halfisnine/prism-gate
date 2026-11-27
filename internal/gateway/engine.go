// Package gateway implements bounded inference against immutable published configuration.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/halfisnine/prism-gate/internal/snapshot"
)

type Repository interface {
	ResolveSecret(context.Context, string, string) (string, error)
}
type Metadata struct {
	Version                                                   domain.VersionID
	Model, Channel, TargetID, TargetName, KeyID, UpstreamSlot string
	StateRevision                                             domain.StateRevision
	Attempts, Status                                          int
	Reason                                                    string
	Duration                                                  time.Duration
}
type dialTimeoutKey struct{}
type Engine struct {
	config      bootstrap.Config
	snapshots   *snapshot.Manager
	states      *keystate.Service
	repo        Repository
	admission   admission
	parse, disk budget
	dir         string
	transport   *http.Transport
	client      *http.Client
	selectors   selectors
	initErr     error
	Observe     func(Metadata)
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
func localError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": "server_error", "code": code, "message": message, "param": nil}})
}
func minimumDeadline(ctx context.Context, d time.Time) time.Time {
	if current, ok := ctx.Deadline(); ok && current.Before(d) {
		return current
	}
	return d
}
func (e *Engine) Chat(w http.ResponseWriter, r *http.Request, slot string) {
	started := time.Now()
	meta := Metadata{UpstreamSlot: slot}
	defer func() {
		meta.Duration = time.Since(started)
		if e.Observe != nil {
			e.Observe(meta)
		}
	}()
	fail := func(status int, reason, message string) {
		meta.Status = status
		meta.Reason = reason
		localError(w, status, reason, message)
	}
	if e.initErr != nil || !e.states.Healthy() {
		fail(503, "state_unavailable", "运行状态尚未确认，请稍后重试。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), e.config.Limits.MaxRequestDuration)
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
	h, err := e.snapshots.AcquireActive(ctx)
	if err != nil {
		fail(503, "config_unavailable", "无法加载活动配置。")
		return
	}
	defer h.Release()
	meta.Version = h.Snapshot.Version()
	settings := h.Snapshot.Settings()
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
	if _, err = io.CopyBuffer(request, r.Body, make([]byte, 32<<10)); err != nil {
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
	reserve := request.size*3 + 4096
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
	fields, model, stream, err := parseChat(raw)
	if err != nil {
		fail(400, "invalid_request", "需要合法JSON对象和非空model字段。")
		return
	}
	if stream {
		fail(501, "stream_not_implemented", "流式转发尚未开放。")
		return
	}
	meta.Model = model
	m, ok := h.Snapshot.Model(model)
	if !ok {
		fail(404, "model_not_found", "对外模型未发布。")
		return
	}
	if !hasProtocol(m.Protocols, domain.Chat) {
		fail(400, "protocol_mismatch", "模型不支持此协议。")
		return
	}
	ch, ok := h.Snapshot.ForwardChannel(m.ChannelID)
	if !ok || !ch.Enabled || !hasProtocol(ch.Protocols, domain.Chat) {
		fail(503, "channel_unavailable", "模型所属渠道不可用。")
		return
	}
	meta.Channel = ch.ID
	timeouts := ch.Timeouts.Resolve(settings.Timeouts)
	// Before model/channel discovery the startup protection deadline applies.
	// Resolve the channel's effective total from the original arrival, never restart the clock.
	ctx, stopBusiness := context.WithDeadline(ctx, started.Add(time.Duration(timeouts.Total)*time.Second))
	defer stopBusiness()
	if err = ctx.Err(); err != nil {
		fail(504, "total_timeout", "请求总时长已到期。")
		return
	}
	targetSelector, keySelector := e.selectors.get(meta.Version, m, h.Snapshot.EntityIDs)
	target, ok := targetSelector.next()
	if !ok {
		fail(503, "no_available_target", "没有启用的目标模型。")
		return
	}
	meta.TargetID = target.ID
	meta.TargetName = target.DownstreamName
	candidates := []domain.KeyConfig{}
	for _, key := range h.Snapshot.ChannelKeys(ch.ID) {
		state, known := e.states.Cached(key.ID)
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
	if len(candidates) == 0 {
		fail(503, "no_available_key", "当前渠道没有可用Key。")
		return
	}
	var selected domain.KeyConfig
	for _, key := range candidates {
		state, known := e.states.Cached(key.ID)
		if !known || !e.states.Healthy() {
			fail(503, "state_unavailable", "Key运行状态尚未确认。")
			return
		}
		if state.Enabled {
			selected = key
			meta.StateRevision = state.Revision
			break
		}
	}
	if selected.ID == "" {
		fail(503, "no_available_key", "当前渠道没有可用Key。")
		return
	}
	meta.KeyID = selected.ID
	secret, err := e.repo.ResolveSecret(ctx, selected.ID, ch.ID)
	if err != nil {
		fail(503, "credential_unavailable", "无法读取下游凭证。")
		return
	}
	if ip := h.Snapshot.Binding(ch.ID, selected.ID); ip != "" {
		ch.IPRewrite.Bindings = map[string]string{selected.ID: ip}
	}
	headers, err := domain.CompileHeaders(domain.Chat, r.Header, ch, secret, selected.ID)
	if err != nil {
		fail(503, "header_policy_failed", "无法生成下游请求头。")
		return
	}
	fields["model"], _ = json.Marshal(target.DownstreamName)
	body, err := json.Marshal(fields)
	if err != nil {
		fail(400, "invalid_request", "无法改写模型字段。")
		return
	}
	destination, err := chatURL(ch.BaseURL)
	if err != nil {
		fail(503, "invalid_destination", "下游地址无效。")
		return
	}
	downstreamCtx, stopAttempt := context.WithCancel(context.WithValue(ctx, dialTimeoutKey{}, time.Duration(timeouts.Connect)*time.Second))
	defer stopAttempt()
	req, err := http.NewRequestWithContext(downstreamCtx, http.MethodPost, destination, bytes.NewReader(body))
	if err != nil {
		fail(503, "invalid_destination", "下游地址无效。")
		return
	}
	// Disable net/http's implicit transport retries, including on a reused connection.
	req.GetBody = nil
	req.Header = headers
	first := time.AfterFunc(time.Duration(timeouts.First)*time.Second, stopAttempt)
	defer first.Stop()
	// A slow credential lookup must not authorize from a now disabled/uncertain state.
	state, known := e.states.Cached(selected.ID)
	if !known || !e.states.Healthy() {
		fail(503, "state_unavailable", "Key运行状态尚未确认。")
		return
	}
	if !state.Enabled {
		fail(503, "no_available_key", "选中的Key已停用。")
		return
	}
	meta.StateRevision = state.Revision
	meta.Attempts = 1
	response, err := e.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			fail(504, "total_timeout", "请求总时长已到期。")
		} else {
			fail(502, "downstream_unavailable", "无法获得下游响应。")
		}
		return
	}
	defer response.Body.Close()
	responseBody := &spool{disk: &e.disk, dir: e.dir, limit: e.config.Limits.ResponseBodyBytes}
	defer responseBody.close()
	// The first response timeout includes waiting for the first body byte.
	var firstByte [1]byte
	n, readErr := response.Body.Read(firstByte[:])
	first.Stop()
	if n > 0 {
		_, err = responseBody.Write(firstByte[:n])
	}
	if err == nil && readErr != nil && readErr != io.EOF {
		err = readErr
	}
	if err == nil && readErr != io.EOF {
		_, err = io.CopyBuffer(responseBody, response.Body, make([]byte, 32<<10))
	}
	if err != nil {
		if errors.Is(err, ErrLimit) {
			fail(502, "response_too_large", "下游响应正文或临时空间超过限制。")
		} else if ctx.Err() != nil {
			fail(504, "total_timeout", "请求总时长已到期。")
		} else {
			fail(502, "response_read_failed", "无法完整读取下游响应。")
		}
		return
	}
	if ctx.Err() != nil {
		fail(504, "total_timeout", "请求总时长已到期。")
		return
	}
	// Only content metadata is returned; downstream credentials and connection headers are not.
	if contentType := response.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
	}
	_ = controller.SetWriteDeadline(minimumDeadline(ctx, time.Now().Add(120*time.Second)))
	meta.Status = response.StatusCode
	if response.StatusCode >= 400 {
		meta.Reason = "downstream_error"
	}
	w.WriteHeader(response.StatusCode)
	output, err := responseBody.reader()
	if err == nil {
		_, err = io.CopyBuffer(w, output, make([]byte, 32<<10))
	}
	if err != nil {
		meta.Reason = "client_write_failed"
	}
}
func hasProtocol(protocols []domain.Protocol, p domain.Protocol) bool {
	for _, item := range protocols {
		if item == p {
			return true
		}
	}
	return false
}
func parseChat(raw []byte) (map[string]json.RawMessage, string, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, "", false, errors.New("expected object")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return nil, "", false, err
		}
		name := token.(string)
		if _, exists := fields[name]; exists {
			return nil, "", false, errors.New("duplicate field")
		}
		var value json.RawMessage
		if err = decoder.Decode(&value); err != nil {
			return nil, "", false, err
		}
		fields[name] = value
	}
	if _, err = decoder.Token(); err != nil {
		return nil, "", false, err
	}
	if _, err = decoder.Token(); err != io.EOF {
		return nil, "", false, errors.New("trailing data")
	}
	var model string
	var stream bool
	if err = json.Unmarshal(fields["model"], &model); err != nil || model == "" {
		return nil, "", false, errors.New("invalid model")
	}
	if value, ok := fields["stream"]; ok {
		if string(value) == "null" || json.Unmarshal(value, &stream) != nil {
			return nil, "", false, errors.New("invalid stream")
		}
	}
	return fields, model, stream, nil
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
