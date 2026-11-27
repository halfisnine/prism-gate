package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
)

const RetirementMargin = 60 * time.Second

var ErrVersionExpired = errors.New("published version resource authorization expired")

func databaseNow(ctx context.Context, tx *dbTx) (time.Time, error) {
	if !tx.pg {
		return time.Now().UTC(), nil
	}
	var ns int64
	err := tx.QueryRowContext(ctx, `SELECT (extract(epoch FROM clock_timestamp())*1000000000)::bigint`).Scan(&ns)
	return time.Unix(0, ns).UTC(), err
}
func maxDuration(c domain.BusinessConfig) int64 {
	maximum := int64(c.Settings.Timeouts.Total)
	for _, ch := range c.Channels {
		if ch.Timeouts.Total != nil && int64(*ch.Timeouts.Total) > maximum {
			maximum = int64(*ch.Timeouts.Total)
		}
	}
	return maximum
}
func migrateLifetimes(ctx context.Context, tx *dbTx) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS version_lifetimes(version_id INTEGER PRIMARY KEY,max_seconds INTEGER NOT NULL,retired_ns INTEGER NOT NULL DEFAULT 0,retain_until INTEGER NOT NULL DEFAULT 0,resources_released INTEGER NOT NULL DEFAULT 0)`,
		`CREATE INDEX IF NOT EXISTS idx_lifetime_retention ON version_lifetimes(resources_released,retain_until)`,
		`CREATE TABLE IF NOT EXISTS version_members(version_id INTEGER NOT NULL,key_id TEXT NOT NULL,channel_id TEXT NOT NULL,PRIMARY KEY(version_id,key_id))`,
		`CREATE INDEX IF NOT EXISTS idx_version_key ON version_members(key_id,version_id)`,
		`CREATE TABLE IF NOT EXISTS version_bindings(version_id INTEGER NOT NULL,channel_id TEXT NOT NULL,address TEXT NOT NULL,key_id TEXT NOT NULL,PRIMARY KEY(version_id,channel_id,key_id))`,
		`CREATE INDEX IF NOT EXISTS idx_version_ip ON version_bindings(channel_id,address,version_id)`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	var active domain.VersionID
	if err := tx.QueryRowContext(ctx, `SELECT active_version_id FROM app_meta WHERE id=1`).Scan(&active); err != nil {
		return err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return err
	}
	// Backfill one version at a time so old history never becomes a resident
	// collection of decoded snapshots or raw multi-megabyte strings.
	for {
		var id domain.VersionID
		var raw string
		err = tx.QueryRowContext(ctx, `SELECT v.id,v.config_json FROM config_versions v LEFT JOIN version_lifetimes l ON l.version_id=v.id WHERE l.version_id IS NULL ORDER BY v.id LIMIT 1`).Scan(&id, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		c, err := domain.DecodeConfig([]byte(raw))
		if err != nil {
			return err
		}
		if err = recordVersion(ctx, tx, id, c); err != nil {
			return err
		}
		if id != active {
			if _, err = tx.ExecContext(ctx, `UPDATE version_lifetimes SET retired_ns=?,retain_until=? WHERE version_id=?`, now.UnixNano(), now.Add(time.Duration(maxDuration(c))*time.Second+RetirementMargin).UnixNano(), id); err != nil {
				return err
			}
		}
	}
	return nil
}
func recordVersion(ctx context.Context, tx *dbTx, id domain.VersionID, c domain.BusinessConfig) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO version_lifetimes(version_id,max_seconds) VALUES(?,?)`, id, maxDuration(c)); err != nil {
		return err
	}
	for _, k := range c.Keys {
		if _, err := tx.ExecContext(ctx, `INSERT INTO version_members VALUES(?,?,?)`, id, k.ID, k.ChannelID); err != nil {
			return err
		}
	}
	members := map[string]bool{}
	for _, k := range c.Keys {
		members[k.ID] = true
	}
	for _, ch := range c.Channels {
		for k, ip := range ch.IPRewrite.Bindings {
			if !members[k] {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO version_bindings VALUES(?,?,?,?)`, id, ch.ID, ip, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// AuthorizeAttempt orders a new attempt against state changes/publication. A
// successful short transaction grants already-in-flight work; no lock spans IO.
func (s *SQLStore) AuthorizeAttempt(ctx context.Context, version domain.VersionID, key, channel string) (domain.KeyState, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	started := time.Now()
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return domain.KeyState{}, 0, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, false); err != nil {
		return domain.KeyState{}, 0, err
	}
	now, err := databaseNow(ctx, tx)
	if err != nil {
		return domain.KeyState{}, 0, err
	}
	var active domain.VersionID
	var retired, until, released int64
	if err = tx.QueryRowContext(ctx, `SELECT a.active_version_id,l.retired_ns,l.retain_until,l.resources_released FROM app_meta a JOIN version_lifetimes l ON l.version_id=? WHERE a.id=1`, version).Scan(&active, &retired, &until, &released); err != nil {
		return domain.KeyState{}, 0, err
	}
	remaining := time.Duration(1<<63 - 1)
	if version != active {
		if retired == 0 || released != 0 || until <= now.UnixNano() {
			return domain.KeyState{}, 0, ErrVersionExpired
		}
		remaining = time.Duration(until - now.UnixNano())
		if remaining <= 0 {
			return domain.KeyState{}, 0, ErrVersionExpired
		}
	}
	var member bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM version_members f JOIN version_members a ON a.key_id=f.key_id AND a.channel_id=f.channel_id WHERE f.version_id=? AND a.version_id=? AND f.key_id=? AND f.channel_id=?)`, version, active, key, channel).Scan(&member); err != nil {
		return domain.KeyState{}, 0, err
	}
	if !member {
		return domain.KeyState{}, 0, domain.ErrNotFound
	}
	state, err := readState(ctx, tx, key)
	if err != nil {
		return state, 0, err
	}
	if err = tx.Commit(); err != nil {
		return domain.KeyState{}, 0, domain.ErrStateUncertain
	}
	if version != active {
		remaining -= time.Since(started)
		if remaining <= 0 {
			return domain.KeyState{}, 0, ErrVersionExpired
		}
	}
	return state, remaining, nil
}
func (s *SQLStore) InitialStates(ctx context.Context, version domain.VersionID, channel string) (map[string]domain.KeyState, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = s.checkClusterTx(ctx, tx, false); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT k.key_id,k.enabled,k.revision,k.reason,k.updated_at FROM key_states k JOIN version_members f ON f.key_id=k.key_id JOIN version_members a ON a.key_id=k.key_id JOIN app_meta m ON m.active_version_id=a.version_id WHERE f.version_id=? AND f.channel_id=? AND a.channel_id=?`, version, channel, channel)
	if err != nil {
		return nil, err
	}
	states := map[string]domain.KeyState{}
	for rows.Next() {
		var k domain.KeyState
		if err = rows.Scan(&k.KeyID, &k.Enabled, &k.Revision, &k.Reason, &k.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		states[k.KeyID] = k
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return states, nil
}

// ResourcesReleased reports historical resource ownership, not JSON existence.
func resourcesReleased(ctx context.Context, tx *dbTx, id domain.VersionID) (bool, error) {
	var released int
	err := tx.QueryRowContext(ctx, `SELECT resources_released FROM version_lifetimes WHERE version_id=?`, id).Scan(&released)
	return released != 0, err
}

// referencedDraft decodes only the one mutable draft inside the transaction.
func referencedDraft(ctx context.Context, tx *dbTx) (domain.BusinessConfig, error) {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT config_json FROM config_drafts WHERE id=1`).Scan(&raw)
	if err != nil {
		return domain.BusinessConfig{}, err
	}
	return domain.DecodeConfig([]byte(raw))
}
