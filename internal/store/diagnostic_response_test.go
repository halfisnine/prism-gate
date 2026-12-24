package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/halfisnine/prism-gate/internal/diagnostic"
	"github.com/halfisnine/prism-gate/internal/domain"
	"io"
	"testing"
	"time"
)

func TestSQLiteDiagnosticResponseAndPreview(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	diagnosticResponseContract(t, s)
}
func TestPostgresDiagnosticResponseAndPreview(t *testing.T) {
	path, key, id := postgresFixture(t)
	s := openTestPostgres(t, path, key, id)
	diagnosticResponseContract(t, s)
}
func diagnosticResponseContract(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	if e := s.StartDiagnostics(ctx, 1<<20, 1<<20); e != nil {
		t.Fatal(e)
	}
	raw := append(bytes.Repeat([]byte("large response "), 10000), []byte("END-MARKER")...)
	r := diagnostic.New("response-id", "response-trace", "", 2)
	body := r.Body(io.NopCloser(bytes.NewReader(raw)))
	io.Copy(io.Discard, body)
	body.Close()
	d := r.Finish("provider_error")
	if e := s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal(e)
	}
	got, e := s.DiagnosticBody(ctx, d.RequestID, 2, "response")
	if e != nil || !bytes.Equal(got, raw) {
		t.Fatal(e)
	}
	p, e := s.DiagnosticPreview(ctx, d.RequestID, 2)
	if e != nil || len(p.Segments) != 2 || p.Segments[1].Offset != int64(len(raw)-diagnostic.PreviewTail) || p.Segments[1].Data != base64.StdEncoding.EncodeToString(raw[len(raw)-diagnostic.PreviewTail:]) {
		t.Fatal(p, e)
	}
	records, e := s.Diagnostics(ctx, "response-trace")
	if e != nil || records[0].ResponsePreview.State != "stored" || len(records[0].ResponsePreview.Data) > 0 {
		t.Fatal(records, e)
	}
	var summary, full int64
	s.diagnostics.QueryRowContext(ctx, `SELECT summary_used,body_used FROM diagnostic_budget WHERE id=1`).Scan(&summary, &full)
	if summary < 64<<10 || full <= 0 {
		t.Fatal("preview bytes unbudgeted", summary, full)
	}
	if _, e = s.diagnostics.ExecContext(ctx, `UPDATE diagnostic_budget SET body_limit=body_used WHERE id=1`); e != nil {
		t.Fatal(e)
	}
	d.RequestID = "response-budget"
	*d.Response = diagnostic.Compress(raw)
	d.ResponsePreview.State = "pending"
	if e = s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal(e)
	}
	records, e = s.Diagnostics(ctx, d.RequestID)
	if e != nil || records[0].Response.State != "storage_budget" || records[0].ResponsePreview.State != "stored" {
		t.Fatal(records, e)
	}
	d.RequestID = "response-expired"
	d.StartedAt = time.Now().Add(-8 * 24 * time.Hour).Format(time.RFC3339Nano)
	*d.Response = diagnostic.Compress(raw)
	d.ResponsePreview.State = "pending"
	if e = s.WriteDiagnostics(ctx, []domain.Diagnostic{d}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CleanupDiagnostics(ctx, time.Now()); e != nil {
		t.Fatal(e)
	}
	var count int
	s.diagnostics.QueryRowContext(ctx, `SELECT COUNT(*) FROM diagnostic_previews WHERE request_id=?`, d.RequestID).Scan(&count)
	if count != 0 {
		t.Fatal("expired preview retained")
	}
}
