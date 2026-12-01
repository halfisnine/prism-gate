package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/snapshot"
	"reflect"
	"sync"
	"testing"
)

func TestImmediateSQLiteTransactionAndUnknownCommit(t *testing.T) {
	s, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	immediateContract(t, s, s)
}
func TestImmediatePostgresTransactionAndUnknownCommit(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "live-node-b"
	b := openTestPostgres(t, path, master, id)
	immediateContract(t, a, b)
}
func immediateContract(t *testing.T, a, b *SQLStore) {
	ctx := context.Background()
	ma := snapshot.New(a, 64<<20, 3600)
	mb := snapshot.New(b, 64<<20, 3600)
	edit := func(s *SQLStore, m *snapshot.Manager, rev domain.DraftRevision, name string) (domain.Draft, error) {
		prepare, release, err := m.BeginEdit(ctx)
		if err != nil {
			return domain.Draft{}, err
		}
		defer release()
		return s.WriteChannel(WithImmediate(ctx, 3600, prepare), "", domain.ChannelWrite{DraftRevision: rev, ChannelInput: domain.ChannelInput{Name: name, Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	}
	// A failed acknowledgement must not be reported as a known rollback. The next
	// acquisition reloads the durable active pointer, even in single-instance mode.
	before, err := a.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old, err := ma.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Release()
	a.config.afterCommit = func(err error) error {
		if err == nil {
			return errors.New("lost commit acknowledgment")
		}
		return err
	}
	_, err = edit(a, ma, 1, "durable despite uncertainty")
	a.config.afterCommit = nil
	if !errors.Is(err, domain.ErrStateUncertain) {
		t.Fatal(err)
	}
	h, err := ma.AcquireActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	active := h.Snapshot.Version()
	h.Release()
	if active <= 1 {
		t.Fatal("stale cache after uncertain commit")
	}
	read, err := b.Draft(WithImmediate(ctx, 3600, nil))
	if err != nil || read.BaseVersionID != active {
		t.Fatal(read, err)
	}
	// Validate before prepare/commit: neither secret nor audit may leak.
	var count int
	a.config.QueryRowContext(ctx, `SELECT count(*) FROM config_versions`).Scan(&count)
	_, err = edit(a, ma, domain.DraftRevision(active), "")
	if err == nil {
		t.Fatal("invalid accepted")
	}
	var afterCount int
	a.config.QueryRowContext(ctx, `SELECT count(*) FROM config_versions`).Scan(&afterCount)
	if count != afterCount {
		t.Fatal("invalid version created")
	}
	// Independent managers/nodes serialize through the DB and CAS, not process locks.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, item := range []struct {
		s    *SQLStore
		m    *snapshot.Manager
		name string
	}{{a, ma, "node a"}, {b, mb, "node b"}} {
		wg.Add(1)
		go func(s *SQLStore, m *snapshot.Manager, name string) {
			defer wg.Done()
			_, e := edit(s, m, domain.DraftRevision(active), name)
			results <- e
		}(item.s, item.m, item.name)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, domain.ErrConflict) {
			conflict++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
	if old.Snapshot.Version() != before.BaseVersionID {
		t.Fatal("old snapshot mutated")
	}
	// A pending legacy payload keeps its own base and contents across active saves.
	legacy, err := a.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err = a.MutateDraft(ctx, legacy.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Channels[0].Name = "legacy-private"
		return []domain.AuditEvent{{Action: domain.AuditChannelUpdate, EntityID: c.Channels[0].ID}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	current, _ := a.ActiveVersion(ctx)
	_, err = edit(a, ma, domain.DraftRevision(current), "new live unrelated")
	if err != nil {
		t.Fatal(err)
	}
	pending, err := a.Draft(ctx)
	if err != nil || !reflect.DeepEqual(legacy.Config, pending.Config) || legacy.BaseVersionID != pending.BaseVersionID {
		t.Fatal("lost pending", err)
	}
	// Snapshot budget exhaustion is a precommit failure, not partial activation.
	tiny := snapshot.New(a, 1, 3600)
	current, _ = a.ActiveVersion(ctx)
	_, err = edit(a, tiny, domain.DraftRevision(current), "no room")
	if !errors.Is(err, snapshot.ErrBudget) {
		t.Fatal(err)
	}
	latest, _ := a.ActiveVersion(ctx)
	if latest != current {
		t.Fatal("budget failure activated")
	}

	var secretsBefore, secretsAfter int
	a.config.QueryRowContext(ctx, `SELECT count(*) FROM key_secrets`).Scan(&secretsBefore)
	prepare, release, err := tiny.BeginEdit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	live, _ := a.Draft(WithImmediate(ctx, 3600, nil))
	_, err = a.ImportKeys(WithImmediate(ctx, 3600, prepare), domain.KeyImport{DraftRevision: live.Revision, ChannelID: live.Config.Channels[0].ID, Format: "single", Content: "must-rollback-encrypted-secret"})
	release()
	if !errors.Is(err, snapshot.ErrBudget) {
		t.Fatal(err)
	}
	a.config.QueryRowContext(ctx, `SELECT count(*) FROM key_secrets`).Scan(&secretsAfter)
	if secretsBefore != secretsAfter {
		t.Fatal("partial encrypted resource leaked")
	}
	// Keep the pending draft's base available even after >30 immediate versions
	// and resource collection, otherwise subsequent saves cannot reconcile it.
	baseline, _ := a.Draft(ctx)
	for i := 0; i < 32; i++ {
		v, _ := a.ActiveVersion(ctx)
		if _, err = edit(a, ma, domain.DraftRevision(v), fmt.Sprintf("retention-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = a.config.ExecContext(ctx, `UPDATE version_lifetimes SET retired_ns=1,retain_until=1 WHERE version_id<>(SELECT active_version_id FROM app_meta WHERE id=1)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = a.CollectResources(ctx, 0, ma.InUseVersions()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = a.VersionConfig(ctx, baseline.BaseVersionID); err != nil {
		t.Fatal("pending base deleted", err)
	}
	afterPending, _ := a.Draft(ctx)
	if !reflect.DeepEqual(afterPending.Config, baseline.Config) {
		t.Fatal("collection changed pending payload")
	}
	v, _ := a.ActiveVersion(ctx)
	if _, err = edit(a, ma, domain.DraftRevision(v), "after-collection"); err != nil {
		t.Fatal(err)
	}
}

func TestImmediateSQLiteRetiredBindingCollection(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprint(pending), func(t *testing.T) {
			s, err := OpenSQLite(context.Background(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			immediateRetiredBindingContract(t, s, pending)
		})
	}
}
func TestImmediatePostgresRetiredBindingCollection(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprint(pending), func(t *testing.T) {
			path, master, id := postgresFixture(t)
			s := openTestPostgres(t, path, master, id)
			immediateRetiredBindingContract(t, s, pending)
		})
	}
}
func immediateRetiredBindingContract(t *testing.T, s *SQLStore, pending bool) {
	ctx := context.Background()
	manager := snapshot.New(s, 64<<20, 3600)
	live := func(run func(context.Context, domain.DraftRevision) error) {
		t.Helper()
		prepare, release, err := manager.BeginEdit(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		v, err := s.ActiveVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = run(WithImmediate(ctx, 3600, prepare), domain.DraftRevision(v)); err != nil {
			t.Fatal(err)
		}
	}
	input := domain.ChannelInput{Name: "binding lifecycle", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}, IPRewrite: &domain.IPInput{Enabled: true, Headers: []string{"X-Real-IP"}, Addresses: []string{"192.0.2.90"}}}
	var channel, key string
	live(func(c context.Context, rev domain.DraftRevision) error {
		d, err := s.WriteChannel(c, "", domain.ChannelWrite{DraftRevision: rev, ChannelInput: input}, 3600)
		if err == nil {
			channel = d.Config.Channels[0].ID
		}
		return err
	})
	live(func(c context.Context, rev domain.DraftRevision) error {
		r, err := s.ImportKeys(c, domain.KeyImport{DraftRevision: rev, ChannelID: channel, Format: "single", Content: "retired-binding-secret"})
		if err == nil {
			key = r.Items[0].KeyID
		}
		return err
	})
	if pending {
		d, err := s.Draft(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// The old pending payload has a binding but no member, exactly the legacy
		// retirement shape which maintenance must not rewrite or strand.
		if _, err = s.RetireKey(ctx, key, d.Revision); err != nil {
			t.Fatal(err)
		}
	}
	legacy, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	live(func(c context.Context, rev domain.DraftRevision) error {
		_, err := s.RetireKey(c, key, rev)
		return err
	})
	active, err := s.Draft(WithImmediate(ctx, 3600, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(active.Config.Channels[0].IPRewrite.Bindings) != 0 {
		t.Fatal("retired binding copied into new active version")
	}
	if _, err = s.config.ExecContext(ctx, `UPDATE version_lifetimes SET retired_ns=1,retain_until=1 WHERE version_id<>(SELECT active_version_id FROM app_meta WHERE id=1)`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CollectResources(WithImmediate(ctx, 3600, nil), active.Revision, nil); err != nil {
		t.Fatal(err)
	}
	_, secretErr := s.ResolveSecret(ctx, key, channel)
	if (secretErr == nil) != pending {
		t.Fatal("incorrect archived binding secret retention", secretErr)
	}
	if pending {
		after, err := s.Draft(ctx)
		if err != nil || !reflect.DeepEqual(legacy.Config, after.Config) || legacy.BaseVersionID != after.BaseVersionID {
			t.Fatal("archived pending changed", err)
		}
	}
	input.Name = "save after collection"
	live(func(c context.Context, rev domain.DraftRevision) error {
		_, err := s.WriteChannel(c, channel, domain.ChannelWrite{DraftRevision: rev, ChannelInput: input}, 3600)
		return err
	})
	input.IPRewrite.Addresses = []string{}
	live(func(c context.Context, rev domain.DraftRevision) error {
		_, err := s.WriteChannel(c, channel, domain.ChannelWrite{DraftRevision: rev, ChannelInput: input}, 3600)
		return err
	})
	// Existing historical JSON remains immutable, including the retained baseline.
	if pending {
		after, _ := s.Draft(ctx)
		if !reflect.DeepEqual(legacy.Config, after.Config) {
			t.Fatal("later live save changed pending")
		}
	}
	if !pending {
		immediateLegacyBindingRestore(t, s, manager, channel, input)
	}
}

// Restoring pre-upgrade JSON uses the same live normalization for validation,
// while keeping the source snapshot immutable.
func immediateLegacyBindingRestore(t *testing.T, s *SQLStore, manager *snapshot.Manager, channel string, input domain.ChannelInput) {
	t.Helper()
	ctx := context.Background()
	v, _ := s.ActiveVersion(ctx)
	d, err := s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Build a genuine old-client version with a retired binding.
	input.IPRewrite.Addresses = []string{"192.0.2.91"}
	d, err = s.WriteChannel(ctx, channel, domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: input}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := s.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: channel, Format: "single", Content: "legacy-restore-bound-secret"})
	if err != nil {
		t.Fatal(err)
	}
	retired, err := s.RetireKey(ctx, imported.Items[0].KeyID, imported.DraftRevision)
	if err != nil {
		t.Fatal(err)
	}
	d, err = s.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source, err := s.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: retired.DraftRevision, ExpectedActiveVersion: domain.VersionID(v)}, d.Config, 3600)
	if err != nil {
		t.Fatal(err)
	}
	original, err := s.VersionConfig(ctx, source.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Config.Channels[0].IPRewrite.Bindings) != 1 {
		t.Fatal("legacy restore fixture lacks orphan binding")
	}
	prepare, release, err := manager.BeginEdit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := s.RestoreImmediate(WithImmediate(ctx, 3600, prepare), domain.DraftRevision(source.VersionID), source.VersionID)
	release()
	if err != nil {
		t.Fatal("legacy binding restore failed", err)
	}
	if restored.BaseVersionID <= source.VersionID || len(restored.Config.Channels[0].IPRewrite.Bindings) != 0 {
		t.Fatal("restore did not normalize into a new version")
	}
	unchanged, err := s.VersionConfig(ctx, source.VersionID)
	if err != nil || original != unchanged {
		t.Fatal("source history modified", err)
	}
}
