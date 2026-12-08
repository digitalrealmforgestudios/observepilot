// Package alert models alert rules, alert instances, incident history,
// silences and notification routing.
package alert

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Alert states.
const (
	StatePending  = "pending"
	StateFiring   = "firing"
	StateResolved = "resolved"
)

// Severities ordered by importance.
var severityRank = map[string]int{"info": 1, "warning": 2, "critical": 3}

// Rule sources: what the expression is evaluated against.
const (
	SourceMetrics = "metrics" // MetricsQL on VictoriaMetrics (default)
	SourceLogs    = "logs"    // LogQL metric query on Loki (log-based alerts)
)

// Rule is a threshold rule evaluated against a MetricsQL expression or, for
// log-based alerts, a LogQL metric query.
type Rule struct {
	ID          string
	Source      string
	ProjectID   string
	OrgID       string
	Name        string
	Description string
	Expr        string
	Operator    string
	Threshold   float64
	For         time.Duration
	Severity    string
	Labels      map[string]string
	Enabled     bool
	CreatedBy   string
	CreatedAt   time.Time
}

// Validate checks the rule.
func (r Rule) Validate() error {
	switch {
	case strings.TrimSpace(r.Name) == "":
		return fmt.Errorf("%w: rule name required", domain.ErrInvalid)
	case strings.TrimSpace(r.Expr) == "":
		return fmt.Errorf("%w: rule expression required", domain.ErrInvalid)
	case !validOp(r.Operator):
		return fmt.Errorf("%w: operator must be one of > >= < <= == !=", domain.ErrInvalid)
	case severityRank[r.Severity] == 0:
		return fmt.Errorf("%w: severity must be info, warning or critical", domain.ErrInvalid)
	case r.For < 0:
		return fmt.Errorf("%w: for must be >= 0", domain.ErrInvalid)
	case r.Source != "" && r.Source != SourceMetrics && r.Source != SourceLogs:
		return fmt.Errorf("%w: source must be metrics or logs", domain.ErrInvalid)
	}
	return nil
}

func validOp(op string) bool {
	switch op {
	case ">", ">=", "<", "<=", "==", "!=":
		return true
	}
	return false
}

// Breached evaluates the threshold condition.
func (r Rule) Breached(v float64) bool {
	switch r.Operator {
	case ">":
		return v > r.Threshold
	case ">=":
		return v >= r.Threshold
	case "<":
		return v < r.Threshold
	case "<=":
		return v <= r.Threshold
	case "==":
		return v == r.Threshold
	case "!=":
		return v != r.Threshold
	}
	return false
}

// Alert is an active or resolved alert instance (one per rule + label set).
type Alert struct {
	ID          string
	RuleID      string
	RuleName    string
	ProjectID   string
	OrgID       string
	Fingerprint string
	State       string
	Severity    string
	Labels      map[string]string
	Value       float64
	ActiveSince time.Time // first time the condition was observed
	StartsAt    time.Time // time the alert started firing
	EndsAt      *time.Time
	LastEval    time.Time
	Notified    bool
}

// Event is an entry in the incident history.
type Event struct {
	ID        string
	AlertID   string
	RuleName  string
	ProjectID string
	OrgID     string
	Severity  string
	State     string
	Labels    map[string]string
	Value     float64
	CreatedAt time.Time
}

// Silence suppresses notifications for matching alerts.
type Silence struct {
	ID        string
	ProjectID string
	OrgID     string
	Matchers  map[string]string
	Comment   string
	CreatedBy string
	StartsAt  time.Time
	EndsAt    time.Time
}

// Active reports whether the silence is in effect.
func (s Silence) Active(now time.Time) bool { return !now.Before(s.StartsAt) && now.Before(s.EndsAt) }

// Matches reports whether all matchers match the labels. The special key
// "alertname" matches the rule name.
func (s Silence) Matches(labels map[string]string) bool {
	for k, v := range s.Matchers {
		if labels[k] != v {
			return false
		}
	}
	return len(s.Matchers) > 0
}

// Channel is a notification destination with routing criteria.
type Channel struct {
	ID          string
	ProjectID   string
	OrgID       string
	Name        string
	Type        string // webhook, slack
	URL         string
	MinSeverity string
	Matchers    map[string]string
	Enabled     bool
}

// Accepts implements alert routing by severity and label matchers.
func (c Channel) Accepts(severity string, labels map[string]string) bool {
	if !c.Enabled {
		return false
	}
	if c.MinSeverity != "" && severityRank[severity] < severityRank[c.MinSeverity] {
		return false
	}
	for k, v := range c.Matchers {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// Fingerprint returns a stable identifier for a rule + label set.
func Fingerprint(ruleID string, labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	h.Write([]byte(ruleID))
	for _, k := range keys {
		h.Write([]byte{0})
		h.Write([]byte(k + "=" + labels[k]))
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}
