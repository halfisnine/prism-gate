package store

import (
	"context"
	"errors"
	"github.com/halfisnine/prism-gate/internal/domain"
	"testing"
	"time"
)

func TestAffinityCapacityPersistenceIsolationAndFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	a := domain.ResponseAffinity{Protocol: domain.Responses, UpstreamSlot: "upstream-a", ResponseHash: domain.ResponseHash("raw-secret-response"), PublicModel: "public", DownstreamModel: "target", ChannelID: "ch", TargetID: "target-id", RouteIdentityID: "identity", KeyID: "key", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err = s.SaveResponseAffinity(ctx, a, 1); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveResponseAffinity(ctx, a, 1); err != nil {
		t.Fatal(err)
	}
	b := a
	b.ResponseHash = domain.ResponseHash("second")
	if err = s.SaveResponseAffinity(ctx, b, 1); !errors.Is(err, ErrAffinityCapacity) {
		t.Fatal(err)
	}
	b = a
	b.KeyID = "other"
	if err = s.SaveResponseAffinity(ctx, b, 1); !errors.Is(err, ErrAffinityCollision) {
		t.Fatal(err)
	}
	if _, err = s.ResponseAffinity(ctx, domain.Responses, "upstream-b", a.ResponseHash, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = s.ResponseAffinity(ctx, domain.Chat, "upstream-a", a.ResponseHash, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	var raw string
	s.config.QueryRow(`SELECT affinity_json FROM response_affinities`).Scan(&raw)
	if raw == "" {
		t.Fatal("missing persistence")
	}
	s.Close()
	s, err = OpenSQLite(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.ResponseAffinity(ctx, domain.Responses, "upstream-a", a.ResponseHash, now)
	if err != nil || got != a {
		t.Fatal(got, err)
	}
	if _, err = s.ResponseAffinity(ctx, domain.Responses, "upstream-a", a.ResponseHash, now.Add(time.Hour)); !errors.Is(err, ErrAffinityExpired) {
		t.Fatal(err)
	}
	b = a
	b.ResponseHash = domain.ResponseHash("after-expiration")
	b.CreatedAt = now.Add(2 * time.Hour)
	b.ExpiresAt = b.CreatedAt.Add(time.Hour)
	if err = s.SaveResponseAffinity(ctx, b, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.config.Exec(`CREATE TRIGGER reject_affinity BEFORE INSERT ON response_affinities BEGIN SELECT RAISE(ABORT,'injected commit failure'); END`); err != nil {
		t.Fatal(err)
	}
	a.ResponseHash = domain.ResponseHash("failed")
	a.CreatedAt = b.CreatedAt
	a.ExpiresAt = b.ExpiresAt
	if err = s.SaveResponseAffinity(ctx, a, 2); err == nil {
		t.Fatal("failed transaction accepted")
	}
	if _, err = s.ResponseAffinity(ctx, domain.Responses, "upstream-a", b.ResponseHash, b.CreatedAt); err != nil {
		t.Fatal("failure removed existing", err)
	}
}
