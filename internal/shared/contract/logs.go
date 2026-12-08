package contract

import "time"

// LogPattern is a cluster of similar log lines (log pattern analysis).
type LogPattern struct {
	Pattern   string         `json:"pattern"` // template with <*>, <NUM>, <IP>, <UUID>… placeholders
	Count     int            `json:"count"`
	Share     float64        `json:"share"` // of the sampled lines
	FirstSeen time.Time      `json:"first_seen"`
	LastSeen  time.Time      `json:"last_seen"`
	Sample    string         `json:"sample"`
	Levels    map[string]int `json:"levels,omitempty"`
	Services  []string       `json:"services,omitempty"`
	// Buckets are line counts over the time range (sparkline).
	Buckets []int `json:"buckets"`
}

// LogPatternResult is the result of a pattern analysis.
type LogPatternResult struct {
	Query    string       `json:"query"`
	Sampled  int          `json:"sampled"`
	Start    time.Time    `json:"start"`
	End      time.Time    `json:"end"`
	Patterns []LogPattern `json:"patterns"`
}

// LogMetricRequest evaluates a LogQL metric query (metrics derived from logs).
type LogMetricRequest struct {
	Query string    `json:"query"` // e.g. sum by (service_name) (count_over_time({log_source="docker"} |= "error" [5m]))
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Step  string    `json:"step,omitempty"`
}
