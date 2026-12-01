package gateway

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"mime"
	"net/http"
	"strings"
)

type managementTestKey struct{}
type managementTestCall struct {
	baseVersion domain.VersionID
	draft       *snapshot.Snapshot
	revision    *domain.DraftRevision
	expected    domain.VersionID
	metadata    Metadata
	writer      *testResponseWriter
}
type testResponseWriter struct {
	stream *adapter.ProbeStream
	header http.Header
	status int
	body   []byte
	size   int64
}

func (w *testResponseWriter) Header() http.Header { return w.header }
func (w *testResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *testResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	w.size += int64(len(p))
	n := (32 << 10) - len(w.body)
	if n > len(p) {
		n = len(p)
	}
	w.body = append(w.body, p[:n]...)
	if w.stream != nil {
		media, _, _ := mime.ParseMediaType(w.header.Get("Content-Type"))
		if media == "text/event-stream" {
			return w.stream.Write(p)
		}
	}
	return len(p), nil
}

func (w *testResponseWriter) FlushError() error { return nil }
func (w *testResponseWriter) describe(p domain.Protocol) domain.ProbeResult {
	if w.stream != nil && strings.HasPrefix(w.header.Get("Content-Type"), "text/event-stream") {
		return w.stream.Result(w.status)
	}
	out := adapter.DescribeProbe(p, w.status, w.body, w.size > int64(len(w.body)))
	out.Stream = w.stream != nil
	return out
}

// TestInference is reachable only after management authentication. It uses the
// same engine/admission/selectors/state authorization as ordinary inference.
// The private context marker cannot be supplied by client headers or JSON.
func (e *Engine) TestInference(r *http.Request, p domain.Protocol, expected domain.VersionID) domain.ProbeResult {
	return e.testInference(r, p, &managementTestCall{expected: expected})
}

// TestDraftInference uses an unpublished immutable snapshot and request-local
// selectors. It never publishes, changes Key state or persists Responses IDs.
func (e *Engine) TestDraftInference(r *http.Request, p domain.Protocol, draft *snapshot.Snapshot, revision domain.DraftRevision) domain.ProbeResult {
	return e.testInference(r, p, &managementTestCall{draft: draft, revision: &revision})
}

func (e *Engine) TestCandidateInference(r *http.Request, p domain.Protocol, candidate *snapshot.Snapshot, base domain.VersionID) domain.ProbeResult {
	revision := domain.DraftRevision(base)
	return e.testInference(r, p, &managementTestCall{draft: candidate, revision: &revision, baseVersion: base})
}

func (e *Engine) testInference(r *http.Request, p domain.Protocol, call *managementTestCall) domain.ProbeResult {
	writer := &testResponseWriter{header: http.Header{}}
	if sink := adapter.ProbeDeltaSink(r.Context()); sink != nil {
		writer.stream = adapter.NewProbeStream(p, sink)
	}
	call.writer = writer
	e.Inference(writer, r.WithContext(context.WithValue(r.Context(), managementTestKey{}, call)), "management", p)
	m := call.metadata
	out := writer.describe(p)
	out.RequestID, out.Source, out.DurationMS, out.ChannelID, out.TargetName, out.KeyID, out.Attempts = m.RequestID, "model_test", m.Duration.Milliseconds(), m.Channel, m.TargetName, m.KeyID, m.Attempts
	out.Usage = m.Usage
	out.DraftRevision = call.revision
	out.TestConfigSource = m.TestConfigSource
	out.TestBaseVersion = m.TestBaseVersion
	if call.baseVersion > 0 {
		out.DraftRevision = nil
	}
	if call.baseVersion > 0 {
		out.Warning = strings.TrimSpace(out.Warning + " 编辑内容测试不保存配置、不改变实际Key启停状态，也不写Responses会话；欠费重试和故障切换仅作用于本次测试。")
	} else if call.revision != nil {
		out.Warning = strings.TrimSpace(out.Warning + " 草稿测试不发布配置、不改变实际Key启停状态；欠费换Key和故障切换仅作用于本次测试。")
	}
	if m.Version > 0 {
		v := m.Version
		out.Version = &v
	}
	if m.Reason != "" {
		out.Success = false
		out.Category = m.Reason
		if out.ErrorBody == "" {
			out.ErrorBody = out.ResponseBody
		}
	}
	return out
}

// NewManagementRequestID uses the same collision-resistant IDs as inference.
func NewManagementRequestID() string { return newRequestID() }
