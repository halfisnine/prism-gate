package domain

import "time"

type ResourceCollection struct {
	VersionsReleased int           `json:"versions_released"`
	VersionsDeleted  int           `json:"versions_deleted"`
	IPsReleased      int           `json:"ips_released"`
	SecretsReleased  int           `json:"secrets_released"`
	DraftRevision    DraftRevision `json:"draft_revision"`
	CollectedAt      time.Time     `json:"collected_at"`
}
type VersionLifetime struct {
	VersionID         VersionID  `json:"version_id"`
	MaxSeconds        int64      `json:"max_seconds"`
	RetiredAt         *time.Time `json:"retired_at"`
	RetainUntil       *time.Time `json:"retain_until"`
	ResourcesReleased bool       `json:"resources_released"`
}
type IPReservation struct {
	Address      string     `json:"address"`
	ReleaseAfter *time.Time `json:"release_after"`
	Reason       string     `json:"reason"`
}
