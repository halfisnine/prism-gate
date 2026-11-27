package gateway

import (
	"github.com/halfisnine/prism-gate/internal/adapter"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"net/http"
	"strings"
)

// FinalRecord owns bounded immutable values delivered only after request termination.
type FinalRecord struct {
	DownstreamBody                                                    []byte `json:"downstream_body"`
	DownstreamLength                                                  int64  `json:"downstream_length"`
	DownstreamBodyTruncated                                           bool   `json:"downstream_body_truncated"`
	RawErrorLength, ResponseLength, RequestLength                     int64
	RequestHeaderLength, DownstreamHeaderLength, ResponseHeaderLength int64
	RawErrorBody                                                      []byte            `json:"raw_error_body"`
	RawErrorBodyTruncated                                             bool              `json:"raw_error_body_truncated"`
	DownstreamHeaders                                                 http.Header       `json:"downstream_headers"`
	ResponseHeaders                                                   http.Header       `json:"response_headers"`
	DownstreamHeadersTruncated                                        bool              `json:"downstream_headers_truncated"`
	ResponseHeadersTruncated                                          bool              `json:"response_headers_truncated"`
	WriteError                                                        string            `json:"write_error"`
	Version                                                           domain.VersionID  `json:"config_version"`
	Error                                                             finalerror.Error  `json:"final_error"`
	Response                                                          finalerror.Result `json:"response"`
	ErrorBodyTruncated                                                bool              `json:"error_body_truncated"`
	ResponseBodyTruncated                                             bool              `json:"response_body_truncated"`
	RequestBody                                                       []byte            `json:"request_body"`
	RequestTruncated                                                  bool              `json:"request_truncated"`
	RequestHeaders                                                    http.Header       `json:"request_headers"`
	HeadersTruncated                                                  bool              `json:"headers_truncated"`
}

func makeFinal(version domain.VersionID, err finalerror.Error, result finalerror.Result, r *http.Request, raw []byte) *FinalRecord {
	errorLength, responseLength := int64(len(err.Body)), int64(len(result.Body))
	n := len(err.Body)
	if n > snapshotBodyLimit {
		n = snapshotBodyLimit
	}
	rawError := append([]byte(nil), err.Body[:n]...)
	rawErrorTruncated := err.Incomplete || n < len(err.Body)
	err.Body, err.Incomplete = prefixRecord(err.Body, err.Incomplete)
	var responseTruncated bool
	result.Body, responseTruncated = finalerror.Prefix(result.Body, finalerror.RecordBytes)
	result.Body = strings.Clone(result.Body)
	body, truncated := boundedCopy(raw)
	headers, ht := boundedHeaders(inboundHeaders(r))
	return &FinalRecord{RawErrorLength: errorLength, ResponseLength: responseLength, RequestLength: int64(len(raw)), RequestHeaderLength: headerBytes(inboundHeaders(r)), RawErrorBody: rawError, RawErrorBodyTruncated: rawErrorTruncated, Version: version, Error: err, Response: result, ErrorBodyTruncated: err.Incomplete, ResponseBodyTruncated: responseTruncated, RequestBody: body, RequestTruncated: truncated, RequestHeaders: headers, HeadersTruncated: ht}
}
func prefixRecord(s string, already bool) (string, bool) {
	v, t := finalerror.Prefix(s, finalerror.RecordBytes)
	return string(append([]byte(nil), v...)), already || t
}
func finalClassification(c adapter.Classification) (category, code string) {
	category = "other"
	switch c.Category {
	case "quota_insufficient":
		category = "quota"
	case "auth_error":
		category = "auth"
	case "rate_limited":
		category = "rate_limit"
	}
	for _, path := range []string{"error.code", "response.error.code", "data.error.code", "event.code"} {
		if v := c.Evidence[path]; v != "" {
			code = v
			break
		}
	}
	if code == "model_not_found" || code == "model_not_available" {
		category = "model"
	}
	return
}
