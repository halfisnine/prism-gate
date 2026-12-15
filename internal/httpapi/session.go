package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Authentication is enforced by admin before either session operation runs.
func (s *Server) manageSession(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/admin/session" {
		return false
	}
	switch r.Method {
	case http.MethodPost:
		// Only the socket peer is trustworthy without a configured proxy boundary.
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		clientIP := ""
		if err == nil {
			if addr, err := netip.ParseAddr(host); err == nil {
				clientIP = addr.WithZone("").Unmap().String()
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.repo.RecordAdminLogin(ctx, clientIP); err != nil {
			s.managementError(w, err)
			return true
		}
	case http.MethodGet:
		// Revalidation after refresh is deliberately read-only.
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "此接口仅支持登录或认证检查。")
		return true
	}
	data(w, map[string]any{"role": "admin", "upstream_slots": []string{"upstream-a", "upstream-b"}})
	return true
}
