package backup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
	"gopkg.in/yaml.v3"
)

func TestOfflineBackupRestoreWithSecretsStateAndLogs(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	c := bootstrap.Defaults()
	c.Storage.DataDir = filepath.Join(root, "data")
	c.Auth.AdminKey = strings.Repeat("a", 40)
	c.Auth.UpstreamKeys = []bootstrap.UpstreamKey{{ID: "upstream-a", Value: strings.Repeat("b", 40)}, {ID: "upstream-b", Value: strings.Repeat("c", 40)}}
	config := filepath.Join(root, "startup.yaml")
	raw, _ := yaml.Marshal(c)
	if e := os.WriteFile(config, raw, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := store.OpenSQLite(ctx, c.Storage.DataDir)
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "backup", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	ch := d.Config.Channels[0].ID
	imported, e := s.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "single", Content: "offline-recovery-secret"})
	if e != nil {
		t.Fatal(e)
	}
	key := imported.Items[0].KeyID
	if _, e = s.ChangeState(ctx, key, 1, false, "insufficient_user_quota", true); e != nil {
		t.Fatal(e)
	}
	r := domain.LogRequest{ID: strings.Repeat("d", 32), StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Protocol: domain.Chat, Result: "error"}
	snapshot := domain.FailureSnapshot{ID: r.ID + ":1", RequestID: r.ID, Fields: map[string]domain.LogFragment{"request_headers": {Base64: "YXV0aG9yaXphdGlvbjogcHJpdmF0ZQ=="}}}
	if e = s.WriteLogBatch(ctx, domain.LogBatch{Events: []domain.LogEvent{{Request: &r}}, Snapshots: []domain.FailureSnapshot{snapshot}}); e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(root, "backup")
	if e = Backup(ctx, c, config, target, true); e == nil {
		t.Fatal("running store backup accepted")
	}
	if _, e = os.Stat(target); !os.IsNotExist(e) {
		t.Fatal("failed backup created destination")
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	if e = Backup(ctx, c, config, target, true); e != nil {
		t.Fatal(e)
	}
	if e = Backup(ctx, c, config, target, true); e == nil {
		t.Fatal("existing backup overwritten")
	}
	restored := filepath.Join(root, "restored")
	if e = Restore(target, restored); e != nil {
		t.Fatal(e)
	}
	rc, e := bootstrap.Load(filepath.Join(restored, "config.yaml"))
	if e != nil || rc.Storage.DataDir != restored {
		t.Fatal(rc.Storage.DataDir, e)
	}
	reopened, e := store.OpenSQLite(ctx, restored)
	if e != nil {
		t.Fatal(e)
	}
	secret, e := reopened.ResolveSecret(ctx, key, ch)
	if e != nil || secret != "offline-recovery-secret" {
		t.Fatal("secret recovery", e)
	}
	state, e := reopened.ReadState(ctx, key)
	if e != nil || state.Enabled || state.Reason != "insufficient_user_quota" {
		t.Fatal(state, e)
	}
	if _, e = reopened.LogSnapshot(ctx, snapshot.ID, r.ID); e != nil {
		t.Fatal(e)
	}
	if v, e := reopened.ActiveVersion(ctx); e != nil || v != 1 {
		t.Fatal(v, e)
	}
	reopened.Close()
	for _, name := range []string{"config.sqlite", "master.key", "startup.yaml", "logs.sqlite", "manifest.json"} {
		info, e := os.Stat(filepath.Join(target, name))
		if e != nil || info.Mode().Perm() != 0600 {
			t.Fatal(name, e)
		}
	}
	if e = Restore(target, restored); e == nil {
		t.Fatal("restore overwrote destination")
	}
	// A checksum-valid wrong master must still fail authentication and remove only its own destination.
	master := filepath.Join(target, "master.key")
	original, _ := os.ReadFile(master)
	wrong := append([]byte(nil), original...)
	wrong[0] ^= 1
	if e = os.WriteFile(master, wrong, 0600); e != nil {
		t.Fatal(e)
	}
	if e = Restore(target, filepath.Join(root, "bad-hash")); e == nil {
		t.Fatal("corrupt backup accepted")
	}
	wrongHash := store.Digest(wrong)
	manifestPath := filepath.Join(target, "manifest.json")
	mraw, _ := os.ReadFile(manifestPath)
	var m manifest
	json.Unmarshal(mraw, &m)
	m.Files["master.key"] = wrongHash
	mraw, _ = json.Marshal(m)
	os.WriteFile(manifestPath, mraw, 0600)
	bad := filepath.Join(root, "bad-master")
	if e = Restore(target, bad); e == nil {
		t.Fatal("wrong master accepted")
	}
	if _, e = os.Stat(bad); !os.IsNotExist(e) {
		t.Fatal("failed destination retained")
	}
	delete(m.Files, "master.key")
	mraw, _ = json.Marshal(m)
	os.WriteFile(manifestPath, mraw, 0600)
	if e = Restore(target, filepath.Join(root, "missing-master")); e == nil {
		t.Fatal("missing master accepted")
	}
	os.WriteFile(manifestPath, []byte(strings.Repeat(" ", 8193)), 0600)
	if e = Restore(target, filepath.Join(root, "large-manifest")); e == nil {
		t.Fatal("oversized manifest accepted")
	}
}

func TestBackupDoesNotInitializeMissingSource(t *testing.T) {
	root := t.TempDir()
	c := bootstrap.Defaults()
	c.Storage.DataDir = filepath.Join(root, "typo-data")
	if e := Backup(context.Background(), c, filepath.Join(root, "config.yaml"), filepath.Join(root, "backup"), true); e == nil {
		t.Fatal("missing source accepted")
	}
	if _, e := os.Stat(c.Storage.DataDir); !os.IsNotExist(e) {
		t.Fatal("backup initialized wrong source")
	}
}
