package domain

type PoolStatus struct {
	Open      int   `json:"open"`
	InUse     int   `json:"in_use"`
	Maximum   int   `json:"maximum"`
	WaitCount int64 `json:"wait_count"`
}
type NodeStatus struct {
	InstanceID string  `json:"instance_id"`
	SampledAt  string  `json:"sampled_at"`
	HeapBytes  uint64  `json:"heap_bytes"`
	RSSBytes   *uint64 `json:"rss_bytes"`
	Active     int     `json:"active"`
	Queued     int     `json:"queued"`
}
type OperationsStatus struct {
	ClusterKnown      bool         `json:"cluster_known"`
	RSSBytes          *uint64      `json:"rss_bytes"`
	CPUPercent        *float64     `json:"cpu_percent"`
	LogBytes          *int64       `json:"log_bytes"`
	DiskSampledAt     string       `json:"disk_sampled_at"`
	DiskKnown         bool         `json:"disk_known"`
	SampleStale       bool         `json:"sample_stale"`
	Active            int          `json:"active"`
	Queued            int          `json:"queued"`
	ParseBytes        int64        `json:"parse_bytes"`
	TemporaryBytes    int64        `json:"temporary_bytes"`
	SnapshotBytes     int64        `json:"snapshot_bytes"`
	SnapshotVersions  int          `json:"snapshot_versions"`
	ConfigPool        PoolStatus   `json:"config_pool"`
	LogPool           PoolStatus   `json:"log_pool"`
	LogHealth         LogHealth    `json:"log_health"`
	Nodes             []NodeStatus `json:"nodes"`
	NodesKnown        bool         `json:"nodes_known"`
	NodesSampledAt    string       `json:"nodes_sampled_at"`
	LastMaintenanceAt string       `json:"last_maintenance_at"`
	MaintenanceOK     bool         `json:"maintenance_ok"`
}
