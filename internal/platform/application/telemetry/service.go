// Package telemetry orchestrates tenant-scoped metric and log queries. The
// CLI and dashboard never talk to VictoriaMetrics or Loki directly
// (AGENTS.md §2.2, §13.1).
package telemetry

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Service queries telemetry stores.
type Service struct {
	metrics port.MetricsStore
	logs    port.LogStore
	now     port.Clock
}

// NewService creates the service.
func NewService(m port.MetricsStore, l port.LogStore, now port.Clock) *Service {
	return &Service{metrics: m, logs: l, now: now}
}

// MaxRange bounds query ranges to protect storage.
const MaxRange = 31 * 24 * time.Hour

// QueryMetrics runs a range query in the caller's tenant scope.
func (s *Service) QueryMetrics(ctx context.Context, scope port.Scope, req contract.MetricQueryRequest) (contract.MetricQueryResult, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return contract.MetricQueryResult{}, err
	}
	if strings.TrimSpace(req.Query) == "" {
		return contract.MetricQueryResult{}, fmt.Errorf("%w: query is required", domain.ErrInvalid)
	}
	end := req.End
	if end.IsZero() {
		end = s.now()
	}
	start := req.Start
	if start.IsZero() {
		start = end.Add(-time.Hour)
	}
	if end.Sub(start) > MaxRange || !end.After(start) {
		return contract.MetricQueryResult{}, fmt.Errorf("%w: invalid time range", domain.ErrInvalid)
	}
	step := autoStep(start, end)
	if req.Step != "" {
		d, err := time.ParseDuration(req.Step)
		if err != nil || d <= 0 {
			return contract.MetricQueryResult{}, fmt.Errorf("%w: invalid step", domain.ErrInvalid)
		}
		step = d
	}
	series, err := s.metrics.QueryRange(ctx, scope, req.Query, start, end, step)
	if err != nil {
		return contract.MetricQueryResult{}, err
	}
	return contract.MetricQueryResult{Query: req.Query, Series: series}, nil
}

// Instant runs an instant query.
func (s *Service) Instant(ctx context.Context, scope port.Scope, query string) ([]contract.MetricSeries, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	return s.metrics.QueryInstant(ctx, scope, query, s.now())
}

var labelNameRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// LabelValues lists the values of a metric label (dashboard variables).
func (s *Service) LabelValues(ctx context.Context, scope port.Scope, label string, match []string, start, end time.Time) ([]string, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	if !labelNameRe.MatchString(label) {
		return nil, fmt.Errorf("%w: invalid label name", domain.ErrInvalid)
	}
	if len(match) > 10 {
		return nil, fmt.Errorf("%w: too many selectors", domain.ErrInvalid)
	}
	return s.metrics.LabelValues(ctx, scope, label, match, start, end)
}

// autoStep targets ~300 points per series.
func autoStep(start, end time.Time) time.Duration {
	step := end.Sub(start) / 300
	if step < 15*time.Second {
		step = 15 * time.Second
	}
	return step.Round(time.Second)
}

// LogQuery is a structured log query; the platform builds LogQL itself so
// clients cannot escape their tenant scope.
type LogQuery struct {
	Server    string // host.name
	Source    string // docker, kubernetes, journald, file
	Container string
	Namespace string
	Pod       string
	Service   string
	Severity  string
	Search    string
	// SearchMode: contains (default, case-sensitive), icontains, not_contains, regex.
	SearchMode string
	Raw        string // optional raw LogQL log query (stream selector first)
	Start      time.Time
	End        time.Time
	Limit      int
	Forward    bool
}

var labelValueRe = regexp.MustCompile(`^[^"\\]*$`)

// BuildLogQL converts a structured query into LogQL. Loki label names follow
// the OTLP → Loki label mapping configured in deployments/observability.
func BuildLogQL(q LogQuery, scope port.Scope) (string, error) {
	matchers := []string{}
	add := func(label, val string) error {
		if val == "" {
			return nil
		}
		if !labelValueRe.MatchString(val) {
			return fmt.Errorf("%w: invalid characters in %s filter", domain.ErrInvalid, label)
		}
		matchers = append(matchers, fmt.Sprintf(`%s="%s"`, label, val))
		return nil
	}
	if scope.ProjectID != "" {
		if err := add("observepilot_project_id", scope.ProjectID); err != nil {
			return "", err
		}
	}
	if q.Raw != "" {
		raw := strings.TrimSpace(q.Raw)
		if !strings.HasPrefix(raw, "{") {
			return "", fmt.Errorf("%w: raw LogQL must start with a stream selector", domain.ErrInvalid)
		}
		if len(matchers) == 0 {
			return raw, nil
		}
		inner := strings.TrimPrefix(raw, "{")
		sep := ", "
		if strings.HasPrefix(strings.TrimSpace(inner), "}") {
			sep = ""
		}
		return "{" + strings.Join(matchers, ", ") + sep + inner, nil
	}
	for label, val := range map[string]string{
		"host_name": q.Server, "log_source": q.Source, "container_name": q.Container, "k8s_namespace_name": q.Namespace,
		"k8s_pod_name": q.Pod, "service_name": q.Service,
	} {
		if err := add(label, val); err != nil {
			return "", err
		}
	}
	sort.Strings(matchers)
	if len(matchers) == 0 {
		matchers = append(matchers, `observepilot_organization_id=~".+"`)
	}
	query := "{" + strings.Join(matchers, ", ") + "}"
	if q.Severity != "" {
		if !regexp.MustCompile(`^[A-Za-z]+$`).MatchString(q.Severity) {
			return "", fmt.Errorf("%w: invalid severity", domain.ErrInvalid)
		}
		query += fmt.Sprintf(` | detected_level=~"(?i)%s"`, q.Severity)
	}
	if q.Search != "" {
		switch q.SearchMode {
		case "", "contains":
			query += " |= " + quoteLogQL(q.Search)
		case "not_contains":
			query += " != " + quoteLogQL(q.Search)
		case "icontains":
			query += " |~ " + quoteLogQL("(?i)"+regexp.QuoteMeta(q.Search))
		case "regex":
			if _, err := regexp.Compile(q.Search); err != nil {
				return "", fmt.Errorf("%w: invalid regular expression: %v", domain.ErrInvalid, err)
			}
			query += " |~ " + quoteLogQL(q.Search)
		default:
			return "", fmt.Errorf("%w: search_mode must be contains, icontains, not_contains or regex", domain.ErrInvalid)
		}
	}
	return query, nil
}

func quoteLogQL(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "") + "`"
}

// QueryLogs runs a log query in the caller's tenant scope.
func (s *Service) QueryLogs(ctx context.Context, scope port.Scope, q LogQuery) (contract.LogQueryResult, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return contract.LogQueryResult{}, err
	}
	logql, err := BuildLogQL(q, scope)
	if err != nil {
		return contract.LogQueryResult{}, err
	}
	end := q.End
	if end.IsZero() {
		end = s.now()
	}
	start := q.Start
	if start.IsZero() {
		start = end.Add(-time.Hour)
	}
	if end.Sub(start) > MaxRange {
		return contract.LogQueryResult{}, fmt.Errorf("%w: time range too large", domain.ErrInvalid)
	}
	limit := q.Limit
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	entries, err := s.logs.Query(ctx, scope, logql, start, end, limit, q.Forward)
	if err != nil {
		return contract.LogQueryResult{}, err
	}
	return contract.LogQueryResult{Query: logql, Entries: entries}, nil
}

// HostQueries are predefined metric queries for a server detail view.
// %s is replaced with the server's host.id label matcher.
var HostQueries = map[string]string{
	"cpu":            `avg(system_cpu_busy{host_id="%s"})`,
	"memory":         `max(system_memory_utilization{host_id="%s"})`,
	"swap":           `max(system_paging_utilization{host_id="%s"})`,
	"load1":          `max(system_cpu_load_average_1m{host_id="%s"})`,
	"disk":           `max by (mountpoint) (system_filesystem_utilization{host_id="%s"})`,
	"network_rx":     `sum(rate(system_network_io{host_id="%s",direction="receive"}[5m]))`,
	"network_tx":     `sum(rate(system_network_io{host_id="%s",direction="transmit"}[5m]))`,
	"disk_read":      `sum(rate(system_disk_io{host_id="%s",direction="read"}[5m]))`,
	"disk_write":     `sum(rate(system_disk_io{host_id="%s",direction="write"}[5m]))`,
	"containers_cpu": `sum by (container_name) (container_cpu_utilization{host_id="%s"})`,
	"containers_mem": `sum by (container_name) (container_memory_usage{host_id="%s"})`,
}

// ServerMetrics evaluates the predefined host queries.
func (s *Service) ServerMetrics(ctx context.Context, scope port.Scope, hostID string, period time.Duration, names []string) (map[string][]contract.MetricSeries, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	if !labelValueRe.MatchString(hostID) {
		return nil, domain.ErrInvalid
	}
	if period <= 0 || period > MaxRange {
		period = time.Hour
	}
	if len(names) == 0 {
		for n := range HostQueries {
			names = append(names, n)
		}
	}
	end := s.now()
	start := end.Add(-period)
	out := map[string][]contract.MetricSeries{}
	for _, n := range names {
		q, ok := HostQueries[n]
		if !ok {
			continue
		}
		series, err := s.metrics.QueryRange(ctx, scope, fmt.Sprintf(q, hostID), start, end, autoStep(start, end))
		if err != nil {
			return nil, err
		}
		out[n] = series
	}
	return out, nil
}

// LatestByHost returns the latest value of a metric per host (for the overview).
func (s *Service) LatestByHost(ctx context.Context, scope port.Scope, query string) (map[string]float64, error) {
	series, err := s.metrics.QueryInstant(ctx, scope, query, s.now())
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, se := range series {
		if len(se.Points) > 0 {
			out[se.Labels["host_id"]] = se.Points[len(se.Points)-1][1]
		}
	}
	return out, nil
}

// Health checks the telemetry stores.
func (s *Service) Health(ctx context.Context) map[string]string {
	out := map[string]string{}
	if err := s.metrics.Ping(ctx); err != nil {
		out["victoriametrics"] = err.Error()
	} else {
		out["victoriametrics"] = "ok"
	}
	if err := s.logs.Ping(ctx); err != nil {
		out["loki"] = err.Error()
	} else {
		out["loki"] = "ok"
	}
	return out
}
