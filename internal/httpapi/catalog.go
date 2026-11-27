package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func (s *Server) publicSnapshot(w http.ResponseWriter, r *http.Request, pricing bool) {
	if !pricing && !s.auth.authorized(r, false) {
		s.protocolError(w, r, 401, "unauthorized", "上游凭证无效或缺失。")
		return
	}
	if s.draining.Load() {
		s.protocolError(w, r, 503, "draining", "服务正在停止。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	h, err := s.snapshots.AcquireActive(ctx)
	if err != nil {
		s.protocolError(w, r, 503, "config_unavailable", "无法读取活动配置。")
		return
	}
	defer h.Release()
	version := h.Snapshot.Version()
	p := domain.Chat
	if r.URL.Path == "/v1beta/models" {
		p = domain.Gemini
	} else if r.Header.Get("Anthropic-Version") != "" {
		p = domain.Messages
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		s.protocolError(w, r, 400, "invalid_pagination", "分页参数无效。")
		return
	}
	for _, values := range q {
		if len(values) > 1 {
			s.protocolError(w, r, 400, "invalid_pagination", "不接受重复分页参数。")
			return
		}
	}
	var raw []byte
	if pricing {
		raw, err = h.Snapshot.Catalog().Pricing(version)
	} else if strings.HasPrefix(r.URL.Path, "/v1/models/") {
		var ok bool
		raw, ok = h.Snapshot.Catalog().Single(strings.TrimPrefix(r.URL.Path, "/v1/models/"), p)
		if !ok {
			s.protocolError(w, r, 404, "model_not_found", "模型未发布或不支持此协议。")
			return
		}
	} else {
		limitName := "limit"
		tokenName := "cursor"
		if p == domain.Gemini {
			limitName = "pageSize"
			tokenName = "pageToken"
		}
		limit := 50
		if p == domain.Gemini {
			limit = 100
		}
		if q.Get(limitName) != "" {
			limit, err = strconv.Atoi(q.Get(limitName))
		}
		token, before := q.Get(tokenName), ""
		if p == domain.Messages {
			if q.Get("after_id") != "" && q.Get("before_id") != "" {
				err = fmt.Errorf("conflicting native cursors")
			}
			if q.Get("after_id") != "" {
				token = "after"
				before = q.Get("after_id")
			} else {
				before = q.Get("before_id")
			}
		}
		if err == nil {
			if p == domain.Chat && q.Get("limit") == "" && token == "" {
				raw, err = h.Snapshot.Catalog().Complete(version)
			} else {
				raw, err = h.Snapshot.Catalog().List(version, p, token, limit, before)
			}
		}
	}
	if err != nil {
		s.protocolError(w, r, 400, "invalid_pagination", "分页游标、版本或页大小无效，请重新拉取。")
		return
	}
	digest := sha256.Sum256([]byte(r.URL.Path + "/" + string(p) + "/" + q.Encode()))
	etag := fmt.Sprintf(`"pg-v%d-%x"`, version, digest[:8])
	w.Header().Set("X-PrismGate-Config-Version", strconv.FormatInt(int64(version), 10))
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Add("Vary", "Anthropic-Version")
	if pricing {
		w.Header().Set("Cache-Control", "public, no-cache")
	}
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(200)
	_, _ = w.Write(raw)
}
func (s *Server) models(w http.ResponseWriter, r *http.Request)  { s.publicSnapshot(w, r, false) }
func (s *Server) pricing(w http.ResponseWriter, r *http.Request) { s.publicSnapshot(w, r, true) }

func (s *Server) catalogPreview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	h, err := s.snapshots.AcquireActive(ctx)
	if err != nil {
		s.storageError(w)
		return
	}
	defer h.Release()
	version := h.Snapshot.Version()
	models, err := h.Snapshot.Catalog().Complete(version)
	if err != nil {
		s.storageError(w)
		return
	}
	pricing, err := h.Snapshot.Catalog().Pricing(version)
	if err != nil {
		s.storageError(w)
		return
	}
	data(w, map[string]any{"config_version": version, "models": json.RawMessage(models), "pricing": json.RawMessage(pricing)})
}
