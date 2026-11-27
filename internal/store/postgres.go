package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const configLock int64 = 0x50474301
const logsLock int64 = 0x50474c01
const migrationLock int64 = 0x50474d01

// ClusterIdentity contains only digests, never credential plaintext.
type ClusterIdentity struct {
	ClusterID   string
	InstanceID  string
	AuthEpoch   int64
	Credentials [3]string
	MasterID    string
}

var ErrClusterMismatch = errors.New("cluster identity or credential epoch mismatch")
var ErrMaintenance = errors.New("cluster maintenance in progress")

func Digest(value []byte) string { h := sha256.Sum256(value); return hex.EncodeToString(h[:]) }
func readPrivate(path string, maximum int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("required private storage file unavailable")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > int64(maximum) {
		return nil, errors.New("private storage file permissions or size invalid")
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(maximum)+1))
	if err != nil || len(raw) > maximum {
		return nil, errors.New("private storage file unreadable")
	}
	return raw, nil
}
func OpenPostgres(ctx context.Context, dir, dsnPath string, identity ClusterIdentity, verify bool) (*SQLStore, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	unlock, err := lockDirectory(dir)
	if err != nil {
		return nil, err
	}
	s := &SQLStore{unlock: unlock, cluster: &identity}
	failed := true
	defer func() {
		if failed {
			s.Close()
		}
	}()
	master, err := readPrivate(filepath.Join(dir, "master.key"), 32)
	if err != nil || len(master) != 32 {
		return nil, errors.New("postgres requires the shared 32 byte private master.key")
	}
	identity.MasterID = Digest(master)
	s.cluster = &identity
	if err = s.initCrypto(master); err != nil {
		return nil, err
	}
	raw, err := readPrivate(dsnPath, 8192)
	if err != nil {
		return nil, err
	}
	// Require explicit transport policy and password authentication; no implicit
	// libpq environment fallback, insecure certificate switches or DSN logging.
	dsn := strings.TrimSpace(string(raw))
	u, parseErr := url.Parse(dsn)
	if parseErr != nil {
		return nil, errors.New("invalid postgres URL")
	}
	mode := u.Query().Get("sslmode")
	password, hasPassword := "", false
	if u.User != nil {
		password, hasPassword = u.User.Password()
	}
	if parseErr != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || !hasPassword || password == "" || strings.Trim(u.Path, "/") == "" || len(u.Query()["sslmode"]) != 1 || (mode != "disable" && mode != "verify-full") {
		return nil, errors.New("postgres URL requires explicit sslmode=disable or verify-full")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || cfg.User == "" || cfg.Password == "" || cfg.Database == "" {
		return nil, errors.New("invalid postgres connection configuration")
	}
	s.databaseTLS = cfg.TLSConfig != nil
	cfg.ConnectTimeout = 3 * time.Second
	cfg.RuntimeParams["application_name"] = "prismgate"
	cfg.RuntimeParams["statement_timeout"] = "3000"
	cfg.RuntimeParams["idle_in_transaction_session_timeout"] = "5000"
	rawDB := stdlib.OpenDB(*cfg)
	rawDB.SetMaxOpenConns(1)
	defer rawDB.Close()
	if err = rawDB.PingContext(ctx); err != nil {
		return nil, errors.New("postgres connection unavailable")
	}
	var replica bool
	if err = rawDB.QueryRowContext(ctx, "SELECT pg_is_in_recovery()").Scan(&replica); err != nil || replica {
		return nil, errors.New("postgres writable primary required")
	}
	migration, err := rawDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.New("postgres migration unavailable")
	}
	defer migration.Rollback()
	if _, err = migration.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLock); err != nil {
		return nil, errors.New("postgres migration lock unavailable")
	}
	for _, schema := range []string{"prismgate_config", "prismgate_logs"} {
		if _, err = migration.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+schema); err != nil {
			return nil, errors.New("postgres schema creation failed")
		}
	}
	// Keep migration lock until both logical schemas are initialized.
	for _, spec := range []struct {
		name string
		max  int
		lock int64
	}{{"prismgate_config", 3, configLock}, {"prismgate_logs", 1, logsLock}} {
		copyCfg := cfg.Copy()
		copyCfg.RuntimeParams["search_path"] = spec.name
		db := stdlib.OpenDB(*copyCfg)
		db.SetMaxOpenConns(spec.max)
		db.SetMaxIdleConns(spec.max)
		db.SetConnMaxIdleTime(2 * time.Minute)
		db.SetConnMaxLifetime(30 * time.Minute)
		wrapped := &database{DB: db, pg: true, lockID: spec.lock}
		if spec.name == "prismgate_config" {
			s.config = wrapped
		} else {
			s.logs = wrapped
		}
	}
	// CREATE SCHEMA must be visible to the separate pooled migration connection.
	if err = migration.Commit(); err != nil {
		return nil, errors.New("postgres schema commit failed")
	}
	conn, err := rawDB.Conn(ctx)
	if err != nil {
		return nil, errors.New("postgres migration unavailable")
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLock); err != nil {
		return nil, errors.New("postgres migration lock unavailable")
	}
	defer conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLock)
	if err = s.migratePostgres(ctx); err != nil {
		return nil, err
	}
	if verify {
		if err = s.registerCluster(ctx); err != nil {
			return nil, err
		}
	}
	failed = false
	return s, nil
}
func (s *SQLStore) migratePostgres(ctx context.Context) error {
	for index, db := range []*database{s.config, s.logs} {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return errors.New("postgres migration transaction unavailable")
		}
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version(id BIGINT PRIMARY KEY CHECK(id=1),version BIGINT NOT NULL)`); err != nil {
			tx.Rollback()
			return err
		}
		var v int
		err = tx.QueryRowContext(ctx, `SELECT version FROM schema_version WHERE id=1`).Scan(&v)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			tx.Rollback()
			return err
		}
		target := 7
		if index == 1 {
			target = 2
		}
		if v > target {
			tx.Rollback()
			return errors.New("database schema is newer than this application")
		}
		if index == 0 {
			if err = s.migrateSecrets(ctx, tx); err != nil {
				tx.Rollback()
				return err
			}
			for _, q := range []string{
				`CREATE TABLE IF NOT EXISTS app_meta(id BIGINT PRIMARY KEY CHECK(id=1),active_version_id BIGINT NOT NULL)`,
				`CREATE TABLE IF NOT EXISTS config_versions(id BIGSERIAL PRIMARY KEY,created_at TEXT NOT NULL,note TEXT NOT NULL,config_json TEXT NOT NULL)`,
				`CREATE TABLE IF NOT EXISTS config_drafts(id BIGINT PRIMARY KEY CHECK(id=1),revision BIGINT NOT NULL,base_version_id BIGINT NOT NULL,config_json TEXT NOT NULL)`,
				`CREATE TABLE IF NOT EXISTS operation_audits(id BIGSERIAL PRIMARY KEY,created_at TEXT NOT NULL,created_ns BIGINT NOT NULL,event_json TEXT NOT NULL)`,
				`CREATE INDEX IF NOT EXISTS idx_operation_audits_ns ON operation_audits(created_ns,id)`,
				`CREATE INDEX IF NOT EXISTS idx_operation_audits_time ON operation_audits(created_at,id)`,
				`CREATE TABLE IF NOT EXISTS key_labels(key_id TEXT PRIMARY KEY REFERENCES key_secrets(id),name TEXT NOT NULL,note TEXT NOT NULL)`,
				`CREATE TABLE IF NOT EXISTS ip_claims(channel_id TEXT NOT NULL,address TEXT NOT NULL,key_id TEXT NOT NULL,PRIMARY KEY(channel_id,address))`,
				`CREATE TABLE IF NOT EXISTS route_identities(id TEXT PRIMARY KEY,channel_id TEXT NOT NULL,fingerprint TEXT NOT NULL)`,
				`CREATE TABLE IF NOT EXISTS response_affinities(protocol TEXT NOT NULL,upstream_slot TEXT NOT NULL,response_hash TEXT NOT NULL,key_id TEXT NOT NULL,expires_at BIGINT NOT NULL,affinity_json TEXT NOT NULL,PRIMARY KEY(protocol,upstream_slot,response_hash))`,
				`CREATE INDEX IF NOT EXISTS idx_affinity_expiry ON response_affinities(expires_at)`,
				`CREATE INDEX IF NOT EXISTS idx_affinity_key ON response_affinities(key_id,expires_at)`,
				`CREATE TABLE IF NOT EXISTS cluster_auth(id BIGINT PRIMARY KEY CHECK(id=1),cluster_id TEXT NOT NULL,auth_epoch BIGINT NOT NULL,credentials_json TEXT NOT NULL,master_id TEXT NOT NULL,maintenance BIGINT NOT NULL DEFAULT 0)`,
			} {
				if _, err = tx.ExecContext(ctx, q); err != nil {
					tx.Rollback()
					return err
				}
			}
			raw, _ := json.Marshal(domain.EmptyConfig())
			stamp := time.Now().UTC().Format(time.RFC3339Nano)
			for _, item := range []struct {
				q    string
				args []any
			}{{`INSERT OR IGNORE INTO config_versions VALUES(1,?,?,?)`, []any{stamp, "初始空配置", string(raw)}}, {`INSERT OR IGNORE INTO app_meta VALUES(1,1)`, nil}, {`INSERT OR IGNORE INTO config_drafts VALUES(1,1,1,?)`, []any{string(raw)}}} {
				if _, err = tx.ExecContext(ctx, item.q, item.args...); err != nil {
					tx.Rollback()
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, `SELECT setval(pg_get_serial_sequence('config_versions','id'),GREATEST((SELECT MAX(id) FROM config_versions),1))`); err != nil {
				tx.Rollback()
				return err
			}
			if err = migrateLifetimes(ctx, tx); err != nil {
				tx.Rollback()
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO schema_version VALUES(1,?) ON CONFLICT(id) DO UPDATE SET version=excluded.version`, target); err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return errors.New("postgres migration commit uncertain")
		}
	}
	return s.migrateLogs(ctx)
}
