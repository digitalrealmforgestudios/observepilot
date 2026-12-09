// Package configuration defines the agent configuration model, defaults,
// validation and the merge logic for remotely delivered configuration.
package configuration

import (
	"fmt"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/logger"
)

// Toggle is a tri-state switch: "auto" enables a module only when its
// technology is detected, "true" forces it on (errors are reported),
// "false" disables it.
type Toggle string

// Toggle values.
const (
	ToggleAuto  Toggle = "auto"
	ToggleTrue  Toggle = "true"
	ToggleFalse Toggle = "false"
)

// Enabled reports whether the toggle is not disabled.
func (t Toggle) Enabled() bool {
	return strings.ToLower(string(t)) != string(ToggleFalse) && strings.ToLower(string(t)) != "disabled"
}

// Forced reports whether the module was explicitly enabled.
func (t Toggle) Forced() bool { return strings.ToLower(string(t)) == string(ToggleTrue) }

// Config is the complete agent configuration.
type Config struct {
	Agent        AgentConfig        `mapstructure:"agent"`
	Platform     PlatformConfig     `mapstructure:"platform"`
	Log          logger.Config      `mapstructure:"log"`
	Health       HealthConfig       `mapstructure:"health"`
	Buffer       BufferConfig       `mapstructure:"buffer"`
	Pipeline     PipelineConfig     `mapstructure:"pipeline"`
	Heartbeat    HeartbeatConfig    `mapstructure:"heartbeat"`
	Discovery    DiscoveryConfig    `mapstructure:"discovery"`
	Collectors   CollectorsConfig   `mapstructure:"collectors"`
	Integrations IntegrationsConfig `mapstructure:"integrations"`
	Upgrade      UpgradeConfig      `mapstructure:"upgrade"`
	Receivers    ReceiversConfig    `mapstructure:"receivers"`
	Actions      ActionsConfig      `mapstructure:"actions"`
}

// AgentConfig holds identity-related settings.
type AgentConfig struct {
	Mode        string            `mapstructure:"mode"` // host, node, cluster
	DataDir     string            `mapstructure:"data_dir"`
	HostID      string            `mapstructure:"host_id"` // optional override
	Hostname    string            `mapstructure:"hostname"`
	Environment string            `mapstructure:"environment"`
	Region      string            `mapstructure:"region"`
	Labels      map[string]string `mapstructure:"labels"`
	HostRoot    string            `mapstructure:"host_root"` // e.g. /host when containerized
}

// PlatformConfig describes how to reach the ObservePilot platform.
type PlatformConfig struct {
	URL                string        `mapstructure:"url"`
	IngestURL          string        `mapstructure:"ingest_url"`
	ControlGRPCAddress string        `mapstructure:"control_grpc_address"`
	EnrollmentToken    string        `mapstructure:"enrollment_token"`
	EnrollmentFile     string        `mapstructure:"enrollment_token_file"`
	Timeout            time.Duration `mapstructure:"timeout"`
	TLS                TLSConfig     `mapstructure:"tls"`
}

// TLSConfig configures outbound TLS.
type TLSConfig struct {
	CAFile             string `mapstructure:"ca_file"`
	InsecureSkipVerify bool   `mapstructure:"insecure_skip_verify"`
	GRPCInsecure       bool   `mapstructure:"grpc_insecure"` // plaintext gRPC (development only)
}

// ReceiversConfig configures telemetry receivers for instrumented applications.
type ReceiversConfig struct {
	OTLP OTLPReceiverConfig `mapstructure:"otlp"`
}

// OTLPReceiverConfig is the local OTLP receiver (APM traces, app metrics and
// logs). Applications send to the agent; the agent queues and forwards.
type OTLPReceiverConfig struct {
	Enabled         bool     `mapstructure:"enabled"`
	GRPCListen      string   `mapstructure:"grpc_listen"` // empty disables gRPC
	HTTPListen      string   `mapstructure:"http_listen"` // empty disables HTTP
	AuthToken       string   `mapstructure:"auth_token"`  // optional shared secret
	MaxRequestBytes int      `mapstructure:"max_request_bytes"`
	CORSOrigins     []string `mapstructure:"cors_origins"` // browser (web SDK) origins
}

// HealthConfig configures the local-only health endpoint.
type HealthConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Listen  string `mapstructure:"listen"`
}

// BufferConfig configures the persistent telemetry queue (AGENTS.md §10).
type BufferConfig struct {
	MaxBytes     int64         `mapstructure:"max_bytes"`
	MaxAge       time.Duration `mapstructure:"max_age"`
	FullBehavior string        `mapstructure:"full_behavior"` // drop_oldest | drop_newest
}

// PipelineConfig configures batching and processing.
type PipelineConfig struct {
	BatchSize        int           `mapstructure:"batch_size"`
	FlushInterval    time.Duration `mapstructure:"flush_interval"`
	MaxMemoryItems   int           `mapstructure:"max_memory_items"`
	ExportTimeout    time.Duration `mapstructure:"export_timeout"`
	MaxBackoff       time.Duration `mapstructure:"max_backoff"`
	ExcludeMetrics   []string      `mapstructure:"exclude_metrics"`
	IncludeMetrics   []string      `mapstructure:"include_metrics"`
	RedactPatterns   []string      `mapstructure:"redact_patterns"`
	RedactPII        []string      `mapstructure:"redact_pii"` // email, credit_card, jwt, ipv4, phone, iban, all
	MaxAttrValueLen  int           `mapstructure:"max_attribute_value_length"`
	MaxPointsPerName int           `mapstructure:"max_points_per_metric"`
	Compression      string        `mapstructure:"compression"`
}

// HeartbeatConfig configures heartbeats and inventory publishing.
type HeartbeatConfig struct {
	Interval              time.Duration `mapstructure:"interval"`
	InventoryInterval     time.Duration `mapstructure:"inventory_interval"`
	FullInventoryInterval time.Duration `mapstructure:"full_inventory_interval"`
}

// DiscoveryConfig configures discovery modules.
type DiscoveryConfig struct {
	Host       ModuleConfig `mapstructure:"host"`
	Filesystem ModuleConfig `mapstructure:"filesystem"`
	Network    ModuleConfig `mapstructure:"network"`
	Process    ModuleConfig `mapstructure:"process"`
	Service    ModuleConfig `mapstructure:"service"`
	Port       ModuleConfig `mapstructure:"port"`
	Runtime    ModuleConfig `mapstructure:"runtime"`
	Docker     ModuleConfig `mapstructure:"docker"`
	Containerd ModuleConfig `mapstructure:"containerd"`
	Kubernetes ModuleConfig `mapstructure:"kubernetes"`
	AppService ModuleConfig `mapstructure:"app_service"`
}

// ModuleConfig is the common enable / interval configuration.
type ModuleConfig struct {
	Enabled  Toggle        `mapstructure:"enabled"`
	Interval time.Duration `mapstructure:"interval"`
}

// CollectorsConfig configures metric and log collectors.
type CollectorsConfig struct {
	Host       ModuleConfig     `mapstructure:"host"`
	Disk       ModuleConfig     `mapstructure:"disk"`
	Network    ModuleConfig     `mapstructure:"network"`
	Process    ProcessConfig    `mapstructure:"process"`
	Service    ModuleConfig     `mapstructure:"service"`
	Self       ModuleConfig     `mapstructure:"self"`
	Docker     DockerConfig     `mapstructure:"docker"`
	Containerd ContainerdConfig `mapstructure:"containerd"`
	Kubernetes KubernetesConfig `mapstructure:"kubernetes"`
	Journald   JournaldConfig   `mapstructure:"journald"`
	LogFiles   []LogFileConfig  `mapstructure:"log_files"`
	Security   SecurityConfig   `mapstructure:"security"`
}

// SecurityConfig configures the security posture collector (Linux).
type SecurityConfig struct {
	Enabled           Toggle        `mapstructure:"enabled"`
	Interval          time.Duration `mapstructure:"interval"`
	FailedLoginWindow time.Duration `mapstructure:"failed_login_window"`
	BruteForceLimit   int           `mapstructure:"brute_force_limit"`
	// Trivy scans the images of running containers when Trivy is installed
	// (auto) or always (true); false disables it.
	Trivy           Toggle        `mapstructure:"trivy"`
	TrivyPath       string        `mapstructure:"trivy_path"`
	MaxImagesPerRun int           `mapstructure:"max_images_per_run"`
	ScanInterval    time.Duration `mapstructure:"scan_interval"`
}

// ProcessConfig configures process monitoring with cardinality controls.
type ProcessConfig struct {
	Enabled  Toggle        `mapstructure:"enabled"`
	Interval time.Duration `mapstructure:"interval"`
	TopN     int           `mapstructure:"top_n"`
	Include  []string      `mapstructure:"include"` // process name regexes always reported
	Exclude  []string      `mapstructure:"exclude"`
}

// DockerConfig configures Docker observability.
type DockerConfig struct {
	Enabled           Toggle        `mapstructure:"enabled"`
	Endpoint          string        `mapstructure:"endpoint"`
	Interval          time.Duration `mapstructure:"interval"`
	MaxConcurrency    int           `mapstructure:"max_concurrency"`
	Logs              Toggle        `mapstructure:"logs"`
	MaxLogContainers  int           `mapstructure:"max_log_containers"`
	LogTailOnStart    int           `mapstructure:"log_tail_on_start"`
	MetricLabels      []string      `mapstructure:"metric_labels"` // container labels promoted to metric resource attributes
	ExcludeContainers []string      `mapstructure:"exclude_containers"`
}

// ContainerdConfig configures containerd discovery.
type ContainerdConfig struct {
	Enabled Toggle `mapstructure:"enabled"`
	Socket  string `mapstructure:"socket"`
}

// KubernetesConfig configures Kubernetes observability.
type KubernetesConfig struct {
	Enabled           Toggle        `mapstructure:"enabled"`
	Kubeconfig        string        `mapstructure:"kubeconfig"`
	ClusterName       string        `mapstructure:"cluster_name"`
	NodeName          string        `mapstructure:"node_name"`
	KubeletURL        string        `mapstructure:"kubelet_url"`
	KubeletInsecure   bool          `mapstructure:"kubelet_insecure_skip_verify"`
	TokenFile         string        `mapstructure:"token_file"`
	Interval          time.Duration `mapstructure:"interval"`
	ReconcileInterval time.Duration `mapstructure:"reconcile_interval"`
	Logs              Toggle        `mapstructure:"logs"`
	PodLogPath        string        `mapstructure:"pod_log_path"`
	Events            bool          `mapstructure:"events"`
	MetricLabels      []string      `mapstructure:"metric_labels"`
}

// JournaldConfig configures journald log collection.
type JournaldConfig struct {
	Enabled Toggle   `mapstructure:"enabled"`
	Units   []string `mapstructure:"units"`
}

// LogFileConfig tails arbitrary log files.
type LogFileConfig struct {
	Path    string            `mapstructure:"path"` // glob
	Service string            `mapstructure:"service"`
	Attrs   map[string]string `mapstructure:"attributes"`
}

// IntegrationsConfig configures Phase 8 integrations.
type IntegrationsConfig struct {
	AutoDetect bool               `mapstructure:"auto_detect"`
	Interval   time.Duration      `mapstructure:"interval"`
	Prometheus []PrometheusTarget `mapstructure:"prometheus"`
	Nginx      []EndpointTarget   `mapstructure:"nginx"`
	Redis      []RedisTarget      `mapstructure:"redis"`
	Postgres   []PrometheusTarget `mapstructure:"postgres"`
	MySQL      []PrometheusTarget `mapstructure:"mysql"`
	RabbitMQ   []PrometheusTarget `mapstructure:"rabbitmq"`
	MinIO      []PrometheusTarget `mapstructure:"minio"`
	Probes     ProbesConfig       `mapstructure:"probes"`
}

// PrometheusTarget scrapes a Prometheus exposition endpoint (native or exporter).
type PrometheusTarget struct {
	Name        string            `mapstructure:"name"`
	URL         string            `mapstructure:"url"`
	Interval    time.Duration     `mapstructure:"interval"`
	BearerEnv   string            `mapstructure:"bearer_token_env"`
	Labels      map[string]string `mapstructure:"labels"`
	MetricAllow []string          `mapstructure:"metric_allow"` // regexes; empty = all
	MaxSeries   int               `mapstructure:"max_series"`
}

// EndpointTarget is a simple URL target.
type EndpointTarget struct {
	Name string `mapstructure:"name"`
	URL  string `mapstructure:"url"`
}

// RedisTarget configures a native Redis INFO integration.
type RedisTarget struct {
	Name        string `mapstructure:"name"`
	Address     string `mapstructure:"address"`
	PasswordEnv string `mapstructure:"password_env"`
	TLS         bool   `mapstructure:"tls"`
}

// ProbesConfig configures active probes.
type ProbesConfig struct {
	HTTP []HTTPProbe `mapstructure:"http"`
	TCP  []TCPProbe  `mapstructure:"tcp"`
	TLS  []TLSProbe  `mapstructure:"tls"`
	DNS  []DNSProbe  `mapstructure:"dns"`
}

// HTTPProbe checks an HTTP endpoint.
type HTTPProbe struct {
	Name           string        `mapstructure:"name"`
	URL            string        `mapstructure:"url"`
	Method         string        `mapstructure:"method"`
	ExpectStatus   []int         `mapstructure:"expect_status"`
	ExpectContains string        `mapstructure:"expect_contains"`
	Timeout        time.Duration `mapstructure:"timeout"`
	Interval       time.Duration `mapstructure:"interval"`
	InsecureTLS    bool          `mapstructure:"insecure_skip_verify"`
}

// TCPProbe checks TCP connectivity.
type TCPProbe struct {
	Name     string        `mapstructure:"name"`
	Address  string        `mapstructure:"address"`
	Timeout  time.Duration `mapstructure:"timeout"`
	Interval time.Duration `mapstructure:"interval"`
}

// TLSProbe checks certificate validity and expiry.
type TLSProbe struct {
	Name       string        `mapstructure:"name"`
	Address    string        `mapstructure:"address"` // host:port
	ServerName string        `mapstructure:"server_name"`
	Timeout    time.Duration `mapstructure:"timeout"`
	Interval   time.Duration `mapstructure:"interval"`
}

// DNSProbe checks name resolution.
type DNSProbe struct {
	Name     string        `mapstructure:"name"`
	Host     string        `mapstructure:"host"`
	Server   string        `mapstructure:"server"` // optional resolver host:port
	Type     string        `mapstructure:"type"`   // A, AAAA, CNAME, MX, TXT
	Timeout  time.Duration `mapstructure:"timeout"`
	Interval time.Duration `mapstructure:"interval"`
}

// UpgradeConfig configures opt-in auto-upgrade (AGENTS.md Phase 9).
type UpgradeConfig struct {
	Enabled       bool          `mapstructure:"enabled"`
	CheckInterval time.Duration `mapstructure:"check_interval"`
}

// ActionsConfig gates remote write actions triggered from the platform
// (firewall rules, Kubernetes evict / apply / restart). Disabled by default:
// the agent only answers read-only tasks unless explicitly enabled here, and
// the required OS privileges / RBAC must be granted separately (capability
// profile "firewall-admin", deployments/kubernetes/agent/rbac-actions.yaml).
type ActionsConfig struct {
	Enabled bool     `mapstructure:"enabled"`
	Allow   []string `mapstructure:"allow"` // action groups: firewall, kubernetes
}

// Allows reports whether an action group may run.
func (a ActionsConfig) Allows(group string) bool {
	if !a.Enabled {
		return false
	}
	for _, g := range a.Allow {
		if g == group || g == "*" {
			return true
		}
	}
	return false
}

// Validate checks the configuration for obvious mistakes.
func (c *Config) Validate() error {
	switch c.Agent.Mode {
	case contract.AgentModeHost, contract.AgentModeNode, contract.AgentModeCluster:
	default:
		return fmt.Errorf("agent.mode must be host, node or cluster (got %q)", c.Agent.Mode)
	}
	if c.Agent.DataDir == "" {
		return fmt.Errorf("agent.data_dir is required")
	}
	for _, g := range c.Actions.Allow {
		switch g {
		case contract.ActionGroupFirewall, contract.ActionGroupKubernetes, contract.ActionGroupKubernetesSecrets, "*":
		default:
			return fmt.Errorf("actions.allow: unknown action group %q (firewall, kubernetes, kubernetes-secrets)", g)
		}
	}
	if c.Buffer.MaxBytes < 1<<20 {
		return fmt.Errorf("buffer.max_bytes must be at least 1MiB")
	}
	if c.Pipeline.BatchSize <= 0 || c.Pipeline.MaxMemoryItems <= 0 {
		return fmt.Errorf("pipeline.batch_size and pipeline.max_memory_items must be positive")
	}
	if c.Pipeline.MaxMemoryItems < c.Pipeline.BatchSize {
		return fmt.Errorf("pipeline.max_memory_items must be >= pipeline.batch_size")
	}
	return nil
}
