package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"sort"
	"time"
)

func (s *SQLStore) qualityHeaders(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id, ref string) (map[string]string, error) {
	h := map[string]string{}
	if ref == "" {
		return h, nil
	}
	var nonce, body []byte
	if e := q.QueryRowContext(ctx, `SELECT nonce,ciphertext FROM quality_secrets WHERE id=? AND channel_id=?`, ref, id).Scan(&nonce, &body); e != nil {
		return nil, e
	}
	raw, e := s.openSecret(nonce, body, "quality:v1:"+id+":"+ref)
	if e != nil {
		return nil, e
	}
	e = json.Unmarshal([]byte(raw), &h)
	return h, e
}
func (s *SQLStore) ResolveQualityHeaders(ctx context.Context, id, ref string) (map[string]string, error) {
	return s.qualityHeaders(ctx, s.config, id, ref)
}
func (s *SQLStore) WriteQualitySource(ctx context.Context, id string, req domain.QualitySourceWrite) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		i := findChannel(c, id)
		if i < 0 {
			return nil, domain.ErrNotFound
		}
		src, e := domain.PrepareQualitySource(c.Channels[i], req)
		if e != nil {
			return nil, e
		}
		if src.Auth == "custom" {
			h, e := s.qualityHeaders(ctx, tx, id, src.SecretRef)
			if e != nil {
				return nil, e
			}
			h, e = domain.PatchPricingHeaders(h, req.Headers, req.ClearHeaders)
			if e != nil {
				return nil, e
			}
			if len(req.Headers) > 0 || req.ClearHeaders {
				src.SecretRef = ""
				src.HeaderNames = []string{}
				for k := range h {
					src.HeaderNames = append(src.HeaderNames, k)
				}
				sort.Strings(src.HeaderNames)
				if len(h) > 0 {
					raw, _ := json.Marshal(h)
					ref := newID("qs_")
					nonce, body, e := s.seal(string(raw), "quality:v1:"+id+":"+ref)
					if e != nil {
						return nil, e
					}
					if _, e = tx.ExecContext(ctx, `INSERT INTO quality_secrets(id,channel_id,nonce,ciphertext) VALUES(?,?,?,?)`, ref, id, nonce, body); e != nil {
						return nil, e
					}
					src.SecretRef = ref
				}
			}
		}
		c.Channels[i].QualitySource = &src
		// No revival of stale data after a configuration A -> B -> A sequence.
		if _, e = tx.ExecContext(ctx, `DELETE FROM quality_snapshots WHERE channel_id=?`, id); e != nil {
			return nil, e
		}
		return []domain.AuditEvent{{Action: domain.AuditChannelUpdate, EntityID: id}}, nil
	})
}
func (s *SQLStore) QualitySnapshot(ctx context.Context, id, fp string, hours int) (domain.QualitySnapshot, error) {
	var out domain.QualitySnapshot
	var raw string
	e := s.config.QueryRowContext(ctx, `SELECT result_json FROM quality_snapshots WHERE channel_id=? AND hours=? AND source_fingerprint=?`, id, hours, fp).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, domain.ErrNotFound
	}
	if e != nil {
		return out, e
	}
	e = json.Unmarshal([]byte(raw), &out)
	return out, e
}
func (s *SQLStore) SaveQualitySnapshot(ctx context.Context, id string, rev domain.DraftRevision, fp string, hours int, started int64, out domain.QualitySnapshot) (domain.QualitySnapshot, error) {
	tx, e := s.config.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if e = s.checkClusterTx(ctx, tx, true); e != nil {
		return out, e
	}
	c, current, e := configInTx(ctx, tx)
	if e != nil {
		return out, e
	}
	i := findChannel(&c, id)
	if current != rev || i < 0 || c.Channels[i].QualitySource == nil || !c.Channels[i].QualitySource.Enabled || domain.QualityFingerprint(c.Channels[i]) != fp {
		return out, domain.ErrConflict
	}
	if !domain.ValidQualityHours(hours) {
		return out, domain.Invalid("hours", "invalid_range")
	}
	var prevRaw, prevFP string
	var previous int64
	e = tx.QueryRowContext(ctx, `SELECT result_json,source_fingerprint,started_ns FROM quality_snapshots WHERE channel_id=? AND hours=?`, id, hours).Scan(&prevRaw, &prevFP, &previous)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return out, e
	}
	if e == nil && prevFP == fp {
		if previous > started {
			return out, domain.ErrConflict
		}
		if out.Error != "" {
			var prev domain.QualitySnapshot
			if e = json.Unmarshal([]byte(prevRaw), &prev); e != nil {
				return out, e
			}
			out.Result = prev.Result
		}
	}
	if out.Error != "" {
		out.Error = "获取失败，请检查来源地址、网络或认证后重试。"
	}
	out.LastAttemptAt = time.Unix(0, started).UTC().Format(time.RFC3339Nano)
	raw, e := json.Marshal(out)
	if e != nil {
		return out, e
	}
	if len(raw) > 4<<20 {
		return out, domain.Invalid("quality_snapshot", "too_large")
	}
	var budget int64
	if e = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(length(result_json)),0) FROM quality_snapshots WHERE NOT(channel_id=? AND hours=?)`, id, hours).Scan(&budget); e != nil {
		return out, e
	}
	if budget+int64(len(raw)) > 64<<20 {
		return out, domain.Invalid("quality_snapshot", "storage_budget_exhausted")
	}
	written, e := tx.ExecContext(ctx, `INSERT INTO quality_snapshots(channel_id,hours,source_fingerprint,started_ns,result_json) VALUES(?,?,?,?,?) ON CONFLICT(channel_id,hours) DO UPDATE SET source_fingerprint=excluded.source_fingerprint,started_ns=excluded.started_ns,result_json=excluded.result_json WHERE quality_snapshots.started_ns<=excluded.started_ns`, id, hours, fp, started, string(raw))
	if e != nil {
		return out, e
	}
	if n, err := written.RowsAffected(); err != nil {
		return out, err
	} else if n != 1 {
		return out, domain.ErrConflict
	}
	return out, tx.Commit()
}
