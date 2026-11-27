package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/halfisnine/prism-gate/internal/finalerror"
	"net/http"
)

func (s *Server) manageErrorRules(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/api/admin/error-rules/new-id":
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			s.storageError(w)
			return true
		}
		data(w, map[string]string{"id": "rule_" + hex.EncodeToString(id[:])})
		return true
	case "/api/admin/error-rules/preview":
		var req finalerror.PreviewRequest
		if !readManagementJSON(w, r, &req) {
			return true
		}
		if err := req.Validate(); err != nil {
			s.managementError(w, err)
			return true
		}
		data(w, finalerror.Resolve(req.Protocol, req.Error, req.Global, req.Channel, req.Quota))
		return true
	}
	return false
}
