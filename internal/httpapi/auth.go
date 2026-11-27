package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
)

type credentials struct {
	admin    [32]byte
	upstream map[string][32]byte
}

func newCredentials(c bootstrap.Config) credentials {
	a := credentials{admin: sha256.Sum256([]byte(c.Auth.AdminKey)), upstream: map[string][32]byte{}}
	for _, k := range c.Auth.UpstreamKeys {
		a.upstream[k.ID] = sha256.Sum256([]byte(k.Value))
	}
	return a
}
func credential(r *http.Request, admin bool) (string, error) {
	values := []string{}
	for _, s := range r.Header.Values("Authorization") {
		parts := strings.Fields(s)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return "", errors.New("invalid authorization")
		}
		values = append(values, parts[1])
	}
	for _, name := range []string{"X-Api-Key", "X-Goog-Api-Key"} {
		if admin && len(r.Header.Values(name)) > 0 {
			return "", errors.New("admin accepts Bearer only")
		}
		values = append(values, r.Header.Values(name)...)
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return "", errors.New("invalid query")
	}
	queryKeys, queryPresent := query["key"]
	if admin && queryPresent {
		return "", errors.New("admin accepts Bearer only")
	}
	values = append(values, queryKeys...)
	if len(values) == 0 || values[0] == "" || len(values[0]) > 512 {
		return "", errors.New("missing credential")
	}
	for _, v := range values {
		if v != values[0] {
			return "", errors.New("conflicting credentials")
		}
	}
	return values[0], nil
}
func (a credentials) authorized(r *http.Request, admin bool) bool {
	key, err := credential(r, admin)
	if err != nil {
		return false
	}
	digest := sha256.Sum256([]byte(key))
	if admin {
		return subtle.ConstantTimeCompare(digest[:], a.admin[:]) == 1
	}
	valid := 0
	for _, expected := range a.upstream {
		valid |= subtle.ConstantTimeCompare(digest[:], expected[:])
	}
	return valid == 1
}

func (a credentials) upstreamSlot(r *http.Request) string {
	key, err := credential(r, false)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256([]byte(key))
	slot := ""
	for id, expected := range a.upstream {
		if subtle.ConstantTimeCompare(digest[:], expected[:]) == 1 {
			slot = id
		}
	}
	return slot
}
