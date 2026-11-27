// Package backup implements explicit, offline SQLite backup and restore.
package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/store"
	"gopkg.in/yaml.v3"
)

type manifest struct {
	Version   int               `json:"version"`
	Driver    string            `json:"driver"`
	CreatedAt string            `json:"created_at"`
	Files     map[string]string `json:"files"`
}

func copyPrivate(source, target string) (string, error) {
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("backup source must be a regular file")
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer out.Close()
	h := sha256.New()
	if _, err = io.CopyBuffer(io.MultiWriter(out, h), in, make([]byte, 32<<10)); err != nil {
		return "", err
	}
	if err = out.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func Backup(ctx context.Context, c bootstrap.Config, configPath, destination string, logs bool) error {
	if c.Storage.Driver != "sqlite" {
		return errors.New("PostgreSQL backup uses pg_dump; see docs/OPERATIONS.md")
	}
	// A typo in data_dir must never initialize an empty "successful backup".
	for _, name := range []string{"config.sqlite", "master.key"} {
		info, err := os.Lstat(filepath.Join(c.Storage.DataDir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return errors.New("backup requires an existing initialized SQLite directory")
		}
	}
	s, err := store.OpenSQLite(ctx, c.Storage.DataDir)
	if err != nil {
		return err
	}
	defer s.Close()
	if err = s.CheckpointForOfflineBackup(ctx); err != nil {
		return err
	}
	if err = os.Mkdir(destination, 0700); err != nil {
		return errors.New("backup destination must be a new directory")
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(destination)
		}
	}()
	m := manifest{Version: 1, Driver: "sqlite", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Files: map[string]string{}}
	sources := map[string]string{"startup.yaml": configPath, "master.key": filepath.Join(c.Storage.DataDir, "master.key"), "config.sqlite": filepath.Join(c.Storage.DataDir, "config.sqlite")}
	if logs {
		sources["logs.sqlite"] = filepath.Join(c.Storage.DataDir, "logs.sqlite")
	}
	for name, source := range sources {
		hash, e := copyPrivate(source, filepath.Join(destination, name))
		if e != nil {
			return e
		}
		m.Files[name] = hash
	}
	raw, _ := json.MarshalIndent(m, "", "  ")
	if err = os.WriteFile(filepath.Join(destination, "manifest.json"), raw, 0600); err != nil {
		return err
	}
	if err = syncFile(filepath.Join(destination, "manifest.json")); err != nil {
		return err
	}
	if err = syncFile(destination); err != nil {
		return err
	}
	success = true
	return nil
}
func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func Restore(source, destination string) error {
	f, err := os.Open(filepath.Join(source, "manifest.json"))
	if err != nil {
		return errors.New("invalid backup manifest")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 8193))
	f.Close()
	if err != nil || len(raw) > 8192 {
		return errors.New("invalid backup manifest")
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.Version != 1 || m.Driver != "sqlite" {
		return errors.New("unsupported backup manifest")
	}
	allowed := map[string]bool{"startup.yaml": true, "master.key": true, "config.sqlite": true, "logs.sqlite": true}
	for _, name := range []string{"startup.yaml", "master.key", "config.sqlite"} {
		if len(m.Files[name]) != 64 {
			return errors.New("incomplete backup")
		}
	}
	for name, expected := range m.Files {
		if !allowed[name] || len(expected) != 64 {
			return errors.New("invalid backup file")
		}
		info, e := os.Lstat(filepath.Join(source, name))
		if e != nil || !info.Mode().IsRegular() {
			return errors.New("invalid backup source")
		}
		f, e := os.Open(filepath.Join(source, name))
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.CopyBuffer(h, f, make([]byte, 32<<10))
		f.Close()
		if e != nil || hex.EncodeToString(h.Sum(nil)) != expected {
			return errors.New("backup checksum mismatch")
		}
	}
	c, err := bootstrap.Load(filepath.Join(source, "startup.yaml"))
	if err != nil {
		return err
	}
	if c.Storage.Driver != "sqlite" {
		return errors.New("backup configuration is not SQLite")
	}
	if err = os.Mkdir(destination, 0700); err != nil {
		return errors.New("restore destination must be a new empty directory")
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(destination)
		}
	}()
	for name := range m.Files {
		actual, e := copyPrivate(filepath.Join(source, name), filepath.Join(destination, name))
		if e != nil {
			return e
		}
		if actual != m.Files[name] {
			return errors.New("backup changed during restore")
		}
	}
	c.Storage.DataDir, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	startup, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(destination, "config.yaml"), startup, 0600); err != nil {
		return err
	}
	// Verify schema, master-key consistency and active configuration before success.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := store.OpenSQLite(ctx, c.Storage.DataDir)
	if err != nil {
		return err
	}
	defer s.Close()
	if _, err = s.ActiveVersion(ctx); err != nil {
		return err
	}
	success = true
	return nil
}
