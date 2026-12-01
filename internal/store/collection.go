package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func draftIPPredicate(pg bool) string {
	if pg {
		return `EXISTS(SELECT 1 FROM config_drafts d,jsonb_array_elements(d.config_json::jsonb->'channels') c,jsonb_each_text(c->'ip_rewrite'->'bindings') b WHERE c->>'id'=i.channel_id AND b.value=i.address)`
	}
	return `EXISTS(SELECT 1 FROM config_drafts d,json_each(d.config_json,'$.channels') c,json_each(c.value,'$.ip_rewrite.bindings') b WHERE json_extract(c.value,'$.id')=i.channel_id AND CAST(b.value AS TEXT)=i.address)`
}

// CollectResources takes the same database transaction lock as publication,
// allocation and affinity writes. Batch limits prevent a cleanup from becoming
// an unbounded stop-the-world operation. Logs/audit retention is separate.
func (s *SQLStore) CollectResources(ctx context.Context, expected domain.DraftRevision, inUse []domain.VersionID) (domain.ResourceCollection, error) {
	result := domain.ResourceCollection{}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, true); err != nil {
		return result, err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return result, err
	}
	result.CollectedAt = now
	if _, err = tx.ExecContext(ctx, `DELETE FROM tool_retention WHERE key_id IN(SELECT key_id FROM tool_retention WHERE retain_until<=? LIMIT 500)`, now.UnixNano()); err != nil {
		return result, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT revision FROM config_drafts WHERE id=1`).Scan(&result.DraftRevision); err != nil {
		return result, err
	}
	authorityRevision := result.DraftRevision
	if Immediate(ctx) {
		if err = tx.QueryRowContext(ctx, `SELECT active_version_id FROM app_meta WHERE id=1`).Scan(&authorityRevision); err != nil {
			return result, err
		}
	}
	if expected != 0 && authorityRevision != expected {
		return result, domain.ErrConflict
	}
	local := map[domain.VersionID]bool{}
	for _, id := range inUse {
		local[id] = true
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM response_affinities WHERE (protocol,upstream_slot,response_hash) IN(SELECT protocol,upstream_slot,response_hash FROM response_affinities WHERE expires_at<=? LIMIT 500)`, now.UnixNano()); err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT l.version_id FROM version_lifetimes l JOIN app_meta a ON a.id=1 WHERE l.version_id<>a.active_version_id AND l.retired_ns>0 AND l.retain_until<=? AND l.resources_released=0 AND NOT EXISTS(SELECT 1 FROM version_members m JOIN response_affinities f ON f.key_id=m.key_id WHERE m.version_id=l.version_id AND f.expires_at>?) AND NOT EXISTS(SELECT 1 FROM version_members m JOIN tool_retention t ON t.key_id=m.key_id WHERE m.version_id=l.version_id AND t.retain_until>?) ORDER BY l.version_id LIMIT 50`, now.UnixNano(), now.UnixNano(), now.UnixNano())
	if err != nil {
		return result, err
	}
	ids := []domain.VersionID{}
	for rows.Next() {
		var id domain.VersionID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return result, err
		}
		if !local[id] {
			ids = append(ids, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		if _, err = tx.ExecContext(ctx, `UPDATE version_lifetimes SET resources_released=1 WHERE version_id=?`, id); err != nil {
			return result, err
		}
		result.VersionsReleased++
	}
	// Remove stale draft binding references of retired members only after every
	// published/retained version and live affinity has stopped owning that key.
	draft, err := referencedDraft(ctx, tx)
	if err != nil {
		return result, err
	}
	members := map[string]bool{}
	for _, k := range draft.Keys {
		members[k.ID] = true
	}
	var active, legacyBase domain.VersionID
	if err = tx.QueryRowContext(ctx, `SELECT a.active_version_id,d.base_version_id FROM app_meta a JOIN config_drafts d ON d.id=1 WHERE a.id=1`).Scan(&active, &legacyBase); err != nil {
		return result, err
	}
	// Live maintenance preserves the archived payload verbatim, even if it
	// contains retired bindings. Explicit legacy maintenance retains its old
	// cleanup behavior only while its base is still the active version.
	preservePending := Immediate(ctx) || legacyBase != active
	draftChanged := false
	for i := range draft.Channels {
		if preservePending {
			break
		}
		ch := &draft.Channels[i]
		for key := range ch.IPRewrite.Bindings {
			if members[key] {
				continue
			}
			var retained bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM version_members m JOIN version_lifetimes l ON l.version_id=m.version_id WHERE m.key_id=? AND l.resources_released=0) OR EXISTS(SELECT 1 FROM response_affinities WHERE key_id=? AND expires_at>?) OR EXISTS(SELECT 1 FROM tool_retention WHERE key_id=? AND retain_until>?)`, key, key, now.UnixNano(), key, now.UnixNano()).Scan(&retained); err != nil {
				return result, err
			}
			if !retained {
				delete(ch.IPRewrite.Bindings, key)
				draftChanged = true
			}
		}
	}
	if draftChanged {
		encoded, _ := json.Marshal(draft)
		if _, err = tx.ExecContext(ctx, `UPDATE config_drafts SET revision=revision+1,config_json=? WHERE id=1 AND revision=?`, string(encoded), result.DraftRevision); err != nil {
			return result, err
		}
		result.DraftRevision++
	}
	rows, err = tx.QueryContext(ctx, `SELECT i.channel_id,i.address FROM ip_claims i WHERE NOT EXISTS(SELECT 1 FROM version_bindings b JOIN version_lifetimes l ON l.version_id=b.version_id WHERE b.channel_id=i.channel_id AND b.address=i.address AND l.resources_released=0) AND NOT `+draftIPPredicate(tx.pg)+` AND NOT EXISTS(SELECT 1 FROM response_affinities f WHERE f.key_id=i.key_id AND f.expires_at>?) AND NOT EXISTS(SELECT 1 FROM tool_retention t WHERE t.key_id=i.key_id AND t.retain_until>?) ORDER BY i.channel_id,i.address LIMIT 500`, now.UnixNano(), now.UnixNano())
	if err != nil {
		return result, err
	}
	type ip struct{ ch, address string }
	ips := []ip{}
	for rows.Next() {
		var v ip
		if err = rows.Scan(&v.ch, &v.address); err != nil {
			rows.Close()
			return result, err
		}
		ips = append(ips, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	for _, v := range ips {
		if _, err = tx.ExecContext(ctx, `DELETE FROM ip_claims WHERE channel_id=? AND address=?`, v.ch, v.address); err != nil {
			return result, err
		}
		result.IPsReleased++
	}
	// Materialize the bounded draft membership once. Parsing a multi-megabyte
	// draft separately for every secret exceeds the low-CPU maintenance deadline.
	draftKeys := `SELECT json_extract(draft_key.value,'$.id') AS id FROM config_drafts d,json_each(d.config_json,'$.keys') draft_key UNION SELECT b.key AS id FROM config_drafts d,json_each(d.config_json,'$.channels') ch,json_each(ch.value,'$.ip_rewrite.bindings') b`
	if tx.pg {
		draftKeys = `SELECT draft_key->>'id' AS id FROM config_drafts d,jsonb_array_elements(d.config_json::jsonb->'keys') draft_key UNION SELECT b.key AS id FROM config_drafts d,jsonb_array_elements(d.config_json::jsonb->'channels') ch,jsonb_each_text(ch->'ip_rewrite'->'bindings') b`
	}
	rows, err = tx.QueryContext(ctx, `WITH draft_keys AS MATERIALIZED (`+draftKeys+`) SELECT k.id FROM key_secrets k WHERE NOT EXISTS(SELECT 1 FROM draft_keys d WHERE d.id=k.id) AND NOT EXISTS(SELECT 1 FROM version_members m JOIN version_lifetimes l ON l.version_id=m.version_id WHERE m.key_id=k.id AND l.resources_released=0) AND NOT EXISTS(SELECT 1 FROM response_affinities f WHERE f.key_id=k.id AND f.expires_at>?) AND NOT EXISTS(SELECT 1 FROM tool_retention t WHERE t.key_id=k.id AND t.retain_until>?) ORDER BY k.seq LIMIT 100`, now.UnixNano(), now.UnixNano())
	if err != nil {
		return result, err
	}
	keys := []string{}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return result, err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	for _, key := range keys {
		for _, table := range []string{"key_labels", "key_states", "key_secrets"} {
			column := "key_id"
			if table == "key_secrets" {
				column = "id"
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+column+`=?`, key); err != nil {
				return result, err
			}
		}
		result.SecretsReleased++
	}
	rows, err = tx.QueryContext(ctx, `SELECT l.version_id FROM version_lifetimes l WHERE l.resources_released=1 AND l.version_id<>(SELECT base_version_id FROM config_drafts WHERE id=1) AND l.version_id<(SELECT MIN(id) FROM(SELECT id FROM config_versions ORDER BY id DESC LIMIT 30) newest) ORDER BY l.version_id LIMIT 50`)
	if err != nil {
		return result, err
	}
	ids = nil
	for rows.Next() {
		var id domain.VersionID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return result, err
		}
		if !local[id] {
			ids = append(ids, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		for _, table := range []string{"version_bindings", "version_members", "version_lifetimes", "config_versions"} {
			column := "version_id"
			if table == "config_versions" {
				column = "id"
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+column+`=?`, id); err != nil {
				return result, err
			}
		}
		result.VersionsDeleted++
	}
	if result.VersionsReleased+result.VersionsDeleted+result.IPsReleased+result.SecretsReleased > 0 || draftChanged {
		if err = appendAudit(ctx, tx, domain.AuditEvent{Action: domain.AuditCollect, EntityID: "resources", DraftRevision: result.DraftRevision, Details: domain.AuditDetails{Retired: result.VersionsReleased, IPsReleased: result.IPsReleased, SecretsReleased: result.SecretsReleased, VersionsDeleted: result.VersionsDeleted}}); err != nil {
			return result, err
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.ResourceCollection{}, err
	}
	return result, nil
}
func (s *SQLStore) VersionLifetimes(ctx context.Context, before domain.VersionID) ([]domain.VersionLifetime, error) {
	rows, err := s.config.QueryContext(ctx, `SELECT version_id,max_seconds,retired_ns,retain_until,resources_released FROM version_lifetimes WHERE (?=0 OR version_id<?) ORDER BY version_id DESC LIMIT 50`, before, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.VersionLifetime{}
	for rows.Next() {
		var v domain.VersionLifetime
		var retired, until int64
		if err = rows.Scan(&v.VersionID, &v.MaxSeconds, &retired, &until, &v.ResourcesReleased); err != nil {
			return nil, err
		}
		if retired > 0 {
			t := time.Unix(0, retired).UTC()
			v.RetiredAt = &t
		}
		if until > 0 {
			t := time.Unix(0, until).UTC()
			v.RetainUntil = &t
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *SQLStore) IPReservations(ctx context.Context, key string) ([]domain.IPReservation, error) {
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	draft, err := referencedDraft(ctx, tx)
	if err != nil {
		return nil, err
	}
	type item struct {
		address string
		until   int64
		active  int
	}
	rows, err := tx.QueryContext(ctx, `SELECT i.address,COALESCE(MAX(l.retain_until),0),COALESCE(MAX(CASE WHEN l.retired_ns=0 AND l.resources_released=0 THEN 1 ELSE 0 END),0) FROM ip_claims i LEFT JOIN version_bindings b ON b.channel_id=i.channel_id AND b.address=i.address AND b.key_id=i.key_id LEFT JOIN version_lifetimes l ON l.version_id=b.version_id AND l.resources_released=0 WHERE i.key_id=? GROUP BY i.address ORDER BY i.address LIMIT 200`, key)
	if err != nil {
		return nil, err
	}
	items := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.address, &v.until, &v.active); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	var affinityEnd int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(expires_at),0) FROM response_affinities WHERE key_id=?`, key).Scan(&affinityEnd); err != nil {
		return nil, err
	}
	var toolEnd int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(retain_until),0) FROM tool_retention WHERE key_id=?`, key).Scan(&toolEnd); err != nil {
		return nil, err
	}
	out := []domain.IPReservation{}
	for _, v := range items {
		r := domain.IPReservation{Address: v.address, Reason: "旧版本保留中"}
		draftRef := false
		for _, member := range draft.Keys {
			if member.ID != key {
				continue
			}
			for _, ch := range draft.Channels {
				if ch.ID == member.ChannelID && ch.IPRewrite.Bindings[key] == v.address {
					draftRef = true
				}
			}
		}
		if v.active != 0 {
			r.Reason = "当前发布引用"
		} else if draftRef {
			r.Reason = "草稿引用"
		} else {
			if affinityEnd > v.until {
				v.until = affinityEnd
				r.Reason = "会话关联保留中"
			}
			if toolEnd > v.until {
				v.until = toolEnd
				r.Reason = "工具请求保留中"
			}
			if v.until > 0 {
				at := time.Unix(0, v.until).UTC()
				r.ReleaseAfter = &at
			}
		}
		out = append(out, r)
	}
	return out, tx.Commit()
}
