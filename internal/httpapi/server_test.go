package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/store"
)

func fixture(t *testing.T) (*Server, bootstrap.Config) {
	t.Helper()
	c := bootstrap.Defaults()
	c.Auth.AdminKey = strings.Repeat("a", 40)
	c.Auth.UpstreamKeys = []bootstrap.UpstreamKey{{ID: "upstream-a", Value: strings.Repeat("b", 40)}, {ID: "upstream-b", Value: strings.Repeat("c", 40)}}
	repo, err := store.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return New(c, repo, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>PrismGate")}}, "test"), c
}
func request(t *testing.T, s *Server, method, path string, headers map[string]string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}
func TestCredentialBoundariesAndConflicts(t *testing.T) {
	s, c := fixture(t)
	cases := []struct {
		name, path, method string
		headers            map[string]string
		want               int
	}{
		{"anonymous admin", "/api/admin/session", "GET", nil, 401},
		{"upstream is not admin", "/api/admin/session", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.UpstreamKeys[0].Value}, 401},
		{"valid admin", "/api/admin/session", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 200},
		{"admin query forbidden", "/api/admin/session?key=" + c.Auth.AdminKey, "GET", nil, 401},
		{"admin is not upstream", "/v1/models", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 401},
		{"conflicting inference auth", "/v1/models", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.UpstreamKeys[0].Value, "X-Api-Key": c.Auth.UpstreamKeys[1].Value}, 401},
		{"Gemini query auth", "/v1beta/models?key=" + c.Auth.UpstreamKeys[1].Value, "GET", nil, 200},
		{"malformed query rejected", "/v1/models?key=%ZZ", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.UpstreamKeys[0].Value}, 401},
		{"ambiguous repeated query", "/v1beta/models?key=" + c.Auth.UpstreamKeys[0].Value + "&key=" + c.Auth.UpstreamKeys[1].Value, "GET", nil, 401},
		{"bad page size", "/api/admin/releases?limit=101", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 400},
		{"bad cursor", "/api/admin/releases?cursor=-1", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 400},
		{"noncanonical cursor", "/api/admin/releases?cursor=%2B1", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 400},
		{"repeated page size", "/api/admin/releases?limit=1&limit=2", "GET", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 400},
		{"write not mocked", "/api/admin/draft", "PATCH", map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}, 501},
		{"not inference ready", "/readyz", "GET", nil, 503},
		{"alive", "/healthz", "GET", nil, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := request(t, s, tc.method, tc.path, tc.headers)
			if status != tc.want {
				t.Fatalf("status %d want %d: %s", status, tc.want, body)
			}
			for _, key := range []string{c.Auth.AdminKey, c.Auth.UpstreamKeys[0].Value, c.Auth.UpstreamKeys[1].Value} {
				if strings.Contains(body, key) {
					t.Fatal("response leaked credentials")
				}
			}
		})
	}
}
func TestProtocolStubsAndPublicPricing(t *testing.T) {
	s, c := fixture(t)
	for _, p := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages", "/v1beta/models/example:generateContent"} {
		status, body := request(t, s, "POST", p, map[string]string{"Authorization": "Bearer " + c.Auth.UpstreamKeys[0].Value})
		if status != 501 || !json.Valid([]byte(body)) {
			t.Fatalf("invalid unimplemented response: %d %s", status, body)
		}
		if p == "/v1/messages" && !strings.Contains(body, `"type":"error"`) {
			t.Fatal("wrong Messages envelope")
		}
		if strings.HasPrefix(p, "/v1beta/") && !strings.Contains(body, `"status":"UNIMPLEMENTED"`) {
			t.Fatal("wrong Gemini envelope")
		}
	}
	status, body := request(t, s, "GET", "/api/pricing", nil)
	if status != 200 || !strings.Contains(body, `"data":[]`) || !strings.Contains(body, `"config_version":1`) {
		t.Fatalf("unexpected initial pricing: %s", body)
	}
	s.Drain()
	status, _ = request(t, s, "GET", "/api/pricing", nil)
	if status != 503 {
		t.Fatal("draining still accepts data requests")
	}
}
func TestRuntimeUsesCachedSampleAndStaticAssets(t *testing.T) {
	s, c := fixture(t)
	headers := map[string]string{"Authorization": "Bearer " + c.Auth.AdminKey}
	for _, p := range []string{"/api/admin/draft", "/api/admin/runtime", "/api/admin/releases", "/api/admin/overview"} {
		status, body := request(t, s, "GET", p, headers)
		if status != 200 || !json.Valid([]byte(body)) {
			t.Fatalf("invalid admin data: %s", body)
		}
	}
	first := s.sample.Load()
	_, _ = request(t, s, "GET", "/api/admin/runtime", headers)
	if s.sample.Load() != first {
		t.Fatal("page refresh triggered resource collection")
	}
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	r, err := http.Get(server.URL + "/admin/")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || !strings.Contains(string(body), "PrismGate") {
		t.Fatal("embedded assets not served")
	}
	for _, p := range []string{"/", "/admin"} {
		status, _ := request(t, s, "GET", p, nil)
		if status != http.StatusTemporaryRedirect {
			t.Fatalf("%s did not redirect to the admin frontend", p)
		}
	}
}
