package configuration

import "runtime"

// DefaultDataDir returns the OS-specific default data directory.
func DefaultDataDir() string {
	switch runtime.GOOS {
	case "windows":
		return `C:\ProgramData\ObservePilot`
	case "darwin":
		return "/Library/Application Support/ObservePilot"
	default:
		return "/var/lib/observepilot"
	}
}

// Defaults returns the default configuration as a flat Viper key map. Every
// key that may be overridden through environment variables must appear here.
// Intervals follow AGENTS.md §20.1.
func Defaults() map[string]any {
	return map[string]any{
		"agent.mode":        "host",
		"agent.data_dir":    DefaultDataDir(),
		"agent.host_id":     "",
		"agent.hostname":    "",
		"agent.environment": "production",
		"agent.region":      "",
		"agent.host_root":   "",

		"platform.url":                      "http://localhost:8080",
		"platform.ingest_url":               "",
		"platform.control_grpc_address":     "",
		"platform.enrollment_token":         "",
		"platform.enrollment_token_file":    "",
		"platform.timeout":                  "15s",
		"platform.tls.ca_file":              "",
		"platform.tls.insecure_skip_verify": false,
		"platform.tls.grpc_insecure":        false,

		"log.level":  "info",
		"log.format": "json",

		"health.enabled": true,
		"health.listen":  "127.0.0.1:8790",

		"buffer.max_bytes":     int64(256 << 20),
		"buffer.max_age":       "72h",
		"buffer.full_behavior": "drop_oldest",

		"pipeline.batch_size":                 500,
		"pipeline.flush_interval":             "10s",
		"pipeline.max_memory_items":           20000,
		"pipeline.export_timeout":             "30s",
		"pipeline.max_backoff":                "5m",
		"pipeline.exclude_metrics":            []string{},
		"pipeline.include_metrics":            []string{},
		"pipeline.redact_patterns":            []string{},
		"pipeline.redact_pii":                 []string{},
		"pipeline.max_attribute_value_length": 1024,
		"pipeline.max_points_per_metric":      2000,
		"pipeline.compression":                "gzip",

		"heartbeat.interval":                "30s",
		"heartbeat.inventory_interval":      "15s",
		"heartbeat.full_inventory_interval": "10m",

		"discovery.host.enabled":         "true",
		"discovery.host.interval":        "5m",
		"discovery.filesystem.enabled":   "true",
		"discovery.filesystem.interval":  "5m",
		"discovery.network.enabled":      "true",
		"discovery.network.interval":     "5m",
		"discovery.process.enabled":      "true",
		"discovery.process.interval":     "30s",
		"discovery.service.enabled":      "auto",
		"discovery.service.interval":     "60s",
		"discovery.port.enabled":         "true",
		"discovery.port.interval":        "30s",
		"discovery.runtime.enabled":      "true",
		"discovery.runtime.interval":     "2m",
		"discovery.docker.enabled":       "auto",
		"discovery.docker.interval":      "30s",
		"discovery.containerd.enabled":   "auto",
		"discovery.containerd.interval":  "60s",
		"discovery.kubernetes.enabled":   "auto",
		"discovery.kubernetes.interval":  "60s",
		"discovery.app_service.enabled":  "true",
		"discovery.app_service.interval": "60s",

		"collectors.host.enabled":     "true",
		"collectors.host.interval":    "15s",
		"collectors.disk.enabled":     "true",
		"collectors.disk.interval":    "30s",
		"collectors.network.enabled":  "true",
		"collectors.network.interval": "15s",
		"collectors.process.enabled":  "true",
		"collectors.process.interval": "30s",
		"collectors.process.top_n":    20,
		"collectors.process.include":  []string{},
		"collectors.process.exclude":  []string{},
		"collectors.service.enabled":  "auto",
		"collectors.service.interval": "60s",
		"collectors.self.enabled":     "true",
		"collectors.self.interval":    "30s",

		"collectors.docker.enabled":            "auto",
		"collectors.docker.endpoint":           "",
		"collectors.docker.interval":           "15s",
		"collectors.docker.max_concurrency":    8,
		"collectors.docker.logs":               "auto",
		"collectors.docker.max_log_containers": 200,
		"collectors.docker.log_tail_on_start":  100,
		"collectors.docker.metric_labels":      []string{"com.docker.compose.project", "com.docker.compose.service"},
		"collectors.docker.exclude_containers": []string{},

		"collectors.containerd.enabled": "auto",
		"collectors.containerd.socket":  "/run/containerd/containerd.sock",

		"collectors.kubernetes.enabled":                      "auto",
		"collectors.kubernetes.kubeconfig":                   "",
		"collectors.kubernetes.cluster_name":                 "",
		"collectors.kubernetes.node_name":                    "",
		"collectors.kubernetes.kubelet_url":                  "",
		"collectors.kubernetes.kubelet_insecure_skip_verify": true,
		"collectors.kubernetes.token_file":                   "/var/run/secrets/kubernetes.io/serviceaccount/token",
		"collectors.kubernetes.interval":                     "15s",
		"collectors.kubernetes.reconcile_interval":           "60s",
		"collectors.kubernetes.logs":                         "auto",
		"collectors.kubernetes.pod_log_path":                 "/var/log/pods",
		"collectors.kubernetes.events":                       true,
		"collectors.kubernetes.metric_labels":                []string{"app.kubernetes.io/name"},

		"collectors.journald.enabled": "false",
		"collectors.journald.units":   []string{},

		"integrations.auto_detect": true,
		"integrations.interval":    "30s",

		"collectors.security.enabled":             "auto",
		"collectors.security.interval":            "1h",
		"collectors.security.failed_login_window": "24h",
		"collectors.security.brute_force_limit":   100,
		"collectors.security.trivy":               "auto",
		"collectors.security.trivy_path":          "",
		"collectors.security.max_images_per_run":  10,
		"collectors.security.scan_interval":       "24h",

		"receivers.otlp.enabled":           true,
		"receivers.otlp.grpc_listen":       "127.0.0.1:4317",
		"receivers.otlp.http_listen":       "127.0.0.1:4318",
		"receivers.otlp.auth_token":        "",
		"receivers.otlp.max_request_bytes": 16 << 20,
		"receivers.otlp.cors_origins":      []string{},

		"upgrade.enabled":        false,
		"upgrade.check_interval": "1h",

		"actions.enabled": false,
		"actions.allow":   []string{},
	}
}
