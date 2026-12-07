package store

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptedSecretsRestartWrongMasterAndTamper(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "channel", Adapter: domain.NewAPI, BaseURL: "https://example.com", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	ch := d.Config.Channels[0].ID
	result, err := s.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "single", Content: "private-secret-restart-test"})
	if err != nil {
		t.Fatal(err)
	}
	id := result.Items[0].KeyID
	s.Close()
	masterPath := filepath.Join(dir, "master.key")
	master, err := os.ReadFile(masterPath)
	if err != nil {
		t.Fatal(err)
	}
	wrong := append([]byte{}, master...)
	wrong[0] ^= 1
	if err = os.WriteFile(masterPath, wrong, 0600); err != nil {
		t.Fatal(err)
	}
	if bad, err := OpenSQLite(ctx, dir); err == nil {
		bad.Close()
		t.Fatal("wrong master accepted")
	}
	if err = os.WriteFile(masterPath, master, 0600); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	value, err := s.ResolveSecret(ctx, id, ch)
	if err != nil || value != "private-secret-restart-test" {
		t.Fatal("restart could not decrypt")
	}
	if _, err = s.config.Exec(`UPDATE key_secrets SET nonce=x'00' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ResolveSecret(ctx, id, ch); err == nil {
		t.Fatal("invalid nonce accepted")
	}
}
func TestChannelLimitAndModelReference(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	input := domain.ChannelInput{Name: "channel", Adapter: domain.NewAPI, BaseURL: "https://example.com", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}
	var d domain.Draft
	for i := 0; i < domain.MaxChannels; i++ {
		d, err = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: domain.DraftRevision(i + 1), ChannelInput: input}, 3600)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: input}, 3600); err == nil {
		t.Fatal("201st channel accepted")
	}
	ch := d.Config.Channels[0].ID
	d, err = s.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{PublicName: "retained-model", ChannelID: ch, Protocols: []domain.Protocol{domain.Chat}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	input.Protocols = []domain.Protocol{domain.Gemini}
	if _, err = s.WriteChannel(ctx, ch, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: input}, 3600); err == nil {
		t.Fatal("model capability reference broken")
	}
	d, err = s.DeleteChannel(ctx, ch, d.Revision)
	if err != nil || len(d.Config.Models) != 1 || len(d.Config.Models[0].Bindings()) != 0 || !d.Config.Models[0].RoutingIncomplete {
		t.Fatal("model not retained unbound", err)
	}
}

func TestSchemaThreeSecretMigrationPreservesConfiguration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"DROP TABLE key_states", "DROP TABLE key_secrets", "DROP TABLE crypto_meta", "PRAGMA user_version=3"} {
		if _, err = s.config.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.Revision != after.Revision || before.BaseVersionID != after.BaseVersionID || after.Config.Settings.Timeouts.Total != 900 {
		t.Fatal("schema3 upgrade changed config")
	}
	var version, count int
	if err = s.config.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 8 {
		t.Fatal("migration did not install current schema8")
	}
	if err = s.config.QueryRow("SELECT COUNT(*) FROM crypto_meta").Scan(&count); err != nil || count != 1 {
		t.Fatal("master check not installed")
	}
}
