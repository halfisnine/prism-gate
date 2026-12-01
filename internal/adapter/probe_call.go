package adapter

import (
	"context"
	"errors"
	"io"
	"mime"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func (c *ToolClient) ProbeConversation(ctx context.Context, ch domain.Channel, p domain.Protocol, keyID, secret, model string, messages []domain.ProbeMessage, maximum int, stream bool) (domain.ProbeResult, ProbeTrace, error) {
	trace := ProbeTrace{Messages: messages, Maximum: maximum, Stream: stream}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, probeOptionsKey{}, &trace), ProbeTimeout)
	defer cancel()
	if !stream {
		out, err := c.Probe(ctx, ch, p, keyID, secret, model)
		return out, trace, err
	}
	started := time.Now()
	parser := NewProbeStream(p, ProbeDeltaSink(ctx))
	out := domain.ProbeResult{Stream: true}
	response, err := c.do(ctx, ch, p, keyID, secret, model, false, "")
	if err != nil {
		if errors.Is(err, ErrUnsupported) || errors.Is(err, ErrToolAuthorization) {
			return out, trace, err
		}
		out.Category, out.ErrorBody = "transport_error", err.Error()
	} else {
		defer response.Body.Close()
		out.Status, trace.ResponseHeaders = response.StatusCode, response.Header.Clone()
		media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
		if media != "text/event-stream" || response.StatusCode < 200 || response.StatusCode >= 300 {
			raw, readErr := io.ReadAll(io.LimitReader(response.Body, probeDisplayLimit+1))
			trace.ResponseBytes, trace.Raw = int64(len(raw)), raw[:min(len(raw), probeDisplayLimit)]
			out = DescribeProbe(p, response.StatusCode, trace.Raw, len(raw) > probeDisplayLimit)
			rules, _ := domain.CompileQuotaRules(ch.QuotaRules)
			trace.Classification = Classify(ch.Adapter, response.StatusCode, trace.Raw, rules)
			out.Stream, out.Success, out.ResponseValid = true, false, false
			out.Category, out.ErrorBody = trace.Classification.Category, string(trace.Raw)
			if out.Category == "success" {
				out.Category, out.Warning = "stream_protocol_error", "服务商没有返回所请求的流式响应。"
			}
			if readErr != nil {
				out.Category = "read_error"
			}
		} else {
			buffer := make([]byte, 4096)
			for {
				n, readErr := response.Body.Read(buffer)
				trace.ResponseBytes += int64(n)
				if n > 0 {
					_, err = parser.Write(buffer[:n])
				}
				if err != nil || readErr != nil {
					if err == nil && readErr != io.EOF {
						err = readErr
					}
					break
				}
				// Gemini may send usage after finishReason, so drain to EOF there.
				if parser.failed || parser.invalid || (parser.done && p != domain.Gemini) {
					break
				}
			}
			out = parser.Result(response.StatusCode)
			trace.Raw = []byte(out.ResponseBody)
			trace.Classification = Classification{Category: out.Category}
			if out.ErrorBody != "" {
				rules, _ := domain.CompileQuotaRules(ch.QuotaRules)
				classification := Classify(ch.Adapter, response.StatusCode, []byte(out.ErrorBody), rules)
				if classification.Category != "success" {
					trace.Classification, out.Category = classification, classification.Category
				}
			}
			if err != nil {
				out.Success, out.Category, out.ErrorBody = false, "read_error", err.Error()
			}
		}
	}
	if ctx.Err() != nil {
		out.Success, out.Category = false, "timeout"
		if errors.Is(ctx.Err(), context.Canceled) {
			out.Category = "client_canceled"
		}
		out.ErrorBody = ctx.Err().Error()
	}
	out.DurationMS = time.Since(started).Milliseconds()
	return out, trace, nil
}
