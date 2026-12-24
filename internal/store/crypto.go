package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}
func (s *SQLStore) initCrypto(master []byte) error {
	block, err := aes.NewCipher(master)
	if err != nil {
		return err
	}
	s.aead, err = cipher.NewGCM(block)
	if err != nil {
		return err
	}
	// Separate fingerprint key from the encryption key; HMAC avoids storing a plain credential hash.
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("prismgate/fingerprint/v1"))
	s.fingerprintKey = mac.Sum(nil)
	return nil
}
func (s *SQLStore) seal(value, aad string) ([]byte, []byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return nonce, s.aead.Seal(nil, nonce, []byte(value), []byte(aad)), nil
}
func (s *SQLStore) openSecret(nonce, body []byte, aad string) (string, error) {
	if len(nonce) != s.aead.NonceSize() {
		return "", errors.New("invalid encrypted secret")
	}
	plain, err := s.aead.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return "", errors.New("cannot authenticate encrypted secret")
	}
	return string(plain), nil
}
func (s *SQLStore) fingerprint(channel, value string) []byte {
	mac := hmac.New(sha256.New, s.fingerprintKey)
	mac.Write([]byte(channel))
	mac.Write([]byte{0})
	mac.Write([]byte(value))
	return mac.Sum(nil)
}
func (s *SQLStore) migrateSecrets(ctx context.Context, tx *dbTx) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS quality_snapshots (channel_id TEXT NOT NULL,hours INTEGER NOT NULL,source_fingerprint TEXT NOT NULL,started_ns BIGINT NOT NULL,result_json TEXT NOT NULL,PRIMARY KEY(channel_id,hours))`,
		`CREATE TABLE IF NOT EXISTS quality_secrets (id TEXT PRIMARY KEY,channel_id TEXT NOT NULL,nonce BLOB NOT NULL,ciphertext BLOB NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS pricing_snapshots (channel_id TEXT PRIMARY KEY, token TEXT NOT NULL, source_fingerprint TEXT NOT NULL, result_json TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS pricing_secrets (id TEXT PRIMARY KEY, channel_id TEXT NOT NULL, nonce BLOB NOT NULL, ciphertext BLOB NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS crypto_meta (id INTEGER PRIMARY KEY CHECK(id=1), key_version INTEGER NOT NULL, nonce BLOB NOT NULL, ciphertext BLOB NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS key_secrets (seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, channel_id TEXT NOT NULL, secret_ref TEXT NOT NULL UNIQUE, key_version INTEGER NOT NULL, nonce BLOB NOT NULL, ciphertext BLOB NOT NULL, fingerprint BLOB NOT NULL, created_at TEXT NOT NULL, UNIQUE(channel_id,fingerprint))`,
		`CREATE TABLE IF NOT EXISTS key_states (key_id TEXT PRIMARY KEY REFERENCES key_secrets(id), enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), revision INTEGER NOT NULL CHECK(revision>0), reason TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_key_secrets_channel ON key_secrets(channel_id,seq)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	var version int
	if err := migrateKeyProtection(ctx, tx); err != nil {
		return err
	}
	var nonce, body []byte
	err := tx.QueryRowContext(ctx, `SELECT key_version,nonce,ciphertext FROM crypto_meta WHERE id=1`).Scan(&version, &nonce, &body)
	if errors.Is(err, sql.ErrNoRows) {
		nonce, body, err = s.seal("prismgate-master-check-v1", "crypto_meta:v1")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO crypto_meta VALUES(1,1,?,?)`, nonce, body)
		return err
	}
	if err != nil {
		return err
	}
	if version != 1 {
		return errors.New("unsupported master key version")
	}
	plain, err := s.openSecret(nonce, body, "crypto_meta:v1")
	if err != nil || plain != "prismgate-master-check-v1" {
		return errors.New("master.key does not match configuration database")
	}
	return nil
}

// ResolveSecret is internal-only: the management API never returns plaintext.
func (s *SQLStore) ResolveSecret(ctx context.Context, id, channel string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var ref string
	var version int
	var nonce, body []byte
	err := s.config.QueryRowContext(ctx, `SELECT secret_ref,key_version,nonce,ciphertext FROM key_secrets WHERE id=? AND channel_id=?`, id, channel).Scan(&ref, &version, &nonce, &body)
	if err != nil {
		return "", err
	}
	if version != 1 {
		return "", errors.New("unsupported secret version")
	}
	return s.openSecret(nonce, body, "key:v1:"+id+":"+channel+":"+ref)
}
