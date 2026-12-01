package core

import "time"

// EngineType identifies the underlying browser kernel.
type EngineType string

const (
	EngineCamoufox EngineType = "camoufox"
	EngineChromium EngineType = "chromium"
)

// ProfileStatus tracks the lifecycle state of a browser profile.
type ProfileStatus string

const (
	StatusStopped  ProfileStatus = "stopped"
	StatusStarting ProfileStatus = "starting"
	StatusRunning  ProfileStatus = "running"
	StatusStopping ProfileStatus = "stopping"
	StatusError    ProfileStatus = "error"
)

// ProxyConfig defines an upstream proxy binding (credentials stored encrypted at rest).
type ProxyConfig struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Scheme      string    `json:"scheme"` // socks5 | http | https
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	Username    string    `json:"username,omitempty"`
	Password    string    `json:"password,omitempty"`
	HasPassword bool      `json:"has_password"`
	ExitIP      string    `json:"exit_ip,omitempty"`
	Country     string    `json:"country,omitempty"`
	Timezone    string    `json:"timezone,omitempty"`
	LatencyMs   int64     `json:"latency_ms,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Profile represents an isolated browser identity and environment.
type Profile struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Engine          EngineType    `json:"engine"`
	OSTarget        string        `json:"os_target"` // windows | macos | linux
	GroupID         string        `json:"group_id,omitempty"`
	Tags            []string      `json:"tags,omitempty"`
	ProxyID         string        `json:"proxy_id,omitempty"`
	Proxy           *ProxyConfig  `json:"proxy,omitempty"`
	FingerprintJSON string        `json:"fingerprint_json,omitempty"`
	GeoIPAuto       bool          `json:"geoip_auto"`
	Humanize        bool          `json:"humanize"`
	StorageDir      string        `json:"storage_dir"`
	SnapshotVersion int64         `json:"snapshot_version"`
	LeaseOwner      string        `json:"lease_owner,omitempty"`
	LeaseExpiresAt  *time.Time    `json:"lease_expires_at,omitempty"`
	Status          ProfileStatus `json:"status"`
	LastError       string        `json:"last_error,omitempty"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

// Session represents a live running browser process and its dedicated local proxy gateway.
type Session struct {
	ID             string    `json:"id"`
	ProfileID      string    `json:"profile_id"`
	Engine         string    `json:"engine"`
	PID            int       `json:"pid"`
	LocalProxyPort int       `json:"local_proxy_port"`
	DebugPort      int       `json:"debug_port"`
	DebugWSURL     string    `json:"debug_ws_url,omitempty"`
	ExitIP         string    `json:"exit_ip,omitempty"`
	StartedAt      time.Time `json:"started_at"`
}

// Snapshot records an encrypted tar.zst archive of a profile's browser_data.
type Snapshot struct {
	ID        string    `json:"id"`
	ProfileID string    `json:"profile_id"`
	Version   int64     `json:"version"`
	FilePath  string    `json:"file_path"`
	SizeBytes int64     `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// AuditLog records security-relevant actions with sensitive fields masked.
type AuditLog struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	ActorID   string    `json:"actor_id"`
	ProfileID string    `json:"profile_id,omitempty"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	IP        string    `json:"ip,omitempty"`
	Result    string    `json:"result"`
	Detail    string    `json:"detail,omitempty"`
}

// KernelStatus reports whether a browser kernel binary is installed and verified.
type KernelStatus struct {
	Engine    EngineType `json:"engine"`
	Installed bool       `json:"installed"`
	Version   string     `json:"version,omitempty"`
	ExecPath  string     `json:"exec_path,omitempty"`
	SHA256    string     `json:"sha256,omitempty"`
}
