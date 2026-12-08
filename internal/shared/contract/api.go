package contract

import "time"

// ErrorResponse is the uniform API error body.
type ErrorResponse struct {
	Error     string `json:"error"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// Page is a generic paginated list envelope.
type Page[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// Health is the body of health endpoints.
type Health struct {
	Status  string            `json:"status"`
	Version string            `json:"version"`
	Checks  map[string]string `json:"checks,omitempty"`
}

// WhoAmI describes the authenticated principal.
type WhoAmI struct {
	Subject       string       `json:"subject"`
	Email         string       `json:"email,omitempty"`
	Name          string       `json:"name,omitempty"`
	Organizations []Membership `json:"organizations"`
}

// Membership links a user to an organization with a role.
type Membership struct {
	OrganizationID   string `json:"organization_id"`
	OrganizationSlug string `json:"organization_slug"`
	Role             string `json:"role"`
}

// Organization DTO.
type Organization struct {
	ID        string    `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// Project DTO.
type Project struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	Slug           string    `json:"slug"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"created_at"`
}

// Server DTO — a monitored machine (physical, virtual or Kubernetes node host).
type Server struct {
	ID             string            `json:"id"`
	OrganizationID string            `json:"organization_id"`
	ProjectID      string            `json:"project_id"`
	Name           string            `json:"name"`
	Hostname       string            `json:"hostname"`
	HostID         string            `json:"host_id"`
	OS             string            `json:"os"`
	Platform       string            `json:"platform"`
	Arch           string            `json:"arch"`
	Status         string            `json:"status"` // online, offline, pending
	AgentID        string            `json:"agent_id,omitempty"`
	AgentVersion   string            `json:"agent_version,omitempty"`
	LastHeartbeat  *time.Time        `json:"last_heartbeat,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
	ResourceCounts map[string]int    `json:"resource_counts,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
}

// Agent DTO.
type Agent struct {
	ID                  string            `json:"id"`
	OrganizationID      string            `json:"organization_id"`
	ProjectID           string            `json:"project_id"`
	ServerID            string            `json:"server_id"`
	Hostname            string            `json:"hostname"`
	Mode                string            `json:"mode"`
	Version             string            `json:"version"`
	DesiredVersion      string            `json:"desired_version,omitempty"`
	Status              string            `json:"status"`
	LastHeartbeat       *time.Time        `json:"last_heartbeat,omitempty"`
	ConfigVersion       int64             `json:"config_version"`
	AppliedConfig       int64             `json:"applied_config_version"`
	Collectors          []CollectorStatus `json:"collectors,omitempty"`
	Capabilities        []Capability      `json:"capabilities,omitempty"`
	Stats               *AgentStats       `json:"stats,omitempty"`
	CredentialExpiresAt *time.Time        `json:"credential_expires_at,omitempty"`
	CreatedAt           time.Time         `json:"created_at"`
}

// CreateEnrollmentTokenRequest is used by CLI / dashboard to create a one-time token.
type CreateEnrollmentTokenRequest struct {
	ProjectID   string            `json:"project_id"`
	Description string            `json:"description,omitempty"`
	TTLSeconds  int               `json:"ttl_seconds,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
}

// EnrollmentToken DTO. Token is only returned once, on creation.
type EnrollmentToken struct {
	ID          string     `json:"id"`
	ProjectID   string     `json:"project_id"`
	Token       string     `json:"token,omitempty"`
	Description string     `json:"description,omitempty"`
	ExpiresAt   time.Time  `json:"expires_at"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	InstallCmd  string     `json:"install_command,omitempty"`
}

// Overview summarises the whole (scoped) infrastructure.
type Overview struct {
	TotalServers       int            `json:"total_servers"`
	OnlineServers      int            `json:"online_servers"`
	OfflineServers     int            `json:"offline_servers"`
	CPUUtilization     *float64       `json:"cpu_utilization,omitempty"`
	MemoryUtilization  *float64       `json:"memory_utilization,omitempty"`
	DiskUtilization    *float64       `json:"disk_utilization,omitempty"`
	ContainerCount     int            `json:"container_count"`
	RunningContainers  int            `json:"running_containers"`
	KubernetesClusters int            `json:"kubernetes_clusters"`
	ActiveAlerts       int            `json:"active_alerts"`
	RecentIncidents    []AlertEvent   `json:"recent_incidents"`
	ResourceCounts     map[string]int `json:"resource_counts"`
}

// MetricQueryRequest describes a PromQL / MetricsQL query.
type MetricQueryRequest struct {
	Query string    `json:"query"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Step  string    `json:"step,omitempty"`
}

// MetricSeries is one time series of a range query.
type MetricSeries struct {
	Labels map[string]string `json:"labels"`
	Points [][2]float64      `json:"points"` // [unix_seconds, value]
}

// MetricQueryResult is the response of a metrics query.
type MetricQueryResult struct {
	Query  string         `json:"query"`
	Series []MetricSeries `json:"series"`
}

// LogEntry is one log line returned by the platform.
type LogEntry struct {
	Timestamp time.Time         `json:"timestamp"`
	Line      string            `json:"line"`
	Labels    map[string]string `json:"labels"`
}

// LogQueryResult is the response of a logs query.
type LogQueryResult struct {
	Query   string     `json:"query"`
	Entries []LogEntry `json:"entries"`
}

// Alert rule severities.
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
)

// AlertRule DTO.
type AlertRule struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"project_id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Source      string            `json:"source,omitempty"` // metrics (MetricsQL, default) or logs (LogQL metric query)
	Expr        string            `json:"expr"`             // MetricsQL / LogQL expression evaluated per series
	Operator    string            `json:"operator"`         // >, >=, <, <=, ==, !=
	Threshold   float64           `json:"threshold"`
	For         string            `json:"for"` // duration the condition must hold
	Severity    string            `json:"severity"`
	Labels      map[string]string `json:"labels,omitempty"`
	Enabled     bool              `json:"enabled"`
	CreatedAt   time.Time         `json:"created_at"`
}

// Alert is a currently active (pending/firing) alert instance.
type Alert struct {
	ID          string            `json:"id"`
	RuleID      string            `json:"rule_id"`
	RuleName    string            `json:"rule_name"`
	ProjectID   string            `json:"project_id"`
	Fingerprint string            `json:"fingerprint"`
	State       string            `json:"state"` // pending, firing, resolved
	Severity    string            `json:"severity"`
	Labels      map[string]string `json:"labels"`
	Value       float64           `json:"value"`
	StartsAt    time.Time         `json:"starts_at"`
	EndsAt      *time.Time        `json:"ends_at,omitempty"`
	Silenced    bool              `json:"silenced"`
}

// AlertEvent is an entry of the incident history.
type AlertEvent struct {
	ID        string            `json:"id"`
	AlertID   string            `json:"alert_id"`
	RuleName  string            `json:"rule_name"`
	Severity  string            `json:"severity"`
	State     string            `json:"state"`
	Labels    map[string]string `json:"labels"`
	Value     float64           `json:"value"`
	CreatedAt time.Time         `json:"created_at"`
}

// Silence suppresses notifications for matching alerts.
type Silence struct {
	ID        string            `json:"id"`
	ProjectID string            `json:"project_id"`
	Matchers  map[string]string `json:"matchers"`
	Comment   string            `json:"comment"`
	CreatedBy string            `json:"created_by"`
	StartsAt  time.Time         `json:"starts_at"`
	EndsAt    time.Time         `json:"ends_at"`
}

// NotificationChannel delivers alert notifications.
type NotificationChannel struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"project_id"`
	Name        string            `json:"name"`
	Type        string            `json:"type"` // webhook, slack
	URL         string            `json:"url"`
	MinSeverity string            `json:"min_severity"`
	Matchers    map[string]string `json:"matchers,omitempty"`
	Enabled     bool              `json:"enabled"`
}

// AuditLog entry.
type AuditLog struct {
	ID             string         `json:"id"`
	OrganizationID string         `json:"organization_id"`
	Actor          string         `json:"actor"`
	ActorType      string         `json:"actor_type"`
	Action         string         `json:"action"`
	Target         string         `json:"target"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// Diagnosis summarises the health of a server / agent.
type Diagnosis struct {
	Target   string           `json:"target"`
	Status   string           `json:"status"` // ok, warning, critical
	Findings []DiagnosisCheck `json:"findings"`
}

// DiagnosisCheck is a single diagnostic finding.
type DiagnosisCheck struct {
	Check   string `json:"check"`
	Status  string `json:"status"`
	Message string `json:"message"`
}
