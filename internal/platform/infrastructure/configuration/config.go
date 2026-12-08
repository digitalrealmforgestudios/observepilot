// Package configuration loads the Platform API configuration.
package configuration

import (
	"fmt"
	"os"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/configutil"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/logger"
)

// Config is the platform configuration.
type Config struct {
	Log       logger.Config   `mapstructure:"log"`
	HTTP      HTTPConfig      `mapstructure:"http"`
	Ingest    IngestConfig    `mapstructure:"ingest"`
	GRPC      GRPCConfig      `mapstructure:"grpc"`
	Storage   StorageConfig   `mapstructure:"storage"`
	Redis     RedisConfig     `mapstructure:"redis"`
	Auth      AuthConfig      `mapstructure:"auth"`
	Telemetry TelemetryConfig `mapstructure:"telemetry"`
	Bootstrap BootstrapConfig `mapstructure:"bootstrap"`
	Alerting  AlertingConfig  `mapstructure:"alerting"`
	Retention RetentionConfig `mapstructure:"retention"`
	Tracing   TracingConfig   `mapstructure:"tracing"`
	Terminal  TerminalConfig  `mapstructure:"terminal"`
	Assistant AssistantConfig `mapstructure:"assistant"`
}

// AssistantConfig configures the AI assistant on any OpenAI-compatible
// Chat Completions API (OpenAI, Azure OpenAI, OpenRouter, LiteLLM and other
// AI routers, vLLM, Ollama, …). It is enabled when host and model are set.
// Tool results (metrics, logs, traces of the caller's scope) are sent to the
// configured provider. The OPENAPI_HOST, OPENAPI_MODEL and OPENAPI_APIKEY
// environment variables are accepted as well.
type AssistantConfig struct {
	Host          string            `mapstructure:"host"`    // e.g. https://api.openai.com/v1
	Model         string            `mapstructure:"model"`   // provider / router model name
	APIKey        string            `mapstructure:"api_key"` // optional for local servers
	MaxIterations int               `mapstructure:"max_iterations"`
	Timeout       time.Duration     `mapstructure:"timeout"`
	Headers       map[string]string `mapstructure:"headers"` // extra headers, e.g. OpenRouter HTTP-Referer
}

// Enabled reports whether the assistant is configured.
func (a AssistantConfig) Enabled() bool { return a.Host != "" && a.Model != "" }

// HTTPConfig is the control-plane REST listener.
type HTTPConfig struct {
	Listen      string        `mapstructure:"listen"`
	PublicURL   string        `mapstructure:"public_url"`
	CORSOrigins []string      `mapstructure:"cors_origins"`
	TLSCert     string        `mapstructure:"tls_cert"`
	TLSKey      string        `mapstructure:"tls_key"`
	Timeout     time.Duration `mapstructure:"timeout"`
	StaticDir   string        `mapstructure:"static_dir"` // serves install-agent.sh etc.
}

// IngestConfig is the data-plane OTLP listener (logically separate from the control plane).
type IngestConfig struct {
	Listen       string `mapstructure:"listen"`
	PublicURL    string `mapstructure:"public_url"`
	CollectorURL string `mapstructure:"collector_url"` // OTLP/HTTP of the OTel Collector
	MaxBytes     int    `mapstructure:"max_bytes"`
	// GRPCListen is the OTLP/gRPC receiver for applications using an
	// ingestion key (and agents); empty disables it.
	GRPCListen string `mapstructure:"grpc_listen"`
	// GRPCPublicAddress is shown to users configuring OTLP/gRPC exporters.
	GRPCPublicAddress string `mapstructure:"grpc_public_address"`
	// CORSOrigins allows browser instrumentation to post OTLP/HTTP.
	CORSOrigins []string `mapstructure:"cors_origins"`
}

// GRPCConfig is the agent control stream listener.
type GRPCConfig struct {
	Listen        string `mapstructure:"listen"`
	PublicAddress string `mapstructure:"public_address"`
	TLSCert       string `mapstructure:"tls_cert"`
	TLSKey        string `mapstructure:"tls_key"`
}

// StorageConfig selects the metadata store.
type StorageConfig struct {
	Driver      string `mapstructure:"driver"` // postgres | memory
	PostgresDSN string `mapstructure:"postgres_dsn"`
	MaxConns    int    `mapstructure:"max_conns"`
}

// RedisConfig configures Redis (optional; required for multi-replica HA).
type RedisConfig struct {
	URL string `mapstructure:"url"`
}

// AuthConfig configures human authentication.
type AuthConfig struct {
	Mode      string   `mapstructure:"mode"` // oidc | dev
	Issuer    string   `mapstructure:"issuer"`
	Discovery string   `mapstructure:"discovery_url"` // internal URL of the issuer (containers)
	Audiences []string `mapstructure:"audiences"`
	DevToken  string   `mapstructure:"dev_token"`
	CLIClient string   `mapstructure:"cli_client_id"`
	WebClient string   `mapstructure:"web_client_id"`
}

// TelemetryConfig configures telemetry stores.
type TelemetryConfig struct {
	VictoriaMetricsURL string `mapstructure:"victoriametrics_url"`
	LokiURL            string `mapstructure:"loki_url"`
	TempoURL           string `mapstructure:"tempo_url"`
}

// BootstrapConfig creates a default tenant on first start.
type BootstrapConfig struct {
	Organization   string `mapstructure:"organization"`
	Project        string `mapstructure:"project"`
	AutoJoin       bool   `mapstructure:"auto_join"`
	FirstUserOwner bool   `mapstructure:"first_user_owner"`
	DefaultRules   bool   `mapstructure:"default_rules"`
}

// AlertingConfig configures the evaluator.
type AlertingConfig struct {
	EvaluationInterval time.Duration `mapstructure:"evaluation_interval"`
}

// RetentionConfig configures metadata retention (telemetry retention is
// configured on VictoriaMetrics / Loki themselves).
type RetentionConfig struct {
	RemovedResourcesDays int `mapstructure:"removed_resources_days"`
	AuditDays            int `mapstructure:"audit_days"`
}

// TerminalConfig configures the web SSH terminal. It is disabled until an
// encryption key (for the stored SSH credentials) is set.
type TerminalConfig struct {
	// EncryptionKey is 32 random bytes, base64 or hex (openssl rand -base64 32).
	EncryptionKey string `mapstructure:"encryption_key"`
	// WebSocketURL is the browser-reachable base URL of this API for the
	// terminal WebSocket; defaults to http.public_url.
	WebSocketURL string `mapstructure:"websocket_url"`
	// Record stores the output of every session (asciicast v2) in RecordingsDir.
	Record            bool          `mapstructure:"record"`
	RecordingsDir     string        `mapstructure:"recordings_dir"`
	MaxRecordingBytes int64         `mapstructure:"max_recording_bytes"`
	RetentionDays     int           `mapstructure:"retention_days"`
	IdleTimeout       time.Duration `mapstructure:"idle_timeout"`
	MaxDuration       time.Duration `mapstructure:"max_duration"`
	DialTimeout       time.Duration `mapstructure:"dial_timeout"`
}

// TracingConfig configures the platform's own OpenTelemetry traces.
type TracingConfig struct {
	OTLPEndpoint string  `mapstructure:"otlp_endpoint"`
	SampleRatio  float64 `mapstructure:"sample_ratio"`
}

// Defaults returns default values.
func Defaults() map[string]any {
	return map[string]any{
		"log.level": "info", "log.format": "json",
		"http.listen": ":8080", "http.public_url": "http://localhost:8080", "http.cors_origins": []string{"http://localhost:3000"},
		"http.tls_cert": "", "http.tls_key": "", "http.timeout": "60s", "http.static_dir": "",
		"ingest.listen": ":4319", "ingest.public_url": "http://localhost:4319", "ingest.collector_url": "", "ingest.max_bytes": 16 << 20,
		"ingest.grpc_listen": ":4317", "ingest.grpc_public_address": "localhost:4317", "ingest.cors_origins": []string{},
		"grpc.listen": ":9090", "grpc.public_address": "localhost:9090", "grpc.tls_cert": "", "grpc.tls_key": "",
		"storage.driver": "postgres", "storage.postgres_dsn": "postgres://observepilot:observepilot@localhost:5432/observepilot?sslmode=disable", "storage.max_conns": 20,
		"redis.url": "",
		"auth.mode": "oidc", "auth.issuer": "http://localhost:8081/realms/observepilot", "auth.audiences": []string{"observepilot-dashboard", "observepilot-cli"}, "auth.discovery_url": "",
		"auth.dev_token": "", "auth.cli_client_id": "observepilot-cli", "auth.web_client_id": "observepilot-dashboard",
		"telemetry.victoriametrics_url": "http://localhost:8428", "telemetry.loki_url": "http://localhost:3100", "telemetry.tempo_url": "",
		"bootstrap.organization": "default", "bootstrap.project": "default", "bootstrap.auto_join": true, "bootstrap.first_user_owner": true, "bootstrap.default_rules": true,
		"alerting.evaluation_interval":     "30s",
		"retention.removed_resources_days": 30, "retention.audit_days": 365,
		"tracing.otlp_endpoint": "", "tracing.sample_ratio": 0.1,
		"terminal.encryption_key": "", "terminal.websocket_url": "", "terminal.record": true, "terminal.recordings_dir": "./data/terminal-recordings",
		"terminal.max_recording_bytes": 256 << 20, "terminal.retention_days": 90, "terminal.idle_timeout": "1h", "terminal.max_duration": "12h",
		"terminal.dial_timeout": "15s",
		"assistant.host":        "", "assistant.model": "", "assistant.api_key": "", "assistant.max_iterations": 12, "assistant.timeout": "5m",
	}
}

// Load loads the configuration (env prefix OBSERVEPILOT_API_).
func Load(file string) (*Config, error) {
	var c Config
	if _, err := configutil.Load(file, "OBSERVEPILOT_API", Defaults(), &c); err != nil {
		return nil, err
	}
	// Generic OpenAI-compatible settings also come from OPENAPI_* variables.
	for _, kv := range []struct {
		env string
		dst *string
	}{{"OPENAPI_HOST", &c.Assistant.Host}, {"OPENAPI_MODEL", &c.Assistant.Model}, {"OPENAPI_APIKEY", &c.Assistant.APIKey}} {
		if *kv.dst == "" {
			*kv.dst = os.Getenv(kv.env)
		}
	}
	switch c.Storage.Driver {
	case "postgres", "memory":
	default:
		return nil, fmt.Errorf("storage.driver must be postgres or memory")
	}
	switch c.Auth.Mode {
	case "oidc":
	case "dev":
		if len(c.Auth.DevToken) < 16 {
			return nil, fmt.Errorf("auth.dev_token must be at least 16 characters in dev mode")
		}
	default:
		return nil, fmt.Errorf("auth.mode must be oidc or dev")
	}
	return &c, nil
}
