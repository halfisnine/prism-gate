package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"reflect"
	"testing"
)

func TestSQLiteKeyProtectionStateAndMigration(t *testing.T) {
	dir := t.TempDir()
	s, e := OpenSQLite(context.Background(), dir)
	if e != nil {
		t.Fatal(e)
	}
	id := keyProtectionContract(t, s, s)
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(context.Background(), dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	state, e := s.ReadState(context.Background(), id)
	if e != nil || !state.PreventAutoDisable {
		t.Fatal(state, e)
	}
}
func TestSQLiteOldKeyProtectionMigration(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	s, e := OpenSQLite(ctx, dir)
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "old schema key", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	imp, e := s.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: d.Config.Channels[0].ID, Format: "single", Content: "old-unprotected-key"})
	if e != nil {
		t.Fatal(e)
	}
	oldID := imp.Items[0].KeyID
	if _, e = s.ChangeState(ctx, oldID, 1, false, "manual old state", false); e != nil {
		t.Fatal(e)
	}
	if _, e = s.config.ExecContext(ctx, `ALTER TABLE key_states DROP COLUMN prevent_auto_disable`); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = OpenSQLite(ctx, dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	old, e := s.ReadState(ctx, oldID)
	if e != nil || old.PreventAutoDisable || old.Enabled || old.Revision != 2 || old.Reason != "manual old state" {
		t.Fatal("old state changed during migration", old, e)
	}
	if e = s.migrate(ctx); e != nil {
		t.Fatal("second migration", e)
	}
	var count int
	if e = s.config.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('key_states') WHERE name='prevent_auto_disable'`).Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}
func TestPostgresKeyProtectionCrossNodeCAS(t *testing.T) {
	p, key, id := postgresFixture(t)
	a := openTestPostgres(t, p, key, id)
	id.InstanceID = "protection-b"
	b := openTestPostgres(t, p, key, id)
	keyProtectionContract(t, a, b)
}
func keyProtectionContract(t *testing.T, a, b *SQLStore) string {
	t.Helper()
	ctx := context.Background()
	d, e := a.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "protected keys", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	ch := d.Config.Channels[0].ID
	imp, e := a.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "single", Content: "protected-credential"})
	if e != nil {
		t.Fatal(e)
	}
	id := imp.Items[0].KeyID
	before, _ := a.Draft(ctx)
	svc := keystate.New(b)
	old, e := svc.Read(ctx, id)
	if e != nil || old.PreventAutoDisable {
		t.Fatal(old, e)
	}
	state, e := a.SetKeyProtection(ctx, id, old.Revision, true)
	if e != nil || !state.Enabled || !state.PreventAutoDisable {
		t.Fatal(state, e)
	}
	if _, e = svc.Change(ctx, id, old.Revision, false, "late quota", true); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("late quota was accepted", e)
	}
	state, _ = a.ReadState(ctx, id)
	revision := state.Revision
	var auditBefore, auditAfter int
	a.config.QueryRowContext(ctx, `SELECT COUNT(*) FROM operation_audits`).Scan(&auditBefore)
	state, e = svc.Change(ctx, id, revision, false, "current quota", true)
	if e != nil || !state.Enabled || !state.PreventAutoDisable || state.Revision != revision {
		t.Fatal(state, e)
	}
	a.config.QueryRowContext(ctx, `SELECT COUNT(*) FROM operation_audits`).Scan(&auditAfter)
	if auditBefore != auditAfter {
		t.Fatal("protected quota wrote disable audit")
	}
	state, e = svc.Change(ctx, id, revision, false, "manual", false)
	if e != nil || state.Enabled || !state.PreventAutoDisable {
		t.Fatal(state, e)
	}
	state, e = a.SetKeyProtection(ctx, id, state.Revision, false)
	if e != nil || state.Enabled || state.PreventAutoDisable {
		t.Fatal(state, e)
	}
	state, e = svc.Change(ctx, id, state.Revision, true, "manual", false)
	if e != nil {
		t.Fatal(e)
	}
	state, e = a.SetKeyProtection(ctx, id, state.Revision, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.SetKeyProtection(ctx, id, state.Revision-1, false); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("stale protection overwrote latest", e)
	}
	previousRevision := state.Revision
	state, e = a.SetKeyProtection(ctx, id, state.Revision, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, err := svc.Change(ctx, id, previousRevision, false, "late quota before unprotect", true); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("old quota crossed protection revision", err)
	}
	state, e = svc.Change(ctx, id, state.Revision, false, "quota", true)
	if e != nil || state.Enabled {
		t.Fatal(state, e)
	}
	state, e = a.SetKeyProtection(ctx, id, state.Revision, true)
	if e != nil || state.Enabled {
		t.Fatal("protecting enabled a disabled key", state, e)
	}
	after, _ := a.Draft(ctx)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("runtime protection changed business config")
	}
	dup, e := a.ImportKeys(ctx, domain.KeyImport{DraftRevision: after.Revision, ChannelID: ch, Format: "single", Content: "protected-credential"})
	if e != nil || dup.Items[0].KeyID != id {
		t.Fatal(dup, e)
	}
	state, _ = a.ReadState(ctx, id)
	if !state.PreventAutoDisable {
		t.Fatal("duplicate import removed protection")
	}
	d, _ = a.Draft(ctx)
	replacement, e := a.ReplaceKey(ctx, id, domain.KeyReplace{KeyEdit: domain.KeyEdit{DraftRevision: d.Revision, Name: "replacement"}, Credential: "replacement-credential"})
	if e != nil {
		t.Fatal(e)
	}
	fresh, e := a.ReadState(ctx, replacement.NewKeyID)
	if e != nil || fresh.PreventAutoDisable {
		t.Fatal("new identity inherited protection", fresh, e)
	}
	return id
}
