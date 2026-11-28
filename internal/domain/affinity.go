package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

type ResponseAffinity struct {
	AssociationID   string    `json:"association_id,omitempty"`
	Protocol        Protocol  `json:"protocol"`
	UpstreamSlot    string    `json:"upstream_slot"`
	ResponseHash    string    `json:"response_id_hash"`
	PublicModel     string    `json:"public_model"`
	DownstreamModel string    `json:"downstream_model"`
	TargetID        string    `json:"target_route_id"`
	ChannelID       string    `json:"channel_id"`
	RouteIdentityID string    `json:"route_identity_id"`
	KeyID           string    `json:"key_id"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}

func ResponseHash(id string) string { h := sha256.Sum256([]byte(id)); return hex.EncodeToString(h[:]) }

// All custom headers affect account identity unless explicitly known to be
// transport metadata. IP injection is separate from custom header policy.
func RouteFingerprint(ch Channel) string {
	u, _ := url.Parse(ch.BaseURL)
	if u != nil {
		u.Scheme = strings.ToLower(u.Scheme)
		port := u.Port()
		if port == "" {
			if u.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		u.Host = net.JoinHostPort(strings.ToLower(u.Hostname()), port)
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
		u.Fragment = ""
		u.RawQuery = u.Query().Encode()
	}
	headers := map[string]string{}
	removed := []string{}
	metadata := func(k string) bool {
		switch strings.ToLower(k) {
		case "user-agent", "traceparent", "tracestate", "x-request-id":
			return true
		}
		return false
	}
	for k, v := range ch.HeaderSet {
		if !metadata(k) {
			headers[strings.ToLower(k)] = v
		}
	}
	for _, k := range ch.HeaderRemove {
		if !metadata(k) {
			removed = append(removed, strings.ToLower(k))
		}
	}
	sort.Strings(removed)
	raw, _ := json.Marshal([]any{u.String(), ch.Adapter, headers, removed})
	return ResponseHash(string(raw))
}
func EffectiveRouteIdentity(ch Channel, version VersionID) string {
	if ch.RouteIdentityID != "" {
		return ch.RouteIdentityID
	}
	return "route-" + ResponseHash(fmt.Sprintf("legacy/%d/%s/%s", version, ch.ID, RouteFingerprint(ch)))
}

// Compare against the current generation, never the rollback source's identity.
func AssignRouteIdentities(next *BusinessConfig, active BusinessConfig, version VersionID) {
	old := map[string]Channel{}
	for _, ch := range active.Channels {
		old[ch.ID] = ch
	}
	for i, ch := range next.Channels {
		prev, ok := old[ch.ID]
		if ok && RouteFingerprint(ch) == RouteFingerprint(prev) {
			next.Channels[i].RouteIdentityID = EffectiveRouteIdentity(prev, version)
		} else {
			next.Channels[i].RouteIdentityID = "route-" + ResponseHash(fmt.Sprintf("generation/%d/%s/%s", version, ch.ID, RouteFingerprint(ch)))
		}
	}
}
