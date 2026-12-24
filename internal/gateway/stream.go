package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"github.com/halfisnine/prism-gate/internal/jsonfield"
	"github.com/halfisnine/prism-gate/internal/snapshot"
)

var errSSELimit = errors.New("SSE inspection or event limit exceeded")
var errSSEProtocol = errors.New("invalid SSE event")
var errFirstResponse = errors.New("first business response timeout")
var errStreamIdle = errors.New("stream idle timeout")
var errStreamWrite = errors.New("upstream stream write failed")

type sseFrame struct {
	raw, data       []byte
	event           string
	heartbeat, done bool
	bareError       bool
	empty           bool
}

// SSE lines may use LF, CRLF or CR. Reads are bounded even if a peer sends an
// unbroken line. A CR is resolved immediately; a subsequent LF is skipped.
type sseReader struct {
	r              *bufio.Reader
	skipLF         bool
	max, capacity  int
	budget         *budget
	reserved       int64
	allowBareError bool
}

func newSSEReader(r io.Reader, first, max int, b *budget) (*sseReader, error) {
	n := int64(first) * 4
	if !b.take(n) {
		return nil, ErrLimit
	}
	return &sseReader{r: bufio.NewReaderSize(r, 16<<10), max: max, capacity: first, budget: b, reserved: n}, nil
}
func (s *sseReader) close() { s.budget.give(s.reserved) }
func (s *sseReader) next(limit int) (sseFrame, error) {
	f := sseFrame{raw: make([]byte, 0, s.capacity)}
	lineStart := 0
	bareStart := -1
	comments, fields, extension, hasEvent := false, false, false, false
	finishBare := func() bool {
		raw := bytes.TrimSpace(f.raw[bareStart:])
		if len(raw) > adapter.MaxErrorBytes || !utf8.Valid(raw) || !json.Valid(raw) {
			return false
		}
		// Accept only a complete structured error, never a bare success payload.
		c := adapter.Classify(domain.Compatible, http.StatusOK, raw, nil)
		if c.Category == "success" {
			return false
		}
		for _, path := range []string{"error", "response.error", "data.error", "event"} {
			if c.Evidence[path+".code"] != "" || c.Evidence[path+".type"] != "" || c.Evidence[path+".message"] != "" {
				f.data, f.bareError = append([]byte(nil), raw...), true
				return true
			}
		}
		return false
	}
	for {
		b, err := s.r.ReadByte()
		if err != nil {
			if bareStart >= 0 && (err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF)) && finishBare() {
				return f, nil
			}
			if bareStart < 0 && s.allowBareError && len(f.data) == 0 && f.event == "" && len(bytes.TrimSpace(f.raw)) > 0 && bytes.TrimSpace(f.raw)[0] == '{' {
				bareStart = 0
				if (err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF)) && finishBare() {
					return f, nil
				}
			}
			if err == io.EOF && len(f.raw) == 1 && f.raw[0] == '\n' && lineStart == 1 {
				f.empty = true
				return f, nil
			}
			if len(f.raw) > 0 && err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return f, err
		}
		if s.skipLF {
			s.skipLF = false
			if b == '\n' {
				if len(f.raw) >= limit {
					return f, errSSELimit
				}
				f.raw = append(f.raw, b)
				lineStart = len(f.raw)
				continue
			}
		}
		if len(f.raw) >= limit || bareStart >= 0 && len(f.raw)-bareStart >= adapter.MaxErrorBytes {
			return f, errSSELimit
		}
		if len(f.raw) == cap(f.raw) {
			if s.capacity >= s.max {
				return f, errSSELimit
			}
			extra := int64(s.max-s.capacity) * 4
			if !s.budget.take(extra) {
				return f, ErrLimit
			}
			s.reserved += extra
			s.capacity = s.max
			grown := make([]byte, len(f.raw), s.capacity)
			copy(grown, f.raw)
			f.raw = grown
		}
		f.raw = append(f.raw, b)
		if b != '\n' && b != '\r' {
			continue
		}
		if b == '\r' {
			s.skipLF = true
		}
		start := lineStart
		line := f.raw[start : len(f.raw)-1]
		lineStart = len(f.raw)
		if bareStart < 0 && s.allowBareError && len(f.data) == 0 && f.event == "" && bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) {
			bareStart = start
		}
		if bareStart >= 0 {
			// A single JSON line is not a frame boundary: another JSON
			// document may follow on the next line. Require an empty line
			// or EOF before trusting the complete error envelope.
			if len(bytes.TrimSpace(line)) == 0 && finishBare() {
				return f, nil
			}
			continue
		}
		if len(line) == 0 {
			if b == '\r' && s.r.Buffered() > 0 {
				peek, _ := s.r.Peek(1)
				if len(peek) > 0 && peek[0] == '\n' {
					if len(f.raw) >= limit {
						return f, errSSELimit
					}
					_, _ = s.r.ReadByte()
					f.raw = append(f.raw, '\n')
					s.skipLF = false
				}
			}
			break
		}
		if line[0] == ':' {
			comments = true
			continue
		}
		fields = true
		name, value, ok := bytes.Cut(line, []byte{':'})
		if !ok {
			value = nil
		}
		if len(value) > 0 && value[0] == ' ' {
			value = value[1:]
		}
		if bytes.Equal(name, []byte("data")) {
			f.data = append(f.data, value...)
			f.data = append(f.data, '\n')
		} else if bytes.Equal(name, []byte("event")) {
			if hasEvent {
				extension = true
			}
			hasEvent = true
			f.event = string(value)
		} else {
			extension = true
		}
	}
	if !utf8.Valid(f.raw) {
		return f, errSSEProtocol
	}
	if len(f.data) == 0 {
		if f.event == "error" || strings.HasSuffix(f.event, ".failed") {
			return f, errSSEProtocol
		}
		f.empty = !fields && !comments
		f.heartbeat = !extension && ((!fields && comments) || f.event == "ping")
		return f, nil
	}
	f.data = f.data[:len(f.data)-1]
	if bytes.Equal(f.data, []byte("[DONE]")) {
		f.done = true
		return f, nil
	}
	if !utf8.Valid(f.data) || !json.Valid(f.data) {
		return f, errSSEProtocol
	}
	kind, _ := jsonfield.Field(f.data, "type")
	f.heartbeat = !extension && (f.event == "" || f.event == "ping") && heartbeatData(f.data, f.event)
	f.done = string(kind) == `"message_stop"`
	return f, nil
}

// Only an empty object on event:ping, or a single type:ping field, is neutral.
// json.Valid has already checked the input; count fields rather than accepting
// last-key-wins decoding of duplicate or mixed business/error fields.
func heartbeatData(raw []byte, event string) bool {
	i := jsonfield.Skip(raw, 0)
	if i >= len(raw) || raw[i] != '{' {
		return false
	}
	i = jsonfield.Skip(raw, i+1)
	if raw[i] == '}' {
		return event == "ping"
	}
	end := jsonfield.EndString(raw, i)
	var key, kind string
	if json.Unmarshal(raw[i:end], &key) != nil || key != "type" {
		return false
	}
	i = jsonfield.Skip(raw, jsonfield.Skip(raw, end)+1)
	end = jsonfield.EndValue(raw, i)
	if json.Unmarshal(raw[i:end], &kind) != nil || kind != "ping" {
		return false
	}
	return raw[jsonfield.Skip(raw, end)] == '}'
}

// idleReader only renews idle time on actual downstream bytes. Comment frames
// cannot renew the independent first-business-event deadline.
// idleReader retains its duration explicitly rather than inspecting timer state.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (r idleReader) Read(p []byte) (int, error) {
	n, e := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(r.idle)
	}
	return n, e
}

func (e *Engine) callStream(ctx context.Context, w http.ResponseWriter, output *streamOutput, destination string, headers http.Header, body []byte, t domain.Timeouts, p domain.Protocol, publicModel string, classify func(int, []byte) adapter.Classification, beforeOutput ...func([]byte) error) (*attemptResponse, error) {
	started := time.Now()
	attemptCtx, cancel := context.WithCancelCause(context.WithValue(ctx, dialTimeoutKey{}, time.Duration(t.Connect)*time.Second))
	defer cancel(nil)
	stopDiagnostic := diagnostic.From(ctx).Watch(attemptCtx, "attempt_context_done")
	defer stopDiagnostic()
	first := time.AfterFunc(time.Duration(t.First)*time.Second, func() { diagnostic.From(ctx).Event("first_response_timeout", ""); cancel(errFirstResponse) })
	defer first.Stop()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, destination, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil
	req.Header = headers
	response, err := e.dispatch(req)
	if err != nil {
		return nil, errors.Join(err, context.Cause(attemptCtx))
	}
	response.Body = diagnostic.From(ctx).Body(response.Body)
	defer response.Body.Close()
	diagnostic.From(ctx).Headers(response.Header)
	result := &attemptResponse{response: response, body: &spool{disk: &e.disk, dir: e.dir, limit: e.config.Limits.ResponseBodyBytes}}
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if media != "text/event-stream" {
		var one [1]byte
		n, readErr := response.Body.Read(one[:])
		first.Stop()
		if n > 0 {
			result.firstByte = time.Since(started)
			_, err = result.body.Write(one[:n])
		}
		if err == nil && readErr != nil && readErr != io.EOF {
			err = readErr
		}
		if err == nil && readErr != io.EOF {
			_, err = io.CopyBuffer(result.body, response.Body, make([]byte, 32<<10))
		}
		if err == nil && response.StatusCode < 400 {
			probe, _ := result.body.prefix(adapter.MaxErrorBytes + 1)
			if classify(response.StatusCode, probe).Category == "success" {
				err = errSSEProtocol
			}
		}
		if err != nil {
			return result, errors.Join(errResponseRead, err, context.Cause(attemptCtx))
		}
		return result, nil
	}
	result.sse = true
	result.classification = adapter.Classification{Category: "success"}
	result.body.limit = 32 << 10 // bounded prefix only; never spool the complete stream
	capture := func(raw []byte) {
		result.totalBytes += int64(len(raw))
		remaining := int(result.body.limit - result.body.size)
		if len(raw) > remaining {
			raw = raw[:remaining]
		}
		if len(raw) > 0 {
			_, _ = result.body.Write(raw)
		}
	}
	idle := time.AfterFunc(time.Duration(t.Idle)*time.Second, func() { diagnostic.From(ctx).Event("stream_idle_timeout", ""); cancel(errStreamIdle) })
	defer idle.Stop()
	reader, err := newSSEReader(idleReader{response.Body, idle, time.Duration(t.Idle) * time.Second}, int(e.config.Limits.SSEFirstBytes), int(e.config.Limits.SSEEventBytes), &e.parse)
	if err != nil {
		result.classification.Category = "provider_error"
		return result, err
	}
	defer reader.close()
	// Keep the existing non-2xx pure-JSON EOF recovery path. Successful SSE
	// responses may contain an unframed JSON error, including after comments.
	reader.allowBareError = response.StatusCode < 400
	controller := http.NewResponseController(w)
	write := func(raw []byte) error {
		if attemptCtx.Err() != nil {
			return context.Cause(attemptCtx)
		}
		_ = controller.SetWriteDeadline(minimumDeadline(ctx, time.Now().Add(120*time.Second)))
		done := make(chan struct{})
		stopWrite := context.AfterFunc(attemptCtx, func() { _ = controller.SetWriteDeadline(time.Now()); close(done) })
		defer func() {
			if !stopWrite() {
				<-done
			}
		}()
		if attemptCtx.Err() != nil {
			return context.Cause(attemptCtx)
		}
		n, err := w.Write(raw)
		diagnostic.From(ctx).Write(n, err)
		result.upstreamBytes += int64(n)
		if err == nil {
			err = controller.Flush()
		}
		if err != nil {
			output.writeFailed = true
			diagnostic.From(ctx).Write(0, err)
			return errors.Join(errStreamWrite, err, context.Cause(attemptCtx))
		}
		return nil
	}
	var aliasReserved int64
	defer func() { e.parse.give(aliasReserved) }()
	for {
		e.parse.give(aliasReserved)
		aliasReserved = 0
		limit := int(e.config.Limits.SSEEventBytes)
		if result.firstByte == 0 {
			limit = int(e.config.Limits.SSEFirstBytes)
		}
		frame, readErr := reader.next(limit)
		capture(frame.raw)
		if attemptCtx.Err() != nil {
			result.classification.Category = "provider_error"
			return result, errors.Join(errResponseRead, context.Cause(attemptCtx))
		}
		if readErr != nil {
			diagnostic.From(ctx).Event("provider_read_end", readErr.Error())
			if readErr == io.EOF && result.committed && result.firstByte > 0 {
				return result, nil
			}
			if readErr == io.EOF {
				readErr = io.ErrUnexpectedEOF
			}
			result.classification = adapter.Classification{Category: "provider_error"}
			return result, errors.Join(errResponseRead, readErr, context.Cause(attemptCtx))
		}
		if frame.empty {
			continue
		}
		diagnostic.From(ctx).Frame(frame.raw, frame.data, frame.heartbeat, frame.done)
		if !frame.heartbeat && result.firstByte == 0 {
			first.Stop()
			result.firstByte = time.Since(started)
		}
		if !frame.heartbeat && len(frame.data) > 0 && !bytes.Equal(frame.data, []byte("[DONE]")) {
			classification := classify(response.StatusCode, frame.data)
			kind, _ := jsonfield.Field(frame.data, "type")
			var name string
			_ = json.Unmarshal(kind, &name)
			if p == domain.Responses && (responseTerminal(name) || responseTerminal(frame.event)) {
				frame.done = true
			}
			if classification.Category == "success" && (frame.event == "error" || strings.HasSuffix(frame.event, ".failed") || name == "error" || strings.HasSuffix(name, ".failed") || hasErrorEnvelope(frame.data)) {
				classification.Category = "provider_error"
			}
			for _, before := range beforeOutput {
				if err := before(frame.data); err != nil {
					result.classification = classification
					if classification.Category == "success" {
						result.classification.Category = "provider_error"
					}
					return result, err
				}
			}
			if classification.Category != "success" {
				savedReserve := reader.reserved
				reader.reserved = 0
				result.releaseStream = func() { reader.budget.give(savedReserve) }
				result.classification = classification
				result.errorData = frame.data
				result.errorFrame = frame.raw
				if frame.bareError {
					// No original SSE frame exists to preserve. Defer protocol
					// framing until after final rules and sequence decoration.
					// Evidence still retains frame.raw unchanged.
					result.errorFrame = nil
				}
				return result, nil
			}
			if p == domain.Responses {
				seq, _ := jsonfield.Field(frame.data, "sequence_number")
				var n int64
				if json.Unmarshal(seq, &n) == nil && n >= 0 && n < domain.MaxRevision {
					result.responseSequence = n
					output.sequence = n
				}
			}
			mergeUsage(&result.usage, responseUsageFor(p, frame.data))
		}
		if !frame.heartbeat {
			aliasReserved = (int64(len(frame.data)) + responseModelGrowth(p, frame.data, publicModel)) * 4
			if !e.parse.take(aliasReserved) {
				aliasReserved = 0
				return result, ErrLimit
			}
			frame.raw = publicResponseFrame(p, frame, publicModel)
		}
		if !result.committed {
			if attemptCtx.Err() != nil {
				return result, errors.Join(errResponseRead, context.Cause(attemptCtx))
			}
			output.start(w, response.StatusCode, frame.heartbeat)
			result.committed = true
		}
		if !frame.heartbeat && !output.businessStarted {
			output.businessStarted = true
			diagnostic.From(ctx).Event("business_output_started", "")
		}
		if err = write(frame.raw); err != nil {
			result.classification.Category = "provider_error"
			return result, err
		}
		if frame.heartbeat {
			reader.allowBareError = true
		}
		if frame.done {
			return result, nil
		}
	}
}
func streamErrorFrame(p domain.Protocol, result finalerror.Result, original []byte, sequence ...int64) []byte {
	if result.Passthrough && len(original) > 0 {
		return replaceErrorFrameData(original, result.Body)
	}
	if p == domain.Responses {
		var envelope struct {
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal([]byte(result.Body), &envelope)
		// Final rules may return a generated error envelope or preserve a
		// native Responses root event / response.error. Read the same native
		// positions supported by finalerror before creating the final event.
		node := []byte(result.Body)
		if child, ok := jsonfield.Field(node, "error"); ok {
			node = child
		} else if response, ok := jsonfield.Field(node, "response"); ok {
			if child, ok := jsonfield.Field(response, "error"); ok {
				node = child
			}
		}
		var detail struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Param   any    `json:"param"`
		}
		_ = json.Unmarshal(node, &detail)
		n := int64(0)
		if len(sequence) > 0 {
			n = sequence[0] + 1
		}
		body, _ := json.Marshal(map[string]any{"type": "error", "sequence_number": n, "code": detail.Code, "message": detail.Message, "param": detail.Param, "request_id": envelope.RequestID})
		return []byte("event: error\ndata: " + string(body) + "\n\n")
	}
	prefix := ""
	if p == domain.Messages || p == domain.Responses {
		prefix = "event: error\n"
	}
	// A JSON envelope is encoded on a single data line; never emit a success marker.
	body := strings.TrimSpace(result.Body)
	if strings.ContainsAny(body, "\r\n") {
		var compact bytes.Buffer
		if json.Compact(&compact, []byte(body)) == nil {
			body = compact.String()
		}
	}
	return []byte(prefix + "data: " + body + "\n\n")
}

// Keep event names, IDs, retry hints and comments, replacing only the JSON data.
// A multiline data value becomes one JSON line; LF, CRLF and CR frames are valid.
func replaceErrorFrameData(original []byte, body string) []byte {
	// Formatting whitespace may originate from multiple provider data lines.
	// It cannot be written as bare newlines inside a single SSE data line.
	if strings.ContainsAny(body, "\r\n") {
		var compact bytes.Buffer
		if json.Compact(&compact, []byte(body)) == nil {
			body = compact.String()
		}
	}
	var out bytes.Buffer
	out.Grow(len(original) + len(body))
	written := false
	for i := 0; i < len(original); {
		end := i
		for end < len(original) && original[end] != '\r' && original[end] != '\n' {
			end++
		}
		next := end
		if next < len(original) {
			next++
			if original[end] == '\r' && next < len(original) && original[next] == '\n' {
				next++
			}
		}
		line := original[i:end]
		if bytes.Equal(line, []byte("data")) || bytes.HasPrefix(line, []byte("data:")) {
			if !written {
				out.WriteString("data: ")
				out.WriteString(strings.TrimSpace(body))
				out.Write(original[end:next])
				written = true
			}
		} else {
			out.Write(original[i:next])
		}
		i = next
	}
	return out.Bytes()
}

func (e *Engine) finishStream(ctx context.Context, w http.ResponseWriter, r *http.Request, p domain.Protocol, meta *Metadata, output *streamOutput, a *attemptResponse, err error, pinned *snapshot.Snapshot, channel string, original []byte, capture func(*FinalRecord)) {
	meta.Status = output.status
	meta.Committed = true
	meta.Usage = a.usage
	if err == nil && a.classification.Category == "success" {
		meta.Reason = ""
		return
	}
	localTimeout := errors.Is(err, errStreamIdle) || errors.Is(err, errFirstResponse) || errors.Is(err, context.DeadlineExceeded)
	deadlinePassed := false
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		deadlinePassed = true
		localTimeout = true
	}
	if r.Context().Err() != nil && !localTimeout {
		meta.Reason = "client_canceled"
		return
	}
	terminal := finalerror.Error{Source: "downstream", Status: a.response.StatusCode, Attempt: meta.Attempts, Body: string(a.errorData)}
	terminal.Category, terminal.Code = finalClassification(a.classification)
	meta.Reason = "downstream_error"
	if err != nil {
		terminal.Source = "local"
		terminal.LocalReason = "internal_error"
		terminal.Body = err.Error()
		meta.Reason = "stream_failed"
		if errors.Is(err, errStreamIdle) {
			meta.Reason = "stream_idle_timeout"
		}
		if errors.Is(err, errFirstResponse) {
			terminal.LocalReason = "total_timeout"
			meta.Reason = "first_response_timeout"
		}
		if errors.Is(err, errSSEProtocol) || errors.Is(err, errSSELimit) {
			meta.Reason = "stream_protocol_error"
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded || deadlinePassed {
			terminal.LocalReason = "total_timeout"
			meta.Reason = "total_timeout"
		}
	}
	result := pinned.ResolveFinal(channel, p, terminal)
	if ae, ok := affinityFailure(err); ok {
		meta.Reason = ae.code
		terminal.Code = ae.code
		result = finalerror.Result{Status: meta.Status, Body: inboundErrorBody(p, ae.status, ae.code, "无法保存后续响应关联，流已结束。"), Passthrough: true, Reason: "outside_scope"}
	}
	e.sendStreamFinal(ctx, w, r, p, meta, output, terminal, result, original, a.errorFrame, err, capture)
}

// Every terminal path after a heartbeat uses the already-started SSE response,
// including routing exhaustion, local failures and a later non-SSE JSON error.
func (e *Engine) sendStreamFinal(ctx context.Context, w http.ResponseWriter, r *http.Request, p domain.Protocol, meta *Metadata, output *streamOutput, terminal finalerror.Error, result finalerror.Result, original, originalFrame []byte, err error, capture func(*FinalRecord)) {
	meta.Status, meta.Committed, meta.BusinessStarted = output.status, true, output.businessStarted
	// The reader reserves memory for the original event, not additional copies of
	// a potentially large error. Reserve decoration/framing before allocating them.
	decorationBudget := int64(len(result.Body))*6 + (128 << 10)
	if e.parse.take(decorationBudget) {
		defer e.parse.give(decorationBudget)
	} else {
		meta.Reason = "parse_budget_exhausted"
		terminal = finalerror.Error{Source: "local", Category: "other", Attempt: meta.Attempts, LocalReason: "internal_error", Status: 503, Body: "错误响应内存预算不足。"}
		result = finalerror.Resolve(p, terminal, nil, nil, nil)
	}
	result.Body = finalerror.WithRequestID(p, result.Body, meta.RequestID)
	frame := streamErrorFrame(p, result, originalFrame, output.sequence)
	result.Body = string(frame)
	result.Status = meta.Status
	meta.Final = makeFinal(meta.Version, terminal, result, r, original)
	capture(meta.Final)
	// Once client writes fail, no second write is attempted. Cancellation/deadline
	// also prevents another frame; the recorded generated frame has WriteError.
	if output.writeFailed || errors.Is(err, errStreamWrite) || ctx.Err() != nil {
		if err != nil {
			meta.Final.WriteError = err.Error()
		} else if ctx.Err() != nil {
			meta.Final.WriteError = ctx.Err().Error()
		} else {
			meta.Final.WriteError = errStreamWrite.Error()
		}
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(minimumDeadline(ctx, time.Now().Add(120*time.Second)))
	_, writeErr := w.Write(frame)
	if writeErr == nil {
		writeErr = controller.Flush()
	}
	if writeErr != nil {
		meta.Final.WriteError = writeErr.Error()
	}
}
