package contract

import (
	"encoding/json"
	"time"
)

// Dashboard is a custom dashboard. Definition is the dashboard document:
//
//	{
//	  "time": {"from": "1h"},                // optional default range
//	  "refresh": "30s",
//	  "variables": [{"name": "host", "type": "query", "query": "label_values(system_cpu_busy, host_name)", "multi": true, "include_all": true}],
//	  "panels": [{
//	    "id": "p1", "title": "CPU", "type": "timeseries",   // timeseries, stat, gauge, bar, table, pie, logs, traces, text
//	    "grid": {"w": 12, "h": 8},                          // 24-column grid, rows of 30 px
//	    "unit": "percent",
//	    "targets": [{"kind": "metrics", "query": "avg by (host_name) (system_cpu_busy{host_name=~\"$host\"})", "legend": "{{host_name}}"}]
//	  }]
//	}
type Dashboard struct {
	ID          string          `json:"id"`
	UID         string          `json:"uid"`
	ProjectID   string          `json:"project_id,omitempty"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Definition  json.RawMessage `json:"definition"`
	Version     int             `json:"version"`
	CreatedBy   string          `json:"created_by,omitempty"`
	UpdatedBy   string          `json:"updated_by,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// DashboardDocument is the portable dashboard-as-code format (JSON or YAML)
// used by export, import and `observe dashboards apply`.
type DashboardDocument struct {
	APIVersion  string          `json:"apiVersion" yaml:"apiVersion"` // observepilot.io/v1
	Kind        string          `json:"kind" yaml:"kind"`             // Dashboard
	UID         string          `json:"uid" yaml:"uid"`
	Title       string          `json:"title" yaml:"title"`
	Description string          `json:"description,omitempty" yaml:"description,omitempty"`
	Tags        []string        `json:"tags,omitempty" yaml:"tags,omitempty"`
	Project     string          `json:"project,omitempty" yaml:"project,omitempty"`
	Definition  json.RawMessage `json:"definition" yaml:"-"`
}

// GrafanaImportRequest imports a Grafana dashboard JSON model.
type GrafanaImportRequest struct {
	ProjectID string          `json:"project_id,omitempty"`
	Dashboard json.RawMessage `json:"dashboard"`
	// Overwrite replaces an existing dashboard with the same UID.
	Overwrite bool `json:"overwrite,omitempty"`
}

// ImportReport describes what an import converted and what it skipped.
type ImportReport struct {
	Dashboard Dashboard `json:"dashboard"`
	Panels    int       `json:"panels"`
	Warnings  []string  `json:"warnings,omitempty"`
}

// SavedQuery is a named, reusable query.
type SavedQuery struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"project_id,omitempty"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Kind        string          `json:"kind"` // metrics, logs, traces
	Query       string          `json:"query"`
	Options     json.RawMessage `json:"options,omitempty"`
	CreatedBy   string          `json:"created_by,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}
