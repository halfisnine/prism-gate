package gateway

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
)

type routingPlan struct {
	keys    map[string][]domain.KeyConfig
	visited map[string]bool
	release func()
}

func (e *Engine) planRouting(ctx context.Context, s *snapshot.Snapshot, m domain.Model, p domain.Protocol, draftRevision *domain.DraftRevision) (*routingPlan, error) {
	channels := []string{}
	count := 0
	for _, b := range m.Bindings() {
		ch, ok := s.ForwardChannel(b.ChannelID)
		if b.Enabled && hasEnabledTarget(b) && ok && ch.Enabled && hasProtocol(ch.Protocols, p) {
			channels = append(channels, b.ChannelID)
			count += s.ChannelKeyCount(b.ChannelID)
		}
	}
	plan := &routingPlan{keys: map[string][]domain.KeyConfig{}, visited: map[string]bool{}, release: func() {}}
	if len(channels) == 0 {
		return plan, nil
	}
	amount := int64(count)*512 + int64(len(channels))*1024
	if !e.parse.take(amount) {
		return nil, ErrLimit
	}
	plan.release = func() { e.parse.give(amount) }
	var states map[string]domain.KeyState
	var err error
	if draftRevision != nil {
		authority, ok := e.repo.(interface {
			InitialDraftModelStates(context.Context, domain.DraftRevision, []string) (map[string]domain.KeyState, error)
		})
		if !ok {
			plan.release()
			return nil, domain.ErrStateUncertain
		}
		states, err = authority.InitialDraftModelStates(ctx, *draftRevision, channels)
		if err != nil {
			plan.release()
			return nil, err
		}
	} else {
		authority, ok := e.repo.(interface {
			InitialModelStates(context.Context, domain.VersionID, []string) (map[string]domain.KeyState, error)
		})
		if !ok {
			plan.release()
			return nil, domain.ErrStateUncertain
		}
		states, err = authority.InitialModelStates(ctx, s.Version(), channels)
		if err != nil {
			plan.release()
			return nil, err
		}
	}
	for _, ch := range channels {
		for _, key := range s.ChannelKeys(ch) {
			state, known := states[key.ID]
			if known && state.Enabled {
				plan.keys[ch] = append(plan.keys[ch], key)
			}
		}
	}
	return plan, nil
}
func (p *routingPlan) allowed(m domain.Model) map[string]bool {
	allowed := map[string]bool{}
	for _, b := range m.Bindings() {
		if !p.visited[b.ID] && len(p.keys[b.ChannelID]) > 0 {
			allowed[b.ID] = true
		}
	}
	return allowed
}
func reached(limit *domain.RoutingLimit, count int) bool {
	return limit.Mode == domain.Limited && count >= limit.Max
}

var errTransport = errors.New("downstream_transport_error")

// No absent WroteRequest inference: only actual failed handshake evidence.
func (e *Engine) dispatch(req *http.Request) (*http.Response, error) {
	req.Header = req.Header.Clone()
	req.Header.Del("X-Diagnostic-Trace-ID")
	req.Header.Del("X-Silvermoon-Request-ID")
	req = diagnostic.From(req.Context()).Trace(req)
	var failed atomic.Bool
	trace := &httptrace.ClientTrace{TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
		if err != nil {
			failed.Store(true)
		}
	}}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	response, err := e.client.Do(req)
	if err != nil {
		err = beforeSendError(err, failed.Load())
		// Protocol parsers (malformed HTTP/status/header, HTTP2 stream protocol
		// errors) are not transport failures, even when a url.Error wraps them.
		if ambiguousRead(err) || errors.Is(err, errBeforeSend) {
			err = errors.Join(errTransport, err)
		}
		return response, err
	}
	return response, nil
}
func ambiguousRead(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, errFirstResponse) || errors.Is(err, errStreamIdle) {
		return true
	}
	// url.Error implements net.Error even when its cause is a protocol parser error.
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	var n net.Error
	return errors.As(err, &n)
}

var errBeforeSend = errors.New("connection_failed_before_business_send")

// Only positive dial/handshake evidence can authorize a before-send retry.
// A timeout without a response, or a partial write, is never such evidence.
func beforeSendError(err error, tlsFailed bool) error {
	if err == nil {
		return nil
	}
	if certificateError(err) {
		return err
	}
	var dns *net.DNSError
	var op *net.OpError
	if errors.As(err, &dns) || errors.As(err, &op) && op.Op == "dial" || tlsFailed {
		return errors.Join(errBeforeSend, err)
	}
	return err
}
func certificateError(err error) bool {
	var verification *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	return errors.As(err, &verification) || errors.As(err, &unknown) || errors.As(err, &hostname) || errors.As(err, &invalid)
}
func switchReason(p *domain.RoutingPolicy, c adapter.Classification, err error) string {
	if err != nil {
		if _, ok := affinityFailure(err); ok {
			return ""
		}
		if certificateError(err) || errors.Is(err, ErrLimit) || errors.Is(err, errSSELimit) || errors.Is(err, errSSEProtocol) {
			return ""
		}
		if errors.Is(err, errBeforeSend) {
			if p.Triggers.ConnectBeforeSend {
				return "connect_before_send"
			}
			return ""
		}
		if p.Triggers.AmbiguousTransport && (errors.Is(err, errTransport) || ambiguousRead(err)) {
			return "ambiguous_transport"
		}
		return ""
	}
	switch c.Category {
	case "quota_insufficient":
		if p.Triggers.Quota {
			return "quota"
		}
	case "rate_limited":
		if p.Triggers.RateLimit {
			return "rate_limit"
		}
	case "temporary_unavailable":
		if p.Triggers.TemporaryUnavailable {
			return "temporary_unavailable"
		}
	case "model_unavailable":
		if p.Triggers.ModelUnavailable {
			return "model_unavailable"
		}
	}
	return ""
}

func hasEnabledTarget(b domain.ModelChannel) bool {
	for _, r := range b.Routes {
		if r.Enabled {
			return true
		}
	}
	return false
}
