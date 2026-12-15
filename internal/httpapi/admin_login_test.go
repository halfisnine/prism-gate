package httpapi

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/halfisnine/prism-gate/internal/domain"
)

func TestAdminLoginAuditAuthenticationAndReadOnlyRevalidation(t *testing.T) {
	f := entitySetup(t)
	before, pending := f.live(), f.draft()
	versions := f.count("config_versions")
	call := func(method, path, key, peer string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/"+path, nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-For", "198.51.100.99")
		req.Header.Set("Forwarded", "for=198.51.100.98")
		w := httptest.NewRecorder()
		f.server.Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	for _, key := range []string{"", "wrong-admin-key", f.server.config.Auth.UpstreamKeys[0].Value} {
		call("POST", "live/session", key, "192.0.2.4:12345", 401)
	}
	call("POST", "session?key="+f.admin, "", "192.0.2.4:12345", 401)
	for _, path := range []string{"session", "live/session"} {
		call("GET", path, f.admin, "192.0.2.4:12345", 200)
	}
	if f.count("operation_audits") != 0 {
		t.Fatal("authentication failure or read created login audit")
	}
	for i, peer := range []string{"192.0.2.4:12345", "[2001:db8::7]:45678", "[::ffff:192.0.2.8]:2"} {
		path := []string{"session", "live/session", "live/session"}[i]
		body := call("POST", path, f.admin, peer, 200)
		if !strings.Contains(body, `"role":"admin"`) {
			t.Fatal(body)
		}
		page, err := f.repo.Audits(context.Background(), domain.PageQuery{Limit: 20})
		if err != nil || len(page.Items) != i+1 {
			t.Fatal(page, err)
		}
		event := page.Items[0]
		if event.Action != domain.AuditAdminLogin || event.EntityID != "admin" || event.EntityName != "管理控制台" || event.Details.ClientIP != []string{"192.0.2.4", "2001:db8::7", "192.0.2.8"}[i] || event.CreatedAt.IsZero() {
			t.Fatal(event)
		}
		if event.DraftRevision != 0 || event.VersionID != 0 || event.StateRevision != 0 {
			t.Fatal("login fabricated config/state version", event)
		}
	}
	raw := f.call("GET", "live/audits?limit=20", nil, 200, nil)
	for _, secret := range []string{f.admin, "wrong-admin-key", "Authorization", "198.51.100.99", "198.51.100.98"} {
		if strings.Contains(raw, secret) {
			t.Fatal("audit included credential or untrusted forwarded IP")
		}
	}
	call("GET", "live/session", f.admin, "192.0.2.4:12345", 200)
	call("DELETE", "live/session", f.admin, "192.0.2.4:12345", 405)
	if f.count("operation_audits") != 3 || f.count("config_versions") != versions || !reflect.DeepEqual(f.live(), before) || !reflect.DeepEqual(f.draft(), pending) {
		t.Fatal("login modified configuration or read duplicated audit")
	}
}

func TestAdminLoginAuditFailureIsNotSuccessfulLogin(t *testing.T) {
	f := entitySetup(t)
	before := f.live()
	f.exec(`CREATE TRIGGER reject_login_audit BEFORE INSERT ON operation_audits BEGIN SELECT RAISE(ABORT,'injected audit failure'); END`)
	f.call("POST", "live/session", nil, 503, nil)
	if f.count("operation_audits") != 0 || !reflect.DeepEqual(f.live(), before) {
		t.Fatal("failed audit partially committed")
	}
	f.call("GET", "live/session", nil, 200, nil)
	f.exec(`DROP TRIGGER reject_login_audit`)
	f.call("POST", "live/session", nil, 200, nil)
	if f.count("operation_audits") != 1 {
		t.Fatal("login retry did not persist one audit")
	}
}
