package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
)

// Claims are conservative across drafts and historical versions. PG-013 adds
// timed release after every persisted reference is proven expired.
func reserveIP(ctx context.Context, tx *sql.Tx, channel, ip, key string) error {
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT key_id FROM ip_claims WHERE channel_id=? AND address=?`, channel, ip).Scan(&owner)
	if err == nil {
		if owner != key {
			return domain.Invalid("ip_address", "reserved_by_other_key")
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ip_claims(channel_id,address,key_id) VALUES(?,?,?)`, channel, ip, key)
	return err
}
func (s *SQLite) configureNetwork(ctx context.Context, tx *sql.Tx, c *domain.BusinessConfig, index int, req domain.ChannelInput) ([]domain.AuditEvent, error) {
	ch := &c.Channels[index]
	if req.HeaderSet != nil {
		ch.HeaderSet = *req.HeaderSet
	}
	if req.HeaderRemove != nil {
		ch.HeaderRemove = *req.HeaderRemove
	}
	set, remove, err := domain.NormalizeHeaderRules(ch.HeaderSet, ch.HeaderRemove)
	if err != nil {
		return nil, err
	}
	ch.HeaderSet = set
	ch.HeaderRemove = remove
	if req.IPRewrite == nil {
		return nil, nil
	}
	in, err := domain.NormalizeIPInput(*req.IPRewrite)
	if err != nil {
		return nil, err
	}
	existing := ch.IPRewrite.Bindings
	if existing == nil {
		existing = map[string]string{}
	}
	addresses := map[string]bool{}
	for _, ip := range in.Addresses {
		addresses[ip] = true
	}
	// Removing an address cannot erase an existing binding, including retired keys.
	for _, ip := range existing {
		if !addresses[ip] {
			return nil, domain.Invalid("ip_addresses", "address_still_bound")
		}
	}
	// Work on historical bindings inside SQLite; never load every full snapshot into Go.
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO ip_claims(channel_id,address,key_id) SELECT ?,CAST(b.value AS TEXT),b.key FROM config_versions v,json_each(v.config_json,'$.channels') old,json_each(old.value,'$.ip_rewrite.bindings') b WHERE json_extract(old.value,'$.id')=?`, ch.ID, ch.ID); err != nil {
		return nil, err
	}
	var conflict bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM config_versions v,json_each(v.config_json,'$.channels') old,json_each(old.value,'$.ip_rewrite.bindings') b JOIN ip_claims claim ON claim.channel_id=? AND claim.address=CAST(b.value AS TEXT) WHERE json_extract(old.value,'$.id')=? AND claim.key_id<>b.key)`, ch.ID, ch.ID).Scan(&conflict); err != nil {
		return nil, err
	}
	if conflict {
		return nil, domain.Invalid("ip_address", "reserved_by_other_key")
	}
	allowed, _ := json.Marshal(in.Addresses)
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM config_versions v,json_each(v.config_json,'$.channels') old,json_each(old.value,'$.ip_rewrite.bindings') b WHERE json_extract(old.value,'$.id')=? AND NOT EXISTS(SELECT 1 FROM json_each(?) a WHERE a.value=b.value))`, ch.ID, string(allowed)).Scan(&conflict); err != nil {
		return nil, err
	}
	if conflict {
		return nil, domain.Invalid("ip_addresses", "historical_reference")
	}
	for key, ip := range existing {
		if err = reserveIP(ctx, tx, ch.ID, ip, key); err != nil {
			return nil, err
		}
	}
	ch.IPRewrite = domain.IPRewrite{Enabled: in.Enabled, Headers: in.Headers, Addresses: in.Addresses, Bindings: existing}
	forced := map[string]bool{}
	for _, id := range in.RebindKeys {
		i := findKey(c, id)
		if i < 0 || c.Keys[i].ChannelID != ch.ID {
			return nil, domain.Invalid("rebind_keys", "not_channel_member")
		}
		forced[id] = true
	}
	return allocateIPs(ctx, tx, c, index, forced)
}
func allocateIPs(ctx context.Context, tx *sql.Tx, c *domain.BusinessConfig, index int, forced map[string]bool) ([]domain.AuditEvent, error) {
	ch := &c.Channels[index]
	events := []domain.AuditEvent{}
	if !ch.IPRewrite.Enabled && len(forced) == 0 {
		return events, nil
	}
	if ch.IPRewrite.Bindings == nil {
		ch.IPRewrite.Bindings = map[string]string{}
	}
	pool, _ := json.Marshal(ch.IPRewrite.Addresses)
	rows, err := tx.QueryContext(ctx, `SELECT address,key_id FROM ip_claims WHERE channel_id=? AND address IN(SELECT value FROM json_each(?))`, ch.ID, string(pool))
	if err != nil {
		return nil, err
	}
	owners := map[string]string{}
	for rows.Next() {
		var ip, key string
		if err = rows.Scan(&ip, &key); err != nil {
			rows.Close()
			return nil, err
		}
		owners[ip] = key
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for _, key := range c.Keys {
		if key.ChannelID != ch.ID {
			continue
		}
		old := ch.IPRewrite.Bindings[key.ID]
		if old != "" && !forced[key.ID] {
			continue
		}
		next := ""
		for _, ip := range ch.IPRewrite.Addresses {
			if ip == old {
				continue
			}
			if owner := owners[ip]; owner == "" || owner == key.ID {
				next = ip
				break
			}
		}
		if next == "" {
			if forced[key.ID] {
				return nil, domain.Invalid("rebind_keys", "no_free_ip")
			}
			continue
		}
		if err = reserveIP(ctx, tx, ch.ID, next, key.ID); err != nil {
			return nil, err
		}
		owners[next] = key.ID
		ch.IPRewrite.Bindings[key.ID] = next
		events = append(events, domain.AuditEvent{Action: domain.AuditRebind, EntityID: key.ID, Details: domain.AuditDetails{BeforeIP: old, AfterIP: next}})
	}
	return events, nil
}
