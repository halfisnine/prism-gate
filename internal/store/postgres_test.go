package store

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/keystate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Each integration test creates its own random database; never drops a supplied
// database or borrows any adjacent project's state or credentials.
func postgresFixture(t *testing.T) (string, []byte, ClusterIdentity) {
	t.Helper()
	path := os.Getenv("PRISMGATE_TEST_POSTGRES_DSN_FILE")
	if path == "" {
		t.Skip("explicit isolated PostgreSQL test DSN not supplied")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(string(raw))
	if err != nil {
		t.Fatal("invalid private test DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	databaseName := newID("prismgate_test_")
	if _, err = admin.ExecContext(ctx, `CREATE DATABASE `+databaseName); err != nil {
		t.Fatal("create isolated test database failed", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, e := admin.ExecContext(ctx, `DROP DATABASE `+databaseName+` WITH (FORCE)`); e != nil {
			t.Error("test database cleanup failed", e)
		}
	})
	testURL, err := url.Parse(string(raw))
	if err != nil || testURL.Scheme != "postgres" {
		t.Fatal("test DSN must be postgres URL")
	}
	testURL.Path = "/" + databaseName
	dsnPath := filepath.Join(t.TempDir(), "dsn")
	if err = os.WriteFile(dsnPath, []byte(testURL.String()), 0600); err != nil {
		t.Fatal(err)
	}
	master := make([]byte, 32)
	rand.Read(master)
	identity := ClusterIdentity{ClusterID: "test-cluster", InstanceID: "test-node-a", AuthEpoch: 1, Credentials: [3]string{Digest([]byte("admin-test")), Digest([]byte("upstream-a-test")), Digest([]byte("upstream-b-test"))}}
	return dsnPath, master, identity
}
func openTestPostgres(t *testing.T, path string, master []byte, identity ClusterIdentity) *SQLite {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "master.key"), master, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := OpenPostgres(ctx, dir, path, identity, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func TestPostgresSharedBasicContract(t *testing.T) {
	path, master, id := postgresFixture(t)
	a := openTestPostgres(t, path, master, id)
	id.InstanceID = "test-node-b"
	b := openTestPostgres(t, path, master, id)
	sharedContract(t, a, b)
}
func TestSQLiteSameBehaviorContract(t *testing.T) {
	a, err := OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sharedContract(t, a, a)
}
func sharedContract(t *testing.T, a, b *SQLStore) {
	ctx := context.Background()
	d, err := a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "shared", BaseURL: "https://example.test", Adapter: domain.NewAPI, Enabled: true, Protocols: []domain.Protocol{domain.Chat, domain.Responses}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	ch := d.Config.Channels[0].ID
	imported, err := b.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: ch, Format: "lines", Content: "pg-test-a\npg-test-b"})
	if err != nil {
		t.Fatal(err)
	}
	key := imported.Items[0].KeyID
	d, err = a.Draft(ctx)
	if err != nil {
		t.Fatal(err)
	}
	z, one := domain.Money(0), domain.Money(domain.MoneyScale)
	d, err = a.WriteModel(ctx, "", domain.ModelWrite{DraftRevision: d.Revision, ModelInput: domain.ModelInput{RoutingPolicy: domain.LegacyRoutingPolicy(), PublicName: "shared-public", ChannelID: ch, Protocols: []domain.Protocol{domain.Chat, domain.Responses}, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: "native", Enabled: true, Weight: 1}}}, Price: &domain.PriceInput{BillingType: domain.TokenBilling, Input: &one, Output: &one, CacheRead: &z, CacheWrite: &z}})
	if err != nil {
		t.Fatal(err)
	}
	published, err := b.PublishConfig(ctx, domain.PublishRequest{ExpectedDraftRevision: d.Revision, ExpectedActiveVersion: 1}, d.Config, 3600)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := a.ActiveVersion(ctx); err != nil || v != int64(published.VersionID) {
		t.Fatal(v, err)
	}
	got, _, err := a.AuthorizeAttempt(ctx, published.VersionID, key, ch)
	if err != nil || !got.Enabled {
		t.Fatal(got, err)
	}
	if _, err = b.ChangeState(ctx, key, got.Revision, false, "manual", false); err != nil {
		t.Fatal(err)
	}
	got, _, err = a.AuthorizeAttempt(ctx, published.VersionID, key, ch)
	if err != nil || got.Enabled || got.Revision != 2 {
		t.Fatal(got, err)
	}
	if _, err = b.ChangeState(ctx, key, 1, false, "late quota", true); !errors.Is(err, domain.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = a.ChangeState(ctx, key, 2, true, "", false); err != nil {
		t.Fatal(err)
	}
	states, err := b.InitialStates(ctx, published.VersionID, ch)
	if err != nil || !states[key].Enabled {
		t.Fatal(states, err)
	}
	page, err := a.Keys(ctx, ch, "", "", domain.PageQuery{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatal(page, err)
	}
	audits, err := b.Audits(ctx, domain.PageQuery{Limit: 100})
	if err != nil || len(audits.Items) < 6 {
		t.Fatal(audits, err)
	}
	now := time.Now().UTC()
	aff := domain.ResponseAffinity{Protocol: domain.Responses, UpstreamSlot: "upstream-a", ResponseHash: domain.ResponseHash("pg-response"), PublicModel: "shared-public", DownstreamModel: "native", ChannelID: ch, TargetID: "target", RouteIdentityID: "identity", KeyID: key, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err = a.SaveResponseAffinity(ctx, aff, 10); err != nil {
		t.Fatal(err)
	}
	if got, err := b.ResponseAffinity(ctx, aff.Protocol, aff.UpstreamSlot, aff.ResponseHash, now); err != nil || got != aff {
		t.Fatal(got, err)
	}
	if _, err = a.StartLogs(ctx, 512<<20); err != nil {
		t.Fatal(err)
	}
	if _, err = b.StartLogs(ctx, 512<<20); err != nil {
		t.Fatal(err)
	}
	request := domain.LogRequest{ID: "shared-log-request", StartedAt: now.Format(time.RFC3339Nano), Accepted: true, Result: "success", Model: "shared-public", Protocol: domain.Chat, ChannelID: ch, KeyID: key, Attempts: 1}
	batch := domain.LogBatch{Events: []domain.LogEvent{{Request: &request}}}
	if err = a.WriteLogBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err = b.WriteLogBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	logs, err := b.Logs(ctx, domain.LogQuery{Limit: 50})
	if err != nil || len(logs.Items) != 1 || logs.Items[0].ID != request.ID {
		t.Fatal("shared idempotent logs", logs, err)
	}
	if a.Shared() && logs.Items[0].InstanceID != a.cluster.InstanceID {
		t.Fatal("originating node identity missing")
	}
	if a.Shared() && (a.config.Stats().MaxOpenConnections != 3 || a.logs.Stats().MaxOpenConnections != 1) {
		t.Fatal("pool bounds")
	}
}

func TestPostgresMigrationRegistrationAndUncertainCommit(t *testing.T) {
	path, master, id := postgresFixture(t)
	type opened struct {
		s   *SQLStore
		err error
	}
	results := make(chan opened, 2)
	dirs := []string{t.TempDir(), t.TempDir()}
	for i, dir := range dirs {
		os.WriteFile(filepath.Join(dir, "master.key"), master, 0600)
		next := id
		next.InstanceID += string(rune('a' + i))
		go func(dir string, identity ClusterIdentity) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			s, e := OpenPostgres(ctx, dir, path, identity, true)
			results <- opened{s, e}
		}(dir, next)
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil {
		t.Fatal(first.err, second.err)
	}
	defer first.s.Close()
	defer second.s.Close()
	a, b := first.s, second.s
	ctx := context.Background()
	var count int
	if err := a.config.QueryRowContext(ctx, `SELECT count(*) FROM config_versions`).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate migration", count, err)
	}
	d, err := a.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: 1, ChannelInput: domain.ChannelInput{Name: "race", Adapter: domain.NewAPI, BaseURL: "https://example.test", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := a.ImportKeys(ctx, domain.KeyImport{DraftRevision: d.Revision, ChannelID: d.Config.Channels[0].ID, Format: "single", Content: "commit-ambiguity-key"})
	if err != nil {
		t.Fatal(err)
	}
	key := imported.Items[0].KeyID
	a.config.afterCommit = func(err error) error {
		if err == nil {
			return errors.New("injected lost commit acknowledgment")
		}
		return err
	}
	svc := keystate.New(a)
	if _, err = svc.Change(ctx, key, 1, false, "quota", true); !errors.Is(err, domain.ErrStateUncertain) || svc.Healthy() {
		t.Fatal("ambiguous commit treated as rollback", err)
	}
	a.config.afterCommit = nil
	if state, e := b.ReadState(ctx, key); e != nil || state.Enabled || state.Revision != 2 {
		t.Fatal("server commit was not durable", state, e)
	}
	if state, e := svc.Read(ctx, key); e != nil || state.Enabled || state.Revision != 2 || !svc.Healthy() {
		t.Fatal("authority reconciliation failed", state, e)
	}
	// A server-side rejection must roll back both draft and audits.
	d, _ = a.Draft(ctx)
	before, _ := a.Audits(ctx, domain.PageQuery{Limit: 100})
	if _, err = a.config.ExecContext(ctx, `CREATE FUNCTION reject_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected audit failure'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err = a.config.ExecContext(ctx, `CREATE TRIGGER reject_audit BEFORE INSERT ON operation_audits FOR EACH ROW EXECUTE FUNCTION reject_audit()`); err != nil {
		t.Fatal(err)
	}
	if _, err = a.MutateDraft(ctx, d.Revision, func(c *domain.BusinessConfig) ([]domain.AuditEvent, error) {
		c.Settings.Timeouts.Total = 1200
		return []domain.AuditEvent{{Action: domain.AuditSettings, EntityID: "settings"}}, nil
	}); err == nil {
		t.Fatal("injected audit error ignored")
	}
	after, _ := b.Draft(ctx)
	audits, _ := b.Audits(ctx, domain.PageQuery{Limit: 100})
	if after.Revision != d.Revision || after.Config.Settings.Timeouts.Total != d.Config.Settings.Timeouts.Total || len(audits.Items) != len(before.Items) {
		t.Fatal("rollback not atomic")
	}
	if _, err = a.config.ExecContext(ctx, `DROP TRIGGER reject_audit ON operation_audits`); err != nil {
		t.Fatal(err)
	}
	// Each identity mismatch must fail registration without changing authority.
	for _, which := range []string{"cluster", "admin", "upstream-a", "upstream-b", "master", "epoch"} {
		next := id
		next.InstanceID = "mismatch-node"
		nextMaster := append([]byte(nil), master...)
		switch which {
		case "cluster":
			next.ClusterID = "other"
		case "admin":
			next.Credentials[0] = Digest([]byte("wrong-admin"))
		case "upstream-a":
			next.Credentials[1] = Digest([]byte("wrong-a"))
		case "upstream-b":
			next.Credentials[2] = Digest([]byte("wrong-b"))
		case "master":
			nextMaster[0] ^= 1
		case "epoch":
			next.AuthEpoch++
		}
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "master.key"), nextMaster, 0600)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		wrong, e := OpenPostgres(ctx, dir, path, next, true)
		cancel()
		if e == nil {
			wrong.Close()
			t.Fatalf("mismatch %s accepted", which)
		}
	}
	if _, err = a.config.ExecContext(ctx, `UPDATE schema_version SET version=99 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "master.key"), master, 0600)
	wrong, e := OpenPostgres(ctx, dir, path, id, true)
	if e == nil {
		wrong.Close()
		t.Fatal("newer schema accepted")
	}
}

func TestPostgresSlowLogFilterThresholdAndCursor(t *testing.T) {
	path, master, identity := postgresFixture(t)
	checkSlowLogFilter(t, openTestPostgres(t, path, master, identity))
}
