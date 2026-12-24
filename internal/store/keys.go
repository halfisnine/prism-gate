package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func validKeyLabels(name, note string) bool {
	return (name == "" || domain.ValidName(name, 128)) && len(note) <= 1024 && utf8.ValidString(note) && !strings.ContainsRune(note, 0)
}
func (s *SQLStore) insertKey(ctx context.Context, tx *dbTx, c *domain.BusinessConfig, channel, credential, name, note string) (domain.KeyConfig, bool, error) {
	var existing string
	err := tx.QueryRowContext(ctx, `SELECT id FROM key_secrets WHERE channel_id=? AND fingerprint=?`, channel, s.fingerprint(channel, credential)).Scan(&existing)
	if err == nil {
		return domain.KeyConfig{ID: existing}, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.KeyConfig{}, false, err
	}
	key := domain.KeyConfig{ID: newID("key_"), ChannelID: channel, Name: name, Note: note, SecretRef: newID("secret_")}
	if key.Name == "" {
		key.Name = "Key " + key.ID[len(key.ID)-6:]
	}
	nonce, body, err := s.seal(credential, "key:v1:"+key.ID+":"+channel+":"+key.SecretRef)
	if err != nil {
		return key, false, err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO key_secrets(id,channel_id,secret_ref,key_version,nonce,ciphertext,fingerprint,created_at) VALUES(?,?,?,1,?,?,?,?)`, key.ID, channel, key.SecretRef, nonce, body, s.fingerprint(channel, credential), stamp)
	if err != nil {
		return key, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO key_states(key_id,enabled,revision,updated_at) VALUES(?,1,1,?)`, key.ID, stamp); err != nil {
		return key, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO key_labels(key_id,name,note) VALUES(?,?,?)`, key.ID, key.Name, key.Note); err != nil {
		return key, false, err
	}
	c.Keys = append(c.Keys, key)
	return key, true, nil
}
func (s *SQLStore) ImportKeys(ctx context.Context, req domain.KeyImport) (domain.ImportResult, error) {
	result := domain.ImportResult{Items: []domain.ImportItem{}}
	if req.Format != "single" && req.Format != "lines" && req.Format != "file" {
		return result, domain.Invalid("format", "invalid")
	}
	if !validKeyLabels(req.Name, req.Note) || len(req.Content) > 1<<20 || !utf8.ValidString(req.Content) {
		return result, domain.Invalid("content", "invalid")
	}
	lines := strings.Split(req.Content, "\n")
	if req.Format == "single" {
		lines = []string{req.Content}
	}
	if len(lines) > domain.MaxImportItems+1 {
		return result, domain.Invalid("content", "too_many_lines")
	}
	count := 0
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	if count == 0 || count > domain.MaxImportItems {
		return result, domain.Invalid("content", "invalid_count")
	}
	draft, err := s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		if findChannel(c, req.ChannelID) < 0 {
			return nil, domain.Invalid("channel_id", "not_found")
		}
		events := []domain.AuditEvent{}
		for i, line := range lines {
			credential := strings.TrimSpace(line)
			if credential == "" {
				continue
			}
			item := domain.ImportItem{Line: i + 1, Status: "invalid", Code: "invalid_credential"}
			if !domain.ValidCredential(credential) {
				result.Invalid++
				result.Items = append(result.Items, item)
				continue
			}
			key, created, err := s.insertKey(ctx, tx, c, req.ChannelID, credential, req.Name, req.Note)
			if err != nil {
				return nil, err
			}
			item.KeyID = key.ID
			item.Code = ""
			item.Status = "duplicate"
			if created {
				item.Status = "created"
				result.Created++
				events = append(events, domain.AuditEvent{Action: domain.AuditImport, EntityID: key.ID, Details: domain.AuditDetails{Created: 1}})
			} else {
				result.Duplicate++
			}
			result.Items = append(result.Items, item)
		}
		events = append(events, domain.AuditEvent{Action: domain.AuditImport, EntityID: req.ChannelID, Details: domain.AuditDetails{Created: result.Created, Duplicate: result.Duplicate, Invalid: result.Invalid}})
		more, err := allocateIPs(ctx, tx, c, findChannel(c, req.ChannelID), nil)
		if err != nil {
			return nil, err
		}
		return append(events, more...), nil
	})
	if err != nil {
		return domain.ImportResult{}, err
	}
	result.DraftRevision = draft.Revision
	return result, nil
}
func (s *SQLStore) EditKey(ctx context.Context, id string, req domain.KeyEdit) (domain.Draft, error) {
	return s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		index := findKey(c, id)
		if index < 0 {
			return nil, domain.ErrNotFound
		}
		if !validKeyLabels(req.Name, req.Note) || req.Name == "" {
			return nil, domain.Invalid("name_or_note", "invalid")
		}
		c.Keys[index].Name = req.Name
		c.Keys[index].Note = req.Note
		if _, err := tx.ExecContext(ctx, `INSERT INTO key_labels(key_id,name,note) VALUES(?,?,?) ON CONFLICT(key_id) DO UPDATE SET name=excluded.name,note=excluded.note`, id, req.Name, req.Note); err != nil {
			return nil, err
		}
		return []domain.AuditEvent{{Action: domain.AuditKeyUpdate, EntityID: id}}, nil
	})
}
func keyImpact(ctx context.Context, tx *dbTx, id string) (domain.RetirementResult, error) {
	r := domain.RetirementResult{KeyID: id, SecretsRetained: true}
	// Null conversation count explicitly means the affinity subsystem is not available yet.
	q := `SELECT COUNT(*),COALESCE(MAX(v.id=(SELECT active_version_id FROM app_meta WHERE id=1)),0) FROM config_versions v WHERE EXISTS(SELECT 1 FROM json_each(v.config_json,'$.keys') k WHERE json_extract(k.value,'$.id')=?)`
	if tx.pg {
		q = `SELECT COUNT(*),COALESCE(MAX(CASE WHEN v.id=(SELECT active_version_id FROM app_meta WHERE id=1) THEN 1 ELSE 0 END),0) FROM config_versions v WHERE EXISTS(SELECT 1 FROM jsonb_array_elements(v.config_json::jsonb->'keys') k WHERE k->>'id'=?)`
	}
	err := tx.QueryRowContext(ctx, q, id).Scan(&r.VersionReferences, &r.ActiveReference)
	return r, err
}
func (s *SQLStore) RetireKey(ctx context.Context, id string, rev domain.DraftRevision) (domain.RetirementResult, error) {
	var result domain.RetirementResult
	d, err := s.mutateDraftTx(ctx, rev, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		i := findKey(c, id)
		if i < 0 {
			return nil, domain.ErrNotFound
		}
		var err error
		result, err = keyImpact(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		c.Keys = append(c.Keys[:i], c.Keys[i+1:]...)
		// Keep bindings/claims until their lifecycle manager can prove they are unreferenced.
		return []domain.AuditEvent{{Action: domain.AuditKeyRetire, EntityID: id, Details: domain.AuditDetails{Retired: 1}}}, nil
	})
	if err != nil {
		return domain.RetirementResult{}, err
	}
	result.DraftRevision = d.Revision
	if Immediate(ctx) {
		result.ActiveReference = false
	}
	return result, nil
}
func (s *SQLStore) ReplaceKey(ctx context.Context, id string, req domain.KeyReplace) (domain.ReplacementResult, error) {
	var result domain.ReplacementResult
	d, err := s.mutateDraftTx(ctx, req.DraftRevision, func(c *domain.BusinessConfig, tx *dbTx) ([]domain.AuditEvent, error) {
		index := findKey(c, id)
		if index < 0 {
			return nil, domain.ErrNotFound
		}
		if !domain.ValidCredential(req.Credential) || !validKeyLabels(req.Name, req.Note) {
			return nil, domain.Invalid("credential_or_labels", "invalid")
		}
		var err error
		result.Retired, err = keyImpact(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		old := c.Keys[index]
		key, created, err := s.insertKey(ctx, tx, c, old.ChannelID, req.Credential, req.Name, req.Note)
		if err != nil {
			return nil, err
		}
		if !created {
			return nil, domain.Invalid("credential", "duplicate")
		}
		c.Keys = append(c.Keys[:index], c.Keys[index+1:]...)
		result.NewKeyID = key.ID
		events, err := allocateIPs(ctx, tx, c, findChannel(c, old.ChannelID), nil)
		if err != nil {
			return nil, err
		}
		return append(events, domain.AuditEvent{Action: domain.AuditKeyRetire, EntityID: id, Details: domain.AuditDetails{Retired: 1}}, domain.AuditEvent{Action: domain.AuditImport, EntityID: key.ID, Details: domain.AuditDetails{Created: 1}}), nil
	})
	if err != nil {
		return domain.ReplacementResult{}, err
	}
	result.DraftRevision = d.Revision
	result.Retired.DraftRevision = d.Revision
	if Immediate(ctx) {
		result.Retired.ActiveReference = false
	}
	return result, nil
}
func (s *SQLStore) Keys(ctx context.Context, channel, status, query string, q domain.PageQuery) (domain.KeyPage, error) {
	page := domain.KeyPage{Items: []domain.KeyView{}}
	if q.Limit < 1 || q.Limit > 100 || q.Before < 0 || len(query) > 256 {
		return page, domain.Invalid("pagination", "invalid")
	}
	if status != "" && status != "enabled" && status != "disabled" && status != "unbound" {
		return page, domain.Invalid("status", "invalid")
	}
	tx, err := s.config.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var draftRaw, activeRaw string
	var activeVersion domain.VersionID
	if err = tx.QueryRowContext(ctx, `SELECT d.revision,d.config_json,v.config_json,v.id FROM config_drafts d JOIN app_meta a ON a.id=1 JOIN config_versions v ON v.id=a.active_version_id WHERE d.id=1`).Scan(&page.DraftRevision, &draftRaw, &activeRaw, &activeVersion); err != nil {
		return page, err
	}
	if Immediate(ctx) {
		page.DraftRevision = domain.DraftRevision(activeVersion)
		draftRaw = activeRaw
	}
	draft, err := domain.DecodeConfig([]byte(draftRaw))
	if err != nil {
		return page, err
	}
	active, err := domain.DecodeConfig([]byte(activeRaw))
	if err != nil {
		return page, err
	}
	dm, am := map[string]domain.KeyConfig{}, map[string]domain.KeyConfig{}
	for _, k := range draft.Keys {
		dm[k.ID] = k
	}
	for _, k := range active.Keys {
		am[k.ID] = k
	}
	querySQL := `SELECT k.seq,k.id,k.channel_id,s.enabled,s.revision,s.reason,s.updated_at,s.prevent_auto_disable,COALESCE(l.name,k.id),COALESCE(l.note,'') FROM key_secrets k JOIN key_states s ON s.key_id=k.id LEFT JOIN key_labels l ON l.key_id=k.id WHERE k.seq>? AND (?='' OR k.channel_id=?) AND (?='' OR ?='unbound' OR s.enabled=?) AND (?<>'unbound' OR EXISTS(SELECT 1 FROM json_each(?,'$.channels') c WHERE json_extract(c.value,'$.id')=k.channel_id AND json_extract(c.value,'$.ip_rewrite.enabled')=1 AND COALESCE(json_extract(c.value,'$.ip_rewrite.bindings.'||k.id),'')='')) AND instr(lower(COALESCE(l.name,k.id)||' '||k.id||' '||COALESCE((SELECT json_extract(c.value,'$.ip_rewrite.bindings.'||k.id) FROM json_each(?,'$.channels') c WHERE json_extract(c.value,'$.id')=k.channel_id LIMIT 1),'')),lower(?))>0 ORDER BY k.seq LIMIT ?`
	if tx.pg {
		querySQL = `SELECT k.seq,k.id,k.channel_id,s.enabled,s.revision,s.reason,s.updated_at,s.prevent_auto_disable,COALESCE(l.name,k.id),COALESCE(l.note,'') FROM key_secrets k JOIN key_states s ON s.key_id=k.id LEFT JOIN key_labels l ON l.key_id=k.id WHERE k.seq>? AND (?='' OR k.channel_id=?) AND (?='' OR ?='unbound' OR s.enabled=?) AND (?<>'unbound' OR EXISTS(SELECT 1 FROM jsonb_array_elements(?::jsonb->'channels') c WHERE c->>'id'=k.channel_id AND c->'ip_rewrite'->>'enabled'='true' AND COALESCE(c->'ip_rewrite'->'bindings'->>k.id,'')='')) AND strpos(lower(COALESCE(l.name,k.id)||' '||k.id||' '||COALESCE((SELECT c->'ip_rewrite'->'bindings'->>k.id FROM jsonb_array_elements(?::jsonb->'channels') c WHERE c->>'id'=k.channel_id LIMIT 1),'')),lower(?))>0 ORDER BY k.seq LIMIT ?`
	}
	args := []any{q.Before, channel, channel, status, status, status == "enabled", status, draftRaw, draftRaw, query}
	if Immediate(ctx) {
		membership := ` AND EXISTS(SELECT 1 FROM json_each(?,'$.keys') member WHERE json_extract(member.value,'$.id')=k.id)`
		if tx.pg {
			membership = ` AND EXISTS(SELECT 1 FROM jsonb_array_elements(?::jsonb->'keys') member WHERE member->>'id'=k.id)`
		}
		querySQL = strings.Replace(querySQL, " ORDER BY k.seq LIMIT ?", membership+" ORDER BY k.seq LIMIT ?", 1)
		args = append(args, activeRaw)
	}
	args = append(args, q.Limit+1)
	rows, err := tx.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	var last int64
	for rows.Next() {
		var seq int64
		var v domain.KeyView
		if err = rows.Scan(&seq, &v.ID, &v.ChannelID, &v.Enabled, &v.StateRevision, &v.DisabledReason, &v.StateUpdatedAt, &v.PreventAutoDisable, &v.Name, &v.Note); err != nil {
			return page, err
		}
		if len(page.Items) == q.Limit {
			cursor := strconv.FormatInt(last, 10)
			page.NextCursor = &cursor
			break
		}

		dk, dok := dm[v.ID]
		ak, aok := am[v.ID]
		v.DraftMember = dok
		v.PublishedMember = aok
		v.CredentialConfigured = true
		if aok {
			v.Name = ak.Name
			v.Note = ak.Note
		}
		if dok {
			v.Name = dk.Name
			v.Note = dk.Note
		}
		for _, ch := range draft.Channels {
			if ch.ID == v.ChannelID {
				v.BoundIP = ch.IPRewrite.Bindings[v.ID]
				v.IPRewriteEnabled = ch.IPRewrite.Enabled
			}
		}
		page.Items = append(page.Items, v)
		last = seq
	}
	return page, rows.Err()
}
