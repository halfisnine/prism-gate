package store

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	_ "modernc.org/sqlite"
)

// SQLStore shares business transactions across the two SQL dialects.
type SQLStore struct {
	dir            string
	clock          func() time.Time
	cluster        *ClusterIdentity
	logsLimit      int64
	databaseTLS    bool
	config, logs   *database
	diagnostics    *database
	unlock         func()
	aead           cipher.AEAD
	fingerprintKey []byte
}

var _ Repository = (*SQLStore)(nil)

func OpenSQLite(ctx context.Context, dir string) (*SQLStore, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	unlock, err := lockDirectory(dir)
	if err != nil {
		return nil, err
	}
	s := &SQLStore{unlock: unlock, dir: dir}
	failed := true
	defer func() {
		if failed {
			_ = s.Close()
		}
	}()
	// Never replace a missing data key when reopening an existing configuration DB.
	masterPath := filepath.Join(dir, "master.key")
	master, err := os.ReadFile(masterPath)
	if errors.Is(err, os.ErrNotExist) {
		if _, dbErr := os.Stat(filepath.Join(dir, "config.sqlite")); dbErr == nil {
			return nil, errors.New("master.key missing for existing configuration database")
		}
		master = make([]byte, 32)
		if _, err = rand.Read(master); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(masterPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		_, e = f.Write(master)
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e != nil || closeErr != nil {
			return nil, errors.New("cannot persist data master key")
		}
	} else if err != nil {
		return nil, err
	}
	if len(master) != 32 {
		return nil, errors.New("master.key must contain exactly 32 bytes")
	}
	info, err := os.Stat(masterPath)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("master.key permissions must exclude group and other users")
	}
	if s.config, err = openDB(ctx, filepath.Join(dir, "config.sqlite"), "FULL"); err != nil {
		return nil, err
	}
	if s.logs, err = openDB(ctx, filepath.Join(dir, "logs.sqlite"), "NORMAL"); err != nil {
		return nil, err
	}
	if err = s.initCrypto(master); err != nil {
		return nil, err
	}
	if err = s.migrate(ctx); err != nil {
		return nil, err
	}
	failed = false
	return s, nil
}

func openDB(ctx context.Context, path, sync string) (*database, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	for _, p := range []string{"journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(2000)", "synchronous(" + sync + ")", "cache_size(-2048)", "mmap_size(0)", "wal_autocheckpoint(256)"} {
		q.Add("_pragma", p)
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize SQLite: %w", err)
	}
	return &database{DB: db}, nil
}

func (s *SQLStore) migrate(ctx context.Context) error {
	for index, db := range []*database{s.config, s.logs} {
		var version int
		if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version > 8 || index == 1 && version > 3 {
			return errors.New("database schema is newer than this application")
		}
	}
	tx, err := s.config.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS route_identities (id TEXT PRIMARY KEY,channel_id TEXT NOT NULL,fingerprint TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS response_affinities (protocol TEXT NOT NULL,upstream_slot TEXT NOT NULL,response_hash TEXT NOT NULL,key_id TEXT NOT NULL,expires_at INTEGER NOT NULL,affinity_json TEXT NOT NULL,PRIMARY KEY(protocol,upstream_slot,response_hash))`,
		`CREATE INDEX IF NOT EXISTS idx_affinity_expiry ON response_affinities(expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_affinity_key ON response_affinities(key_id,expires_at)`,
		`CREATE TABLE IF NOT EXISTS app_meta (id INTEGER PRIMARY KEY CHECK(id=1), active_version_id INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS config_versions (id INTEGER PRIMARY KEY, created_at TEXT NOT NULL, note TEXT NOT NULL, config_json TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS config_drafts (id INTEGER PRIMARY KEY CHECK(id=1), revision INTEGER NOT NULL, base_version_id INTEGER NOT NULL, config_json TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS operation_audits (id INTEGER PRIMARY KEY AUTOINCREMENT, created_at TEXT NOT NULL, event_json TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS key_labels (key_id TEXT PRIMARY KEY REFERENCES key_secrets(id),name TEXT NOT NULL,note TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ip_claims (channel_id TEXT NOT NULL,address TEXT NOT NULL,key_id TEXT NOT NULL,PRIMARY KEY(channel_id,address))`,
		`CREATE INDEX IF NOT EXISTS idx_operation_audits_time ON operation_audits(created_at,id)`,
	} {
		if _, err = tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if err = migrateAuditClock(ctx, tx); err != nil {
		return err
	}
	if err = s.migrateSecrets(ctx, tx); err != nil {
		return err
	}
	data, err := json.Marshal(domain.EmptyConfig())
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO config_versions VALUES (1, ?, ?, ?)`, time.Now().UTC().Format(time.RFC3339Nano), "初始空配置", string(data)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_meta VALUES (1, 1)`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO config_drafts VALUES (1, 1, 1, ?)`, string(data)); err != nil {
		return err
	}
	// Recover labels from current draft first, then newest retained version.
	for _, query := range []string{
		`INSERT OR IGNORE INTO key_labels SELECT json_extract(k.value,'$.id'),json_extract(k.value,'$.name'),COALESCE(json_extract(k.value,'$.note'),'') FROM config_drafts d,json_each(d.config_json,'$.keys') k WHERE EXISTS(SELECT 1 FROM key_secrets s WHERE s.id=json_extract(k.value,'$.id'))`,
		`INSERT OR IGNORE INTO key_labels SELECT json_extract(k.value,'$.id'),json_extract(k.value,'$.name'),COALESCE(json_extract(k.value,'$.note'),'') FROM config_versions v,json_each(v.config_json,'$.keys') k WHERE EXISTS(SELECT 1 FROM key_secrets s WHERE s.id=json_extract(k.value,'$.id')) ORDER BY v.id DESC`,
	} {
		if _, err = tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	if err = migrateLifetimes(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `PRAGMA user_version = 8`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return s.migrateLogs(ctx)
}
func (s *SQLStore) Draft(ctx context.Context) (domain.Draft, error) {
	var d domain.Draft
	var raw string
	query := `SELECT revision,base_version_id,config_json FROM config_drafts WHERE id=1`
	if Immediate(ctx) {
		query = `SELECT v.id,v.id,v.config_json FROM app_meta a JOIN config_versions v ON v.id=a.active_version_id WHERE a.id=1`
	}
	err := s.config.QueryRowContext(ctx, query).Scan(&d.Revision, &d.BaseVersionID, &raw)
	if err != nil {
		return d, err
	}
	d.Config, err = domain.DecodeConfig([]byte(raw))
	return d, err
}
func (s *SQLStore) ActiveVersion(ctx context.Context) (int64, error) {
	if s.Shared() {
		return s.ActiveVersionAuthoritative(ctx)
	}
	var id int64
	err := s.config.QueryRowContext(ctx, `SELECT active_version_id FROM app_meta WHERE id=1`).Scan(&id)
	return id, err
}
func (s *SQLStore) Releases(ctx context.Context, before int64, limit int) (domain.ReleasePage, error) {
	page := domain.ReleasePage{Items: []domain.Release{}}
	if limit < 1 || limit > 100 || before < 0 {
		return page, errors.New("invalid release pagination")
	}
	rows, err := s.config.QueryContext(ctx, `SELECT id,created_at,note FROM config_versions WHERE (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`, before, before, limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var r domain.Release
		if err = rows.Scan(&r.ID, &r.CreatedAt, &r.Note); err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			cursor := strconv.FormatInt(int64(page.Items[len(page.Items)-1].ID), 10)
			page.NextCursor = &cursor
			break
		}
		page.Items = append(page.Items, r)
	}
	return page, rows.Err()
}
func (s *SQLStore) Ping(ctx context.Context) error {
	return errors.Join(s.config.PingContext(ctx), s.logs.PingContext(ctx))
}
func (s *SQLStore) Close() error {
	var errs []error
	if s.diagnostics != nil && s.diagnostics != s.logs {
		errs = append(errs, s.diagnostics.Close())
	}
	for _, db := range []*database{s.config, s.logs} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	if s.unlock != nil {
		s.unlock()
		s.unlock = nil
	}
	return errors.Join(errs...)
}

// SQLite is retained as a source-compatible alias for existing internal callers.
type SQLite = SQLStore
