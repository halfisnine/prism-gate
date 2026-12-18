package store

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestSQLiteDiagnosticPersistenceAndBudgets(t *testing.T) {
	dir := t.TempDir()
	s, e := OpenSQLite(context.Background(), dir)
	if e != nil {
		t.Fatal(e)
	}
	diagnosticContract(t, s)
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = OpenSQLite(context.Background(), dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.StartDiagnostics(context.Background(), 1<<20, 1<<20); e != nil {
		t.Fatal(e)
	}
	records, e := s.Diagnostics(context.Background(), "trace-kept")
	if e != nil || len(records) != 1 {
		t.Fatal(records, e)
	}
	raw, e := s.DiagnosticBody(context.Background(), records[0].RequestID, 0, "inbound")
	if e != nil || len(raw) != diagnostic.BodyLimit {
		t.Fatal(len(raw), e)
	}
}
func TestPostgresDiagnosticPersistenceAndBudgets(t *testing.T) {
	p, key, id := postgresFixture(t)
	s := openTestPostgres(t, p, key, id)
	diagnosticContract(t, s)
}
func diagnosticContract(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	if e := s.StartDiagnostics(ctx, 1<<20, 1<<20); e != nil {
		t.Fatal(e)
	}
	if e := s.StartDiagnostics(ctx, 1<<20, 1<<20); e != nil {
		t.Fatal("second initialization", e)
	}
	raw := bytes.Repeat([]byte("abcdefgh"), diagnostic.BodyLimit/8)
	d := domain.Diagnostic{RequestID: strings.Repeat("b", 32), TraceID: "trace-kept", CallerRequestID: "silvermoon-id", Layer: "prism_gate", StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Inbound: diagnostic.Compress(raw)}
	if e := s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal(e)
	}
	if e := s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal("idempotent write", e)
	}
	got, e := s.DiagnosticBody(ctx, d.RequestID, 0, "inbound")
	if e != nil || !bytes.Equal(got, raw) {
		t.Fatal("full body lost", e)
	}
	if _, e = s.Diagnostics(ctx, "silvermoon-id"); e != nil {
		t.Fatal("caller lookup", e)
	}
	if _, e = s.diagnostics.ExecContext(ctx, `UPDATE diagnostic_budget SET body_limit=body_used WHERE id=1`); e != nil {
		t.Fatal(e)
	}
	d.RequestID = strings.Repeat("c", 32)
	d.TraceID = "budget"
	d.Inbound = diagnostic.Compress([]byte("cannot fit"))
	if e = s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal(e)
	}
	records, e := s.Diagnostics(ctx, "budget")
	if e != nil || records[0].Inbound.State != "storage_budget" {
		t.Fatal(records, e)
	}
	d.RequestID = strings.Repeat("d", 32)
	d.TraceID = "expired"
	d.StartedAt = time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	if e = s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Diagnostics(ctx, "expired"); !errors.Is(e, ErrLogExpired) {
		t.Fatal("retention not enforced", e)
	}
	if _, e = s.CleanupDiagnostics(ctx, time.Now()); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Diagnostics(ctx, "expired"); !errors.Is(e, domain.ErrNotFound) {
		t.Fatal("expired record not removed", e)
	}
}
