// Package contract contains the wire-level data transfer objects exchanged
// between the Agent, the Platform API, the CLI and the Dashboard.
//
// These types are transport DTOs only. Domain models live in the respective
// internal/<component>/domain packages and are mapped at the boundaries.
package contract

import "time"

// Agent deployment modes.
const (
	AgentModeHost    = "host"    // standalone server agent (systemd / launchd / Windows service)
	AgentModeNode    = "node"    // Kubernetes DaemonSet node agent
	AgentModeCluster = "cluster" // Kubernetes cluster collector (Deployment)
)

// Header names used by agents.
const (
	HeaderAgentID         = "X-ObservePilot-Agent-ID"
	HeaderAuthorization   = "Authorization"
	AgentCredentialPrefix = "opa_" // agent credential token prefix
	EnrollmentTokenPrefix = "ope_" // enrollment token prefix
	APITokenPrefix        = "opk_" // reserved for personal access tokens
)

// EnrollRequest is sent by an agent exchanging a one-time enrollment token
// for a long-lived, rotatable agent identity.
type EnrollRequest struct {
	Token        string            `json:"token"`
	Hostname     string            `json:"hostname"`
	HostID       string            `json:"host_id"`
	OS           string            `json:"os"`
	Platform     string            `json:"platform"`
	Arch         string            `json:"arch"`
	AgentVersion string            `json:"agent_version"`
	Mode         string            `json:"mode"`
	Labels       map[string]string `json:"labels,omitempty"`
}

// EnrollResponse carries the agent identity and credential.
type EnrollResponse struct {
	AgentID             string    `json:"agent_id"`
	ServerID            string    `json:"server_id"`
	OrganizationID      string    `json:"organization_id"`
	ProjectID           string    `json:"project_id"`
	Credential          string    `json:"credential"`
	CredentialExpiresAt time.Time `json:"credential_expires_at"`
	IngestURL           string    `json:"ingest_url"`
	ControlGRPCAddress  string    `json:"control_grpc_address"`
	HeartbeatIntervalS  int       `json:"heartbeat_interval_seconds"`
}

// CollectorStatus reports the runtime state of a single collector or discovery module.
type CollectorStatus struct {
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`  // metric, log, discovery, lifecycle
	State       string     `json:"state"` // running, degraded, failed, stopped, disabled, unavailable
	LastError   string     `json:"last_error,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	IntervalS   int        `json:"interval_seconds,omitempty"`
	Runs        int64      `json:"runs"`
	Failures    int64      `json:"failures"`
}

// Capability statuses. Coverage must be reported transparently (AGENTS.md §23).
const (
	CapabilitySupported           = "supported"
	CapabilityUnavailable         = "unavailable"          // technology not present on host
	CapabilityPermissionDenied    = "permission_denied"    // present but agent lacks access
	CapabilityUnsupported         = "unsupported"          // present but configuration not supported (e.g. log driver)
	CapabilityRequiresIntegration = "requires_integration" // detected, needs exporter / credentials
	CapabilityDisabled            = "disabled"
	CapabilityError               = "error"
)

// Capability describes whether the agent can observe a given technology.
type Capability struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	// Attributes carry machine-readable details (e.g. the Kubernetes cluster
	// an agent can operate on).
	Attributes map[string]string `json:"attributes,omitempty"`
}

// CapabilityK8sAPI is reported by every agent that serves Kubernetes tasks
// (k8s.*), whatever its mode. Attributes: cluster_name, cluster_uid, actions.
const CapabilityK8sAPI = "kubernetes_api"

// AgentStats is the agent self-monitoring snapshot (AGENTS.md §20.2).
type AgentStats struct {
	CPUPercent       float64    `json:"cpu_percent"`
	MemoryRSSBytes   uint64     `json:"memory_rss_bytes"`
	Goroutines       int        `json:"goroutines"`
	QueueItems       int64      `json:"queue_items"`
	QueueBytes       int64      `json:"queue_bytes"`
	QueueMaxBytes    int64      `json:"queue_max_bytes"`
	Dropped          int64      `json:"dropped"`
	ExportRetries    int64      `json:"export_retries"`
	Exported         int64      `json:"exported"`
	LastExport       *time.Time `json:"last_export,omitempty"`
	LastCollection   *time.Time `json:"last_collection,omitempty"`
	LastHeartbeat    *time.Time `json:"last_heartbeat,omitempty"`
	UptimeSeconds    int64      `json:"uptime_seconds"`
	ResourcesTracked int        `json:"resources_tracked"`
}

// HeartbeatRequest is sent periodically by every agent.
type HeartbeatRequest struct {
	AgentVersion  string            `json:"agent_version"`
	Mode          string            `json:"mode"`
	Hostname      string            `json:"hostname"`
	ConfigVersion int64             `json:"config_version"`
	Collectors    []CollectorStatus `json:"collectors"`
	Capabilities  []Capability      `json:"capabilities"`
	Stats         AgentStats        `json:"stats"`
	SentAt        time.Time         `json:"sent_at"`
}

// HeartbeatResponse lets the control plane nudge the agent.
type HeartbeatResponse struct {
	ServerTime       time.Time `json:"server_time"`
	ConfigVersion    int64     `json:"config_version"`
	DesiredVersion   string    `json:"desired_version,omitempty"`
	RotateCredential bool      `json:"rotate_credential"`
}

// CollectorOverride is a remotely managed collector setting.
type CollectorOverride struct {
	Enabled  *bool  `json:"enabled,omitempty"`
	Interval string `json:"interval,omitempty"` // Go duration string
}

// RemoteConfig is the versioned configuration document delivered by the control plane.
type RemoteConfig struct {
	Version        int64                        `json:"version"`
	Environment    string                       `json:"environment,omitempty"`
	Region         string                       `json:"region,omitempty"`
	Labels         map[string]string            `json:"labels,omitempty"`
	Collectors     map[string]CollectorOverride `json:"collectors,omitempty"`
	ExcludeMetrics []string                     `json:"exclude_metrics,omitempty"`
	RedactPatterns []string                     `json:"redact_patterns,omitempty"`
	// RedactPII enables built-in PII rules on log bodies and attributes:
	// email, credit_card, jwt, ipv4, phone, iban, all.
	RedactPII []string  `json:"redact_pii,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RotateCredentialResponse returns a fresh agent credential.
type RotateCredentialResponse struct {
	Credential          string    `json:"credential"`
	CredentialExpiresAt time.Time `json:"credential_expires_at"`
}

// UpgradeInfo describes the release an agent should upgrade to.
type UpgradeInfo struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}
