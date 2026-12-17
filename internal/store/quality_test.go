package store

import (
	"context"
	"encoding/json"
	"github.com/halfisnine/prism-gate/internal/domain"
	"strings"
	"testing"
)

func exerciseQualityStore(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	d, e := s.Draft(ctx)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.WriteChannel(ctx, "", domain.ChannelWrite{DraftRevision: d.Revision, ChannelInput: domain.ChannelInput{Name: "quality", Adapter: domain.NewAPI, BaseURL: "https://supplier.test/v1", Enabled: true, Protocols: []domain.Protocol{domain.Chat}}}, 3600)
	if e != nil {
		t.Fatal(e)
	}
	id := d.Config.Channels[0].ID
	cookie := "fake-quality-cookie"
	req := domain.QualitySourceWrite{DraftRevision: d.Revision, Source: domain.QualitySource{Enabled: true, Auth: "custom"}, Headers: map[string]*string{"Cookie": &cookie}}
	d, e = s.WriteQualitySource(ctx, id, req)
	if e != nil {
		t.Fatal(e)
	}
	src := d.Config.Channels[0].QualitySource
	if src.URL != "https://supplier.test/api/perf-metrics/summary" {
		t.Fatal(src)
	}
	raw, _ := json.Marshal(d)
	if strings.Contains(string(raw), cookie) {
		t.Fatal("secret in config")
	}
	var encrypted []byte
	if e = s.config.QueryRowContext(ctx, `SELECT ciphertext FROM quality_secrets WHERE id=?`, src.SecretRef).Scan(&encrypted); e != nil || strings.Contains(string(encrypted), cookie) {
		t.Fatal("encryption", e)
	}
	h, e := s.ResolveQualityHeaders(ctx, id, src.SecretRef)
	if e != nil || h["Cookie"] != cookie {
		t.Fatal("resolve", e)
	}
	if _, e = s.ResolveQualityHeaders(ctx, "different-channel", src.SecretRef); e == nil {
		t.Fatal("cross-channel credential resolved")
	}
	fp := domain.QualityFingerprint(d.Config.Channels[0])
	v := float64(99)
	snap := domain.QualitySnapshot{Result: &domain.QualityResult{FetchedAt: "2026-12-16T00:00:00Z", Hours: 24, Models: []domain.QualityModel{{ModelName: "native", QualityMetrics: domain.QualityMetrics{SuccessRate: &v}}}}}
	if _, e = s.SaveQualitySnapshot(ctx, id, d.Revision, fp, 24, 100, snap); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveQualitySnapshot(ctx, id, d.Revision, fp, 24, 99, domain.QualitySnapshot{Error: "older"}); e != domain.ErrConflict {
		t.Fatal("older result accepted", e)
	}
	failed, e := s.SaveQualitySnapshot(ctx, id, d.Revision, fp, 24, 101, domain.QualitySnapshot{Error: "private upstream error"})
	if e != nil || failed.Result == nil || failed.Result.FetchedAt != snap.Result.FetchedAt || strings.Contains(failed.Error, "private") {
		t.Fatal("retain failure", e)
	}
	loaded, e := s.QualitySnapshot(ctx, id, fp, 24)
	if e != nil || loaded.Error == "" || loaded.Result == nil {
		t.Fatal(loaded, e)
	}
	if _, e = s.SaveQualitySnapshot(ctx, id, d.Revision-1, fp, 24, 102, snap); e != domain.ErrConflict {
		t.Fatal("stale revision", e)
	}
	if _, e = s.SaveQualitySnapshot(ctx, id, d.Revision, "wrong-source", 24, 102, snap); e != domain.ErrConflict {
		t.Fatal("wrong source", e)
	}
	req.DraftRevision = d.Revision
	req.Source.URL = "https://other.test/api/perf-metrics/summary"
	req.Headers = nil
	if _, e = s.WriteQualitySource(ctx, id, req); e == nil {
		t.Fatal("cross-origin custom credential inherited")
	}
	req.ClearHeaders = true
	d, e = s.WriteQualitySource(ctx, id, req)
	if e != nil {
		t.Fatal(e)
	}
	if d.Config.Channels[0].QualitySource.SecretRef != "" {
		t.Fatal("clear headers failed")
	}
	if _, e = s.QualitySnapshot(ctx, id, fp, 24); e != domain.ErrNotFound {
		t.Fatal("old snapshot revived", e)
	}
}
func TestQualityStoreSQLite(t *testing.T) {
	s, e := OpenSQLite(context.Background(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	exerciseQualityStore(t, s)
}
func TestQualityStorePostgres(t *testing.T) {
	p, m, i := postgresFixture(t)
	s := openTestPostgres(t, p, m, i)
	defer s.Close()
	exerciseQualityStore(t, s)
}
