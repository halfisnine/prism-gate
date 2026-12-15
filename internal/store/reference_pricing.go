package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"net/url"
	"sort"
	"strconv"
)

func (s *SQLStore) pricingHeaders(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id, ref string) (map[string]string, error) {
	h := map[string]string{}
	if ref == "" {
		return h, nil
	}
	var nonce, body []byte
	if e := q.QueryRowContext(ctx, `SELECT nonce,ciphertext FROM pricing_secrets WHERE id=? AND channel_id=?`, ref, id).Scan(&nonce, &body); e != nil {
		return nil, e
	}
	raw, e := s.openSecret(nonce, body, "pricing:v1:"+id+":"+ref)
	if e != nil {
		return nil, e
	}
	e = json.Unmarshal([]byte(raw), &h)
	return h, e
}
func (s *SQLStore) ResolvePricingHeaders(ctx context.Context, id, ref string) (map[string]string, error) {
	return s.pricingHeaders(ctx, s.config, id, ref)
}
func (s *SQLStore) WritePricingSource(ctx context.Context, id string, req domain.PricingSourceWrite) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		i := findChannel(c, id)
		if i < 0 {
			return nil, domain.ErrNotFound
		}
		if c.Channels[i].Adapter != domain.NewAPI && c.Channels[i].Adapter != domain.Sub2API {
			return nil, domain.Invalid("pricing_source", "unsupported_adapter")
		}
		req.Source.Format = ""
		if c.Channels[i].Adapter == domain.Sub2API {
			req.Source.Format = "sub2api"
			groupID, err := strconv.ParseInt(req.Source.Group, 10, 64)
			if err != nil || groupID <= 0 || strconv.FormatInt(groupID, 10) != req.Source.Group {
				return nil, domain.Invalid("pricing_source", "sub2api_group_id_required")
			}
		}
		if e := req.Source.Validate(); e != nil {
			return nil, e
		}
		old := c.Channels[i].PricingSource
		req.Source.SecretRef = ""
		req.Source.HeaderNames = nil
		headers := map[string]string{}
		if old != nil {
			req.Source.SecretRef = old.SecretRef
			req.Source.HeaderNames = old.HeaderNames
			if old.SecretRef != "" && !req.ClearHeaders {
				a, _ := url.Parse(old.URL)
				b, _ := url.Parse(req.Source.URL)
				if a.Scheme != b.Scheme || a.Host != b.Host {
					return nil, domain.Invalid("pricing_headers", "clear_for_new_origin")
				}
			}
			var e error
			headers, e = s.pricingHeaders(ctx, tx, id, old.SecretRef)
			if e != nil {
				return nil, e
			}
		}
		headers, e := domain.PatchPricingHeaders(headers, req.Headers, req.ClearHeaders)
		if e != nil {
			return nil, e
		}
		if len(req.Headers) > 0 || req.ClearHeaders {
			req.Source.SecretRef = ""
			req.Source.HeaderNames = []string{}
			for k := range headers {
				req.Source.HeaderNames = append(req.Source.HeaderNames, k)
			}
			sort.Strings(req.Source.HeaderNames)
			if len(headers) > 0 {
				raw, _ := json.Marshal(headers)
				ref := newID("ps_")
				nonce, body, e := s.seal(string(raw), "pricing:v1:"+id+":"+ref)
				if e != nil {
					return nil, e
				}
				if _, e = tx.ExecContext(ctx, `INSERT INTO pricing_secrets(id,channel_id,nonce,ciphertext) VALUES(?,?,?,?)`, ref, id, nonce, body); e != nil {
					return nil, e
				}
				req.Source.SecretRef = ref
			}
		}
		c.Channels[i].PricingSource = &req.Source
		return []domain.AuditEvent{{Action: domain.AuditChannelUpdate, EntityID: id}}, nil
	})
}
func configInTx(ctx context.Context, tx *dbTx) (domain.BusinessConfig, domain.DraftRevision, error) {
	var raw string
	var rev domain.DraftRevision
	query := `SELECT config_json,revision FROM config_drafts WHERE id=1`
	if Immediate(ctx) {
		query = `SELECT v.config_json,v.id FROM app_meta a JOIN config_versions v ON v.id=a.active_version_id WHERE a.id=1`
	}
	e := tx.QueryRowContext(ctx, query).Scan(&raw, &rev)
	if e != nil {
		return domain.BusinessConfig{}, rev, e
	}
	c, e := domain.DecodeConfig([]byte(raw))
	return c, rev, e
}
func (s *SQLStore) SavePricingSnapshot(ctx context.Context, id string, rev domain.DraftRevision, source string, result domain.PricingResult) (domain.PricingResult, error) {
	tx, e := s.config.BeginTx(ctx, nil)
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	if e = s.checkClusterTx(ctx, tx, true); e != nil {
		return result, e
	}
	c, current, e := configInTx(ctx, tx)
	if e != nil {
		return result, e
	}
	i := findChannel(&c, id)
	if current != rev || i < 0 || c.Channels[i].PricingSource == nil || c.Channels[i].PricingSource.Fingerprint() != source {
		return result, domain.ErrConflict
	}
	result.Token = newID("price_")
	result.SourceFingerprint = source
	raw, e := json.Marshal(result)
	if e != nil {
		return result, e
	}
	if len(raw) > 4<<20 {
		return result, domain.Invalid("pricing_snapshot", "too_large")
	}
	var budget int64
	if e = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(length(result_json)),0) FROM pricing_snapshots WHERE channel_id<>?`, id).Scan(&budget); e != nil {
		return result, e
	}
	if budget+int64(len(raw)) > 64<<20 {
		return result, domain.Invalid("pricing_snapshot", "storage_budget_exhausted")
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO pricing_snapshots(channel_id,token,source_fingerprint,result_json) VALUES(?,?,?,?) ON CONFLICT(channel_id) DO UPDATE SET token=excluded.token,source_fingerprint=excluded.source_fingerprint,result_json=excluded.result_json`, id, result.Token, source, string(raw))
	if e != nil {
		return result, e
	}
	// A source snapshot is administrative data, not a new live business version.
	if e = appendAudit(ctx, tx, domain.AuditEvent{Action: domain.AuditChannelUpdate, EntityID: id, DraftRevision: rev}); e != nil {
		return result, e
	}
	return result, tx.Commit()
}
func (s *SQLStore) PricingSnapshot(ctx context.Context, id, fingerprint string) (domain.PricingResult, error) {
	var result domain.PricingResult
	var raw string
	e := s.config.QueryRowContext(ctx, `SELECT result_json FROM pricing_snapshots WHERE channel_id=? AND source_fingerprint=?`, id, fingerprint).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return result, domain.ErrNotFound
	}
	if e != nil {
		return result, e
	}
	e = json.Unmarshal([]byte(raw), &result)
	return result, e
}
func checkPricingSnapshots(ctx context.Context, tx *dbTx, c domain.BusinessConfig, expected map[string]string) error {
	for id, token := range expected {
		if token == "" {
			return domain.ErrConflict
		}
		i := findChannel(&c, id)
		if i < 0 || c.Channels[i].PricingSource == nil {
			return domain.ErrConflict
		}
		var n int
		if e := tx.QueryRowContext(ctx, `SELECT count(*) FROM pricing_snapshots WHERE channel_id=? AND token=? AND source_fingerprint=?`, id, token, c.Channels[i].PricingSource.Fingerprint()).Scan(&n); e != nil {
			return e
		}
		if n != 1 {
			return domain.ErrConflict
		}
	}
	return nil
}
func (s *SQLStore) WriteReference(ctx context.Context, id string, req domain.ReferenceWrite) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		return writeReferenceConfig(ctx, tx, c, id, req)
	})
}
func writeReferenceConfig(ctx context.Context, tx *dbTx, c *domain.BusinessConfig, id string, req domain.ReferenceWrite) ([]domain.AuditEvent, error) {
	i := findModel(c, id)
	if i < 0 {
		return nil, domain.ErrNotFound
	}
	m := &c.Models[i]
	if e := req.Reference.Validate(*m); e != nil {
		return nil, e
	}
	if req.PricingEnabled != nil && !*req.PricingEnabled && req.Price != nil {
		return nil, domain.Invalid("price", "pricing_disabled")
	}
	if req.ReviewMode != "" && req.ReviewMode != "manual" && req.ReviewMode != "calculated" {
		return nil, domain.Invalid("review_mode", "invalid")
	}
	if req.QuoteReference != nil && req.QuoteMapping != m.ReferenceMappingFingerprint() {
		return nil, domain.ErrConflict
	}
	if req.ReviewMode != "" && req.ReviewedMapping != m.ReferenceMappingFingerprint() {
		return nil, domain.ErrConflict
	}
	if e := checkPricingSnapshots(ctx, tx, *c, req.Snapshots); e != nil {
		return nil, e
	}
	if req.ReviewMode == "manual" && req.Price == nil {
		return nil, domain.Invalid("price", "manual_review_requires_price")
	}
	if e := checkPricingSnapshots(ctx, tx, *c, req.ReviewSnapshots); e != nil {
		return nil, e
	}
	if req.ReviewMode == "calculated" {
		evidence, e := referenceEvidence(ctx, tx, *c, *m, req.Reference, req.ReviewSnapshots)
		if e != nil {
			return nil, e
		}
		if evidence.Error != "" || evidence.Warning != "" || evidence.Suggested == nil {
			return nil, domain.Invalid("reference_pricing", "review_requires_valid_calculation")
		}
	}
	m.ReferencePricing = &req.Reference
	events := []domain.AuditEvent{{Action: domain.AuditModel, EntityID: id}}
	pi := findPrice(c, id)
	if req.PricingEnabled != nil && !*req.PricingEnabled {
		if pi >= 0 {
			c.Prices = append(c.Prices[:pi], c.Prices[pi+1:]...)
			events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: id})
		}
	} else if req.Price != nil {
		p := req.Price.Price(id)
		if len(req.Snapshots) > 0 {
			basis := req.Reference
			if req.QuoteReference != nil {
				basis = *req.QuoteReference
			}
			if e := basis.Validate(*m); e != nil {
				return nil, e
			}
			evidence, e := referenceEvidence(ctx, tx, *c, *m, basis, req.Snapshots)
			if e != nil {
				return nil, e
			}
			if req.QuoteReference != nil && (evidence.Error != "" || evidence.Suggested == nil) {
				return nil, domain.Invalid("snapshots", "incomplete_quote_basis")
			}
			p.ReferenceEvidence = evidence
		}
		if e := p.ValidatePublish(); e != nil {
			return nil, e
		}
		if pi < 0 {
			c.Prices = append(c.Prices, p)
		} else {
			c.Prices[pi] = p
		}
		events = append(events, domain.AuditEvent{Action: domain.AuditPrice, EntityID: id})
	} else if req.PricingEnabled != nil && *req.PricingEnabled && pi < 0 {
		return nil, domain.Invalid("price", "required_when_enabled")
	}
	if req.ReviewMode != "" {
		m.RepricingRequired = false
		m.PricingReviewedMapping = m.ReferenceMappingFingerprint()
	}
	return events, nil
}

func referenceEvidence(ctx context.Context, tx *dbTx, c domain.BusinessConfig, m domain.Model, rule domain.ReferencePricing, snapshots map[string]string) (*domain.ReferenceEvidence, error) {
	evidence := &domain.ReferenceEvidence{MappingFingerprint: m.ReferenceMappingFingerprint(), Rule: &rule, Snapshots: snapshots, SourceFingerprints: map[string]string{}, Items: []domain.ReferenceItem{}}
	prices := map[string]domain.PricingResult{}
	for channel, token := range snapshots {
		var raw string
		if e := tx.QueryRowContext(ctx, `SELECT result_json FROM pricing_snapshots WHERE channel_id=? AND token=?`, channel, token).Scan(&raw); e != nil {
			return nil, e
		}
		var snap domain.PricingResult
		if e := json.Unmarshal([]byte(raw), &snap); e != nil {
			return nil, e
		}
		prices[channel] = snap
		evidence.SourceFingerprints[channel] = snap.SourceFingerprint
	}
	for _, target := range rule.Targets {
		if !target.Enabled || target.Weight == 0 {
			continue
		}
		binding, route, _ := m.ReferenceTarget(target)
		ci := findChannel(&c, binding.ChannelID)
		it := domain.ReferenceItem{ReferenceTarget: target, ChannelID: binding.ChannelID, ChannelName: c.Channels[ci].Name, DownstreamName: route.DownstreamName, Status: "missing_price"}
		snap := prices[binding.ChannelID]
		it.FetchedAt = snap.FetchedAt
		for _, sourcePrice := range snap.Items {
			if sourcePrice.ModelName == route.DownstreamName {
				copy := sourcePrice
				it.Price = &copy
				it.Status = "included"
				if sourcePrice.Error != "" {
					it.Status = sourcePrice.Error
				}
				if sourcePrice.BillingType != "" && sourcePrice.BillingType != rule.BillingType {
					it.Status = "different_billing"
				}
				break
			}
		}
		evidence.Items = append(evidence.Items, it)
	}
	result, e := domain.ReferenceAverage(rule, evidence.Items)
	if e != nil {
		return nil, e
	}
	evidence.Reference = result.Reference
	evidence.Suggested = result.Suggested
	evidence.Error = result.Error
	evidence.Warning = result.Warning
	return evidence, nil
}

func (s *SQLStore) WritePricingExport(ctx context.Context, req domain.PricingExportWrite) (domain.Draft, error) {
	return s.MutateDraft(ctx, req.DraftRevision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		if e := req.Export.Validate(); e != nil {
			return nil, e
		}
		c.Settings.PricingExport = req.Export
		if e := c.ValidatePricingExport(); e != nil {
			return nil, e
		}
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	})
}
