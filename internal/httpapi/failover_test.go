package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/domain"
	"github.com/halfisnine/prism-gate/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Fresh random database and independent local master-key copies for every test.
func failoverPGNodes(t *testing.T) (*entityFixture, *entityFixture) {
	t.Helper()
	seed := os.Getenv("PRISMGATE_TEST_POSTGRES_DSN_FILE")
	if seed == "" {
		t.Skip("explicit isolated PostgreSQL test DSN not supplied")
	}
	raw, err := os.ReadFile(seed)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(string(raw))
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	random := make([]byte, 12)
	rand.Read(random)
	name := "prismgate_test_fo_" + hex.EncodeToString(random)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err = admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	path := filepath.Join(t.TempDir(), "dsn")
	if err = os.WriteFile(path, []byte(u.String()), 0600); err != nil {
		t.Fatal(err)
	}
	master := make([]byte, 32)
	rand.Read(master)
	node := func(id string) *entityFixture {
		c := bootstrap.Defaults()
		c.Storage.DataDir = t.TempDir()
		c.Auth.AdminKey = strings.Repeat("test-admin", 4)
		c.Auth.UpstreamKeys = []bootstrap.UpstreamKey{{ID: "upstream-a", Value: strings.Repeat("test-up-a", 4)}, {ID: "upstream-b", Value: strings.Repeat("test-up-b", 4)}}
		if err := os.WriteFile(filepath.Join(c.Storage.DataDir, "master.key"), master, 0600); err != nil {
			t.Fatal(err)
		}
		identity := store.ClusterIdentity{ClusterID: "failover-tests", InstanceID: id, AuthEpoch: 1, Credentials: [3]string{store.Digest([]byte(c.Auth.AdminKey)), store.Digest([]byte(c.Auth.UpstreamKeys[0].Value)), store.Digest([]byte(c.Auth.UpstreamKeys[1].Value))}}
		repo, err := store.OpenPostgres(ctx, c.Storage.DataDir, path, identity, true)
		if err != nil {
			t.Fatal(err)
		}
		s := New(c, repo, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}}, "test")
		f := &entityFixture{t: t, repo: repo, server: s, http: httptest.NewServer(s.Handler()), dir: c.Storage.DataDir, admin: c.Auth.AdminKey}
		t.Cleanup(func() { f.http.Close(); s.Close(); repo.Close() })
		return f
	}
	return node("fo-node-a"), node("fo-node-b")
}
func configureLoggedFailover(t *testing.T, f *entityFixture, base string) (string, string) {
	t.Helper()
	ids := []string{}
	for i, name := range []string{"A", "B"} {
		in := channelInput()
		in.Name = name
		in.BaseURL = base
		var d domain.Draft
		f.call("POST", "channels", domain.ChannelWrite{DraftRevision: f.draft().Revision, ChannelInput: in}, 200, &d)
		id := d.Config.Channels[len(d.Config.Channels)-1].ID
		ids = append(ids, id)
		keys := "A1\nA2\nA3"
		if i == 1 {
			keys = "B1"
		}
		f.importKey(id, "lines", keys)
	}
	req := modelRequest(t, ids[0], "failover-logged")
	req.RoutingPolicy = domain.DefaultRoutingPolicy()
	req.ChannelID = ""
	req.Routes = nil
	req.RoutingStrategy = ""
	req.ChannelStrategy = domain.RoundRobin
	for i, id := range ids {
		req.ChannelBindings = append(req.ChannelBindings, domain.ModelChannel{ChannelID: id, Enabled: true, Weight: 1, RoutingStrategy: domain.RoundRobin, Routes: []domain.TargetRoute{{DownstreamName: []string{"target-A", "target-B"}[i], Enabled: true, Weight: 1}}})
	}
	req.DraftRevision = f.draft().Revision
	f.call("POST", "models", req, 200, nil)
	f.publish()
	return ids[0], ids[1]
}
func TestFailoverRealLogsSQLiteAndPostgres(t *testing.T) {
	for _, pg := range []bool{false, true} {
		name := "SQLite"
		if pg {
			name = "Postgres"
		}
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer A") {
					w.WriteHeader(403)
					io.WriteString(w, quotaLogError)
					return
				}
				io.WriteString(w, `{"choices":[{"message":{"content":"success-body-not-retained"}}],"usage":{"prompt_tokens":7,"completion_tokens":2}}`)
			}))
			defer ds.Close()
			var f, reader *entityFixture
			if pg {
				f, reader = failoverPGNodes(t)
			} else {
				f = entitySetup(t)
				reader = f
			}
			a, b := configureLoggedFailover(t, f, ds.URL)
			status, raw := f.loggedCall(`{"model":"failover-logged","messages":[{"role":"user","content":"raw-request"}]}`)
			if status != 200 || !strings.Contains(raw, "success-body-not-retained") || calls.Load() != 3 {
				t.Fatal(status, raw, calls.Load())
			}
			page := f.waitLogs(1)
			r := page.Items[0]
			detail, err := reader.repo.LogDetail(context.Background(), r.ID, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			if r.Attempts != 3 || r.ChannelID != b || r.RoutingPolicy == nil || r.RoutingPolicy.MaxKeysPerChannel.Max != 2 || r.ChannelsTried == nil || *r.ChannelsTried != 2 || r.LastAttempt == nil || *r.LastAttempt != 3 || r.StopReason != "success" || len(detail.Attempts) != 3 {
				t.Fatal(detail)
			}
			events := []domain.LogEvent{{Request: &detail.Request}}
			for i, attempt := range detail.Attempts {
				want := a
				if i == 2 {
					want = b
				}
				if attempt.ChannelID != want || attempt.Sequence != i+1 || attempt.AssociationID == "" || attempt.RoutingAction == "" {
					t.Fatal(attempt)
				}
				if i < 2 {
					snap, err := reader.repo.LogSnapshot(context.Background(), attempt.SnapshotID, r.ID)
					if err != nil || !strings.Contains(decodedField(snap, "outbound_headers"), "A") || !strings.Contains(decodedField(snap, "inbound_headers"), f.server.config.Auth.UpstreamKeys[0].Value) || decodedField(snap, "response_body") != quotaLogError {
						t.Fatal(snap, err)
					}
				} else if attempt.SnapshotID != "" || attempt.Usage.Input == nil || *attempt.Usage.Input != 7 {
					t.Fatal(attempt)
				}
				value := attempt
				events = append(events, domain.LogEvent{Attempt: &value})
			}
			// Re-inserting the real captured events must not duplicate requests/attempt aggregates.
			if err = reader.repo.WriteLogBatch(context.Background(), domain.LogBatch{Events: events}); err != nil {
				t.Fatal(err)
			}
			overview, err := reader.repo.LogOverview(context.Background(), time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano))
			if err != nil {
				t.Fatal(err)
			}
			if overview.Totals.Requests != 1 || overview.Totals.Success != 1 || overview.Totals.Attempts != 3 || overview.Totals.AttemptFailed != 2 || overview.Totals.Switched != 1 || overview.Totals.InputTokens != 7 {
				t.Fatal(overview.Totals)
			}
			if len(overview.Channels) != 2 {
				t.Fatal(overview.Channels)
			}
			for _, ch := range overview.Channels {
				if ch.ID == a && (ch.Requests != 0 || ch.Attempts != 2 || ch.AttemptFailed != 2) || ch.ID == b && (ch.Requests != 1 || ch.Success != 1 || ch.Attempts != 1 || ch.AttemptFailed != 0) {
					t.Fatal("request ownership or actual attempt attribution", ch)
				}
			}
			for _, id := range []string{a, b} {
				filtered, err := reader.repo.Logs(context.Background(), domain.LogQuery{ChannelID: id, Limit: 10})
				want := 0
				if id == b {
					want = 1
				}
				if err != nil || len(filtered.Items) != want {
					t.Fatal(id, filtered, err)
				}
			}
		})
	}
}

func TestFailoverPlain429HasPersistentClassificationEvidence(t *testing.T) {
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer A") {
			w.WriteHeader(429)
			io.WriteString(w, "rate limit")
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer ds.Close()
	f := entitySetup(t)
	a, b := configureLoggedFailover(t, f, ds.URL)
	status, raw := f.loggedCall(`{"model":"failover-logged"}`)
	if status != 200 {
		t.Fatal(status, raw)
	}
	r := f.waitLogs(1).Items[0]
	detail, err := f.repo.LogDetail(context.Background(), r.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Attempts) != 2 || detail.Attempts[0].ChannelID != a || detail.Attempts[1].ChannelID != b {
		t.Fatal(detail)
	}
	first := detail.Attempts[0]
	if first.ClassificationRule != "http.rate_limit.v1" || first.ClassificationEvidence["http.status"] != "429" || first.RoutingAction != "next_channel" {
		t.Fatal(first)
	}
	for _, k := range f.draft().Config.Keys {
		s, err := f.repo.ReadState(context.Background(), k.ID)
		if err != nil || !s.Enabled {
			t.Fatal(s, err)
		}
	}
}
