// Package assistant implements the AI assistant: root-cause analysis of
// alerts, traces and services, and natural-language questions about the
// infrastructure. The model only gets read-only tools, each executed with
// the caller's identity and tenant scope through the regular use cases
// (metrics, logs, traces, inventory, alerts, security, FinOps), so it can
// never see more than the user could.
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	alertapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/apm"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/finops"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	securityapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/security"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Deps are the read-only use cases the tools call.
type Deps struct {
	Store     port.Store
	Telemetry *telemetry.Service
	APM       *apm.Service
	Alerts    *alertapp.Service
	Security  *securityapp.Service
	FinOps    *finops.Service
}

// Service is the assistant use case. A nil model means the assistant is
// not configured.
type Service struct {
	model port.AssistantModel
	deps  Deps
	audit *audit.Service
	now   port.Clock
}

// NewService creates the service.
func NewService(model port.AssistantModel, deps Deps, a *audit.Service, now port.Clock) *Service {
	return &Service{model: model, deps: deps, audit: a, now: now}
}

// Enabled reports whether a model is configured.
func (s *Service) Enabled() bool { return s.model != nil }

// Model returns the configured model name.
func (s *Service) Model() string {
	if s.model == nil {
		return ""
	}
	return s.model.Model()
}

// ErrDisabled is returned when no model is configured.
var ErrDisabled = fmt.Errorf("%w: the AI assistant is not configured (set OPENAPI_HOST and OPENAPI_MODEL)", domain.ErrUnavailable)

// ChatRequest is a question (with history) or an analysis target.
type ChatRequest struct {
	Messages []port.AssistantTurn `json:"messages"`
	// Analyze starts a root-cause analysis instead of a free question.
	Analyze *Target `json:"analyze,omitempty"`
}

// Target of a root-cause analysis.
type Target struct {
	Kind string `json:"kind"` // alert, trace, service, server, exception
	ID   string `json:"id"`   // alert ID, trace ID, service name, server ID, "service|type"
}

// Chat answers a question or runs a root-cause analysis, streaming progress.
func (s *Service) Chat(ctx context.Context, scope port.Scope, req ChatRequest, emit func(port.AssistantEvent)) (string, error) {
	if s.model == nil {
		return "", ErrDisabled
	}
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return "", err
	}
	turns := req.Messages
	if len(turns) > 40 {
		turns = turns[len(turns)-40:]
	}
	total := 0
	for _, t := range turns {
		total += len(t.Text)
	}
	if total > 200<<10 {
		return "", fmt.Errorf("%w: conversation too long, start a new one", domain.ErrInvalid)
	}
	if req.Analyze != nil {
		prompt, err := s.analysisPrompt(ctx, scope, *req.Analyze)
		if err != nil {
			return "", err
		}
		turns = append(turns, port.AssistantTurn{Role: "user", Text: prompt})
	}
	if len(turns) == 0 || turns[len(turns)-1].Role != "user" {
		return "", fmt.Errorf("%w: the last message must be a question", domain.ErrInvalid)
	}
	what := "chat"
	if req.Analyze != nil {
		what = "analyze:" + req.Analyze.Kind
	}
	s.audit.Record(ctx, scope.OrganizationID, "assistant.ask", what, map[string]any{"project": scope.ProjectID, "model": s.model.Model()})
	return s.model.Run(ctx, s.systemPrompt(scope), turns, s.tools(scope), emit)
}

func (s *Service) systemPrompt(scope port.Scope) string {
	return `You are the ObservePilot assistant, an SRE helping operators understand their infrastructure and applications.
Current time: ` + s.now().UTC().Format(time.RFC3339) + `.

You can only read data, through the tools. They run with the user's permissions inside one organization` +
		map[bool]string{true: " and one project", false: ""}[scope.ProjectID != ""] + `. Never claim you changed anything.

How to work:
- Ground every statement in tool results. If data is missing or a tool fails, say so; do not invent numbers, hosts or causes.
- Start broad (alerts, services, inventory), then narrow down: metrics around the time of the problem, error logs and log patterns, slow or failing traces, recent changes visible in the data (restarts, new containers, deployments in versions/labels).
- Prefer a few precise queries over many broad ones. Use time ranges around the incident.
- For a root-cause analysis, answer with: **Summary** (one or two sentences), **Evidence** (bullet points with the numbers and where they come from), **Likely cause** (with confidence: high/medium/low), **Next steps** (concrete checks or fixes, with commands when useful), and **Unverified** (what you could not confirm).
- For questions, answer directly and briefly first, then supporting detail. Use Markdown tables for lists of items.

Data model (MetricsQL on VictoriaMetrics, labels use underscores):
- Hosts: system_cpu_busy (0-1), system_memory_utilization (0-1), system_filesystem_utilization{mountpoint}, system_cpu_load_average_1m, system_network_io{direction}, system_disk_io{direction}; label host_name.
- Containers: container_cpu_utilization (share of host), container_memory_usage (bytes), container_restarts, container_up; labels host_name, container_name.
- Kubernetes: k8s_pod_phase, k8s_pod_restarts, k8s_container_restarts, k8s_container_cpu_usage (cores), k8s_container_memory_working_set, k8s_container_cpu_request; labels k8s_cluster_name, k8s_namespace_name, k8s_pod_name, k8s_container_name.
- Services: system_service_failed{service_name}. Probes: probe_success, probe_duration, probe_tls_cert_expiry.
- APM (from traces): apm_calls{service_name, span_name, span_kind, status_code}, apm_duration_bucket (seconds histogram), apm_events{exception_type}. span_kind values look like SPAN_KIND_SERVER, status_code like STATUS_CODE_ERROR.
- Security: security_ssh_failed_logins, security_vulnerabilities{severity}, security_packages_upgradable{type}.
Logs are in Loki (labels host_name, service_name, container_name, k8s_namespace_name, k8s_pod_name, log_source). Traces are in Tempo (TraceQL).`
}

// --- tools -------------------------------------------------------------------------

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func num(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }

func jsonOut(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

type window struct {
	Since string `json:"since"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// parse returns the time range (since: e.g. 30m, 6h, 2d; or RFC3339 start/end).
func (w window) parse(now time.Time, def time.Duration) (time.Time, time.Time, error) {
	end := now
	if w.End != "" {
		t, err := time.Parse(time.RFC3339, w.End)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid end: use RFC3339")
		}
		end = t
	}
	if w.Start != "" {
		t, err := time.Parse(time.RFC3339, w.Start)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid start: use RFC3339")
		}
		return t, end, nil
	}
	d := def
	if w.Since != "" {
		v := w.Since
		if strings.HasSuffix(v, "d") {
			var n int
			if _, err := fmt.Sscanf(v, "%dd", &n); err != nil {
				return time.Time{}, time.Time{}, fmt.Errorf("invalid since")
			}
			d = time.Duration(n) * 24 * time.Hour
		} else if pd, err := time.ParseDuration(v); err == nil {
			d = pd
		} else {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid since: use 30m, 6h or 2d")
		}
	}
	if d > 31*24*time.Hour {
		d = 31 * 24 * time.Hour
	}
	return end.Add(-d), end, nil
}

var windowProps = map[string]any{
	"since": str("Look-back window, e.g. 15m, 1h, 24h, 7d (default 1h). Ignored when start is set."),
	"start": str("Optional RFC3339 start time."),
	"end":   str("Optional RFC3339 end time (default now)."),
}

func with(props map[string]any, extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range props {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// summarize reduces time series to compact statistics for the model.
func summarize(series []contract.MetricSeries, maxSeries int) []map[string]any {
	sort.Slice(series, func(i, j int) bool { return last(series[i]) > last(series[j]) })
	out := []map[string]any{}
	for i, se := range series {
		if i >= maxSeries {
			out = append(out, map[string]any{"note": fmt.Sprintf("%d more series omitted", len(series)-maxSeries)})
			break
		}
		if len(se.Points) == 0 {
			continue
		}
		mn, mx, sum := math.Inf(1), math.Inf(-1), 0.0
		for _, p := range se.Points {
			mn, mx, sum = math.Min(mn, p[1]), math.Max(mx, p[1]), sum+p[1]
		}
		row := map[string]any{"labels": se.Labels, "last": round(last(se)), "min": round(mn), "max": round(mx), "avg": round(sum / float64(len(se.Points)))}
		if len(se.Points) > 1 {
			// ~12 evenly spaced samples show the shape of the curve.
			step := max(1, len(se.Points)/12)
			var samples [][2]any
			for j := 0; j < len(se.Points); j += step {
				samples = append(samples, [2]any{time.Unix(int64(se.Points[j][0]), 0).UTC().Format("01-02T15:04"), round(se.Points[j][1])})
			}
			row["samples"] = samples
		}
		out = append(out, row)
	}
	return out
}

func last(se contract.MetricSeries) float64 {
	if len(se.Points) == 0 {
		return math.Inf(-1)
	}
	return se.Points[len(se.Points)-1][1]
}

func round(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if math.Abs(v) >= 100 {
		return math.Round(v)
	}
	return math.Round(v*10000) / 10000
}

func (s *Service) tools(scope port.Scope) []port.AssistantTool {
	d := s.deps
	now := s.now
	var tools []port.AssistantTool

	tools = append(tools, port.AssistantTool{
		Name:        "query_metrics",
		Description: "Run a MetricsQL / PromQL query over a time range and get per-series statistics (last, min, max, avg and ~12 samples). Use aggregations (sum/avg/max by (...)) and topk to keep results small.",
		Properties:  with(windowProps, map[string]any{"query": str("MetricsQL expression, e.g. max by (host_name) (system_memory_utilization)")}),
		Required:    []string{"query"},
		Run: func(ctx context.Context, in []byte) (string, error) {
			var a struct {
				Query string `json:"query"`
				window
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return "", err
			}
			start, end, err := a.parse(now(), time.Hour)
			if err != nil {
				return "", err
			}
			res, err := d.Telemetry.QueryMetrics(ctx, scope, contract.MetricQueryRequest{Query: a.Query, Start: start, End: end})
			if err != nil {
				return "", err
			}
			return jsonOut(map[string]any{"series": summarize(res.Series, 25), "range": []string{start.Format(time.RFC3339), end.Format(time.RFC3339)}})
		},
	})

	tools = append(tools, port.AssistantTool{
		Name:        "search_logs",
		Description: "Search log lines (newest first). Filter by labels and text; returns up to 60 lines. Use severity=error to find failures.",
		Properties: with(windowProps, map[string]any{
			"server": str("host name"), "service": str("service / systemd unit name"), "container": str("container name"),
			"namespace": str("Kubernetes namespace"), "pod": str("Kubernetes pod"), "source": str("docker, kubernetes, kubernetes_events, journald, file, otlp"),
			"severity": str("error, warn, info, debug"), "search": str("case-insensitive text to find"), "limit": num("max lines (default 60, max 200)"),
		}),
		Run: func(ctx context.Context, in []byte) (string, error) {
			var a struct {
				Server, Service, Container, Namespace, Pod, Source, Severity, Search string
				Limit                                                                int
				window
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return "", err
			}
			start, end, err := a.parse(now(), time.Hour)
			if err != nil {
				return "", err
			}
			if a.Limit <= 0 || a.Limit > 200 {
				a.Limit = 60
			}
			mode := ""
			if a.Search != "" {
				mode = "icontains"
			}
			res, err := d.Telemetry.QueryLogs(ctx, scope, telemetry.LogQuery{Server: a.Server, Service: a.Service, Container: a.Container, Namespace: a.Namespace,
				Pod: a.Pod, Source: a.Source, Severity: a.Severity, Search: a.Search, SearchMode: mode, Start: start, End: end, Limit: a.Limit})
			if err != nil {
				return "", err
			}
			lines := make([]string, 0, len(res.Entries))
			for _, e := range res.Entries {
				src := firstNonEmpty(e.Labels["service_name"], e.Labels["container_name"], e.Labels["k8s_pod_name"], e.Labels["host_name"])
				line := e.Line
				if len(line) > 500 {
					line = line[:500] + "…"
				}
				lines = append(lines, e.Timestamp.UTC().Format("01-02T15:04:05")+" ["+src+"] "+line)
			}
			return jsonOut(map[string]any{"count": len(lines), "lines": lines})
		},
	})

	tools = append(tools, port.AssistantTool{
		Name:        "log_patterns",
		Description: "Cluster recent log lines into patterns with counts (fast overview of what a service or host is logging, e.g. the most frequent errors).",
		Properties: with(windowProps, map[string]any{
			"server": str("host name"), "service": str("service name"), "container": str("container name"), "namespace": str("Kubernetes namespace"),
			"severity": str("error, warn, info"),
		}),
		Run: func(ctx context.Context, in []byte) (string, error) {
			var a struct {
				Server, Service, Container, Namespace, Severity string
				window
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return "", err
			}
			start, end, err := a.parse(now(), time.Hour)
			if err != nil {
				return "", err
			}
			res, err := d.Telemetry.LogPatterns(ctx, scope, telemetry.LogQuery{Server: a.Server, Service: a.Service, Container: a.Container, Namespace: a.Namespace,
				Severity: a.Severity, Start: start, End: end})
			if err != nil {
				return "", err
			}
			type row struct {
				Pattern  string         `json:"pattern"`
				Count    int            `json:"count"`
				Levels   map[string]int `json:"levels,omitempty"`
				Services []string       `json:"services,omitempty"`
				Last     string         `json:"last_seen"`
				Sample   string         `json:"sample"`
			}
			var out []row
			for i, p := range res.Patterns {
				if i == 25 {
					break
				}
				sample := p.Sample
				if len(sample) > 300 {
					sample = sample[:300] + "…"
				}
				out = append(out, row{p.Pattern, p.Count, p.Levels, p.Services, p.LastSeen.UTC().Format(time.RFC3339), sample})
			}
			return jsonOut(map[string]any{"sampled_lines": res.Sampled, "patterns": out})
		},
	})

	if d.APM != nil {
		tools = append(tools, port.AssistantTool{
			Name:        "apm_services",
			Description: "List instrumented services with request rate, error rate, P50/P90/P99 latency (seconds) and Apdex over a window.",
			Properties:  windowProps,
			Run: func(ctx context.Context, in []byte) (string, error) {
				var a window
				_ = json.Unmarshal(in, &a)
				start, end, err := a.parse(now(), time.Hour)
				if err != nil {
					return "", err
				}
				svcs, err := d.APM.Services(ctx, scope, apm.Window{Start: start, End: end}, "")
				if err != nil {
					return "", err
				}
				return jsonOut(svcs)
			},
		})
		tools = append(tools, port.AssistantTool{
			Name:        "apm_service_details",
			Description: "Operations (endpoints) and dependencies (databases, external calls, messaging) of one service with latency and error rates.",
			Properties:  with(windowProps, map[string]any{"service": str("service name")}),
			Required:    []string{"service"},
			Run: func(ctx context.Context, in []byte) (string, error) {
				var a struct {
					Service string `json:"service"`
					window
				}
				if err := json.Unmarshal(in, &a); err != nil {
					return "", err
				}
				start, end, err := a.parse(now(), time.Hour)
				if err != nil {
					return "", err
				}
				w := apm.Window{Start: start, End: end}
				ops, err := d.APM.Operations(ctx, scope, a.Service, true, w)
				if err == nil && len(ops) == 0 {
					ops, _ = d.APM.Operations(ctx, scope, a.Service, false, w)
				}
				if len(ops) > 30 {
					ops = ops[:30]
				}
				deps, _ := d.APM.Dependencies(ctx, scope, a.Service, w)
				exc, _ := d.APM.Exceptions(ctx, scope, a.Service, w)
				return jsonOut(map[string]any{"operations": ops, "dependencies": deps, "exceptions": exc})
			},
		})
		tools = append(tools, port.AssistantTool{
			Name:        "search_traces",
			Description: "Search distributed traces with TraceQL, e.g. { resource.service.name = \"checkout\" && status = error } or { duration > 2s }. Returns up to 20 traces with root operation, duration, errors and services.",
			Properties:  with(windowProps, map[string]any{"traceql": str("TraceQL query starting with a spanset { … }")}),
			Required:    []string{"traceql"},
			Run: func(ctx context.Context, in []byte) (string, error) {
				var a struct {
					TraceQL string `json:"traceql"`
					window
				}
				if err := json.Unmarshal(in, &a); err != nil {
					return "", err
				}
				start, end, err := a.parse(now(), time.Hour)
				if err != nil {
					return "", err
				}
				res, err := d.APM.SearchTraces(ctx, scope, contract.TraceSearchRequest{Query: a.TraceQL, Start: start, End: end, Limit: 20, SpansPerTrace: 3})
				if err != nil {
					return "", err
				}
				type row struct {
					TraceID, Root, Start string
					DurationMs           float64
					Spans, Errors        int
					Services             []string
				}
				var out []row
				for _, t := range res.Traces {
					var svcs []string
					for _, sv := range t.Services {
						svcs = append(svcs, sv.Name)
					}
					out = append(out, row{t.TraceID, t.RootService + " " + t.RootName, t.Start.UTC().Format(time.RFC3339), t.DurationMs, t.SpanCount, t.ErrorCount, svcs})
				}
				return jsonOut(map[string]any{"query": res.Query, "traces": out})
			},
		})
		tools = append(tools, port.AssistantTool{
			Name:        "get_trace",
			Description: "Analyze one trace: services, slowest spans by self time, error spans with status messages and exception events.",
			Properties:  map[string]any{"trace_id": str("32-character hex trace ID")},
			Required:    []string{"trace_id"},
			Run: func(ctx context.Context, in []byte) (string, error) {
				var a struct {
					TraceID string `json:"trace_id"`
				}
				if err := json.Unmarshal(in, &a); err != nil {
					return "", err
				}
				t, err := d.APM.Trace(ctx, scope, a.TraceID)
				if err != nil {
					return "", err
				}
				return jsonOut(TraceDigest(t))
			},
		})
	}

	tools = append(tools, port.AssistantTool{
		Name:        "list_alerts",
		Description: "List alerts (firing / pending; set all=true to include resolved) and the recent incident history.",
		Properties:  map[string]any{"all": map[string]any{"type": "boolean", "description": "include resolved alerts"}},
		Run: func(ctx context.Context, in []byte) (string, error) {
			var a struct {
				All bool `json:"all"`
			}
			_ = json.Unmarshal(in, &a)
			al, err := d.Alerts.ListAlerts(ctx, scope.OrganizationID, scope.ProjectID, !a.All)
			if err != nil {
				return "", err
			}
			if len(al) > 50 {
				al = al[:50]
			}
			ev, _ := d.Alerts.Events(ctx, scope.OrganizationID, scope.ProjectID, 30)
			return jsonOut(map[string]any{"alerts": al, "recent_events": ev})
		},
	})

	tools = append(tools, port.AssistantTool{
		Name:        "inventory",
		Description: "List servers (with status and last heartbeat) or discovered resources of a type: container, k8s_pod, k8s_node, k8s_deployment, system_service, listening_port, process, application_service. Use search to filter by name.",
		Properties: map[string]any{
			"type": str("servers (default) or a resource type"), "search": str("name filter"), "server_id": str("restrict resources to one server"),
			"limit": num("max items (default 50, max 200)"),
		},
		Run: func(ctx context.Context, in []byte) (string, error) {
			var a struct {
				Type, Search string
				ServerID     string `json:"server_id"`
				Limit        int
			}
			_ = json.Unmarshal(in, &a)
			if a.Limit <= 0 || a.Limit > 200 {
				a.Limit = 50
			}
			if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
				return "", err
			}
			if a.Type == "" || a.Type == "servers" || a.Type == "server" {
				srvs, total, err := d.Store.Servers.List(ctx, server.Filter{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID, Search: a.Search, Limit: a.Limit})
				if err != nil {
					return "", err
				}
				type row struct {
					ID, Name, Hostname, OS, AgentVersion string
					LastHeartbeat                        *time.Time
				}
				out := make([]row, 0, len(srvs))
				for _, sv := range srvs {
					out = append(out, row{sv.ID, sv.Name, sv.Hostname, strings.TrimSpace(sv.OS + " " + sv.Platform), sv.AgentVersion, sv.LastHeartbeat})
				}
				return jsonOut(map[string]any{"total": total, "servers": out})
			}
			rs, total, err := d.Store.Resources.List(ctx, resource.Filter{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID, ServerID: a.ServerID,
				Types: []string{a.Type}, Search: a.Search, Limit: a.Limit})
			if err != nil {
				return "", err
			}
			type row struct {
				Name, State, ServerID string
				Attributes            map[string]string
				LastSeen              time.Time
			}
			out := make([]row, 0, len(rs))
			for _, r := range rs {
				attrs := map[string]string{}
				for k, v := range r.Attributes {
					if len(attrs) < 15 && len(v) < 200 {
						attrs[k] = v
					}
				}
				out = append(out, row{r.Name, r.State, r.ServerID, attrs, r.LastSeen})
			}
			return jsonOut(map[string]any{"total": total, "resources": out})
		},
	})

	if d.Security != nil {
		tools = append(tools, port.AssistantTool{
			Name:        "security_posture",
			Description: "Security posture: summary (score, findings, pending security updates, failed SSH logins, image CVEs) and the failed checks per server.",
			Properties:  map[string]any{"severity": str("filter findings: critical, high, medium, low")},
			Run: func(ctx context.Context, in []byte) (string, error) {
				var a struct{ Severity string }
				_ = json.Unmarshal(in, &a)
				sum, err := d.Security.Summary(ctx, scope)
				if err != nil {
					return "", err
				}
				f, _ := d.Security.Findings(ctx, scope, a.Severity)
				if len(f) > 60 {
					f = f[:60]
				}
				return jsonOut(map[string]any{"summary": sum, "findings": f})
			},
		})
	}
	if d.FinOps != nil {
		tools = append(tools, port.AssistantTool{
			Name:        "kubernetes_rightsizing",
			Description: "Kubernetes rightsizing recommendations (CPU/memory requests vs real usage, under/over-provisioned workloads, monthly cost and savings).",
			Properties:  map[string]any{"window": str("analysis window, e.g. 24h or 7d (default from settings)")},
			Run: func(ctx context.Context, in []byte) (string, error) {
				var a struct{ Window string }
				_ = json.Unmarshal(in, &a)
				recs, err := d.FinOps.Rightsizing(ctx, scope, a.Window)
				if err != nil {
					return "", err
				}
				if len(recs) > 40 {
					recs = recs[:40]
				}
				return jsonOut(recs)
			},
		})
	}
	return tools
}

// TraceDigest condenses a trace for the model (and for tests).
func TraceDigest(t contract.Trace) map[string]any {
	type spanRow struct {
		Service, Name, Kind, Status string
		DurationMs, SelfMs          float64
		StatusMessage               string         `json:",omitempty"`
		Exceptions                  []string       `json:",omitempty"`
		Attributes                  map[string]any `json:",omitempty"`
	}
	children := map[string][]contract.Span{}
	for _, sp := range t.Spans {
		children[sp.ParentSpanID] = append(children[sp.ParentSpanID], sp)
	}
	self := func(sp contract.Span) int64 {
		var c int64
		for _, ch := range children[sp.SpanID] {
			c += ch.DurationNs
		}
		return max(0, sp.DurationNs-c)
	}
	interesting := []string{"http.request.method", "http.route", "http.response.status_code", "url.full", "db.system", "db.statement", "db.query.text", "rpc.method", "server.address", "peer.service", "messaging.destination.name"}
	toRow := func(sp contract.Span) spanRow {
		r := spanRow{Service: sp.Service, Name: sp.Name, Kind: sp.Kind, Status: sp.StatusCode, DurationMs: float64(sp.DurationNs) / 1e6, SelfMs: float64(self(sp)) / 1e6, StatusMessage: sp.StatusMessage}
		for _, ev := range sp.Events {
			if ev.Name == "exception" {
				msg := fmt.Sprint(ev.Attributes["exception.type"], ": ", ev.Attributes["exception.message"])
				if st, ok := ev.Attributes["exception.stacktrace"].(string); ok && st != "" {
					lines := strings.Split(st, "\n")
					if len(lines) > 8 {
						lines = lines[:8]
					}
					msg += "\n" + strings.Join(lines, "\n")
				}
				r.Exceptions = append(r.Exceptions, msg)
			}
		}
		for _, k := range interesting {
			if v, ok := sp.Attributes[k]; ok {
				if r.Attributes == nil {
					r.Attributes = map[string]any{}
				}
				if s, ok := v.(string); ok && len(s) > 300 {
					v = s[:300] + "…"
				}
				r.Attributes[k] = v
			}
		}
		return r
	}
	spans := append([]contract.Span(nil), t.Spans...)
	sort.Slice(spans, func(i, j int) bool { return self(spans[i]) > self(spans[j]) })
	var slow, errs []spanRow
	for _, sp := range spans {
		if len(slow) < 12 {
			slow = append(slow, toRow(sp))
		}
	}
	for _, sp := range t.Spans {
		if (sp.StatusCode == "error" || len(sp.Events) > 0 && hasException(sp)) && len(errs) < 15 {
			errs = append(errs, toRow(sp))
		}
	}
	return map[string]any{"trace_id": t.TraceID, "root": t.RootService + " " + t.RootName, "start": t.Start.UTC().Format(time.RFC3339),
		"duration_ms": float64(t.DurationNs) / 1e6, "span_count": t.SpanCount, "error_count": t.ErrorCount, "services": t.Services,
		"slowest_by_self_time": slow, "error_spans": errs}
}

func hasException(sp contract.Span) bool {
	for _, ev := range sp.Events {
		if ev.Name == "exception" {
			return true
		}
	}
	return false
}

// analysisPrompt builds the first message of a root-cause analysis with the
// target's own data, so the model starts from facts.
func (s *Service) analysisPrompt(ctx context.Context, scope port.Scope, t Target) (string, error) {
	switch t.Kind {
	case "alert":
		a, err := s.deps.Alerts.GetAlert(ctx, t.ID)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(a)
		return fmt.Sprintf("Run a root-cause analysis of this alert. Investigate the metrics, logs, traces and inventory around %s (start an hour before it fired) and explain why it fired.\n\nAlert:\n%s",
			a.StartsAt.UTC().Format(time.RFC3339), b), nil
	case "trace":
		if s.deps.APM == nil {
			return "", ErrDisabled
		}
		tr, err := s.deps.APM.Trace(ctx, scope, t.ID)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(TraceDigest(tr))
		return "Analyze this distributed trace: explain where the time goes, which spans fail and why, and whether this is a one-off or a pattern for the same operation (compare with recent traces and the service metrics).\n\nTrace digest:\n" + string(b), nil
	case "service":
		return fmt.Sprintf("Investigate the health of the service %q over the last 6 hours: latency, errors, throughput changes, slow operations and dependencies, exceptions, related logs. Find the most likely cause of any degradation.", t.ID), nil
	case "exception":
		svc, typ, _ := strings.Cut(t.ID, "|")
		return fmt.Sprintf("Investigate the exception %q in the service %q: when it started, how often it happens, which operations and traces are affected, the stack trace, and the likely cause and fix.", typ, svc), nil
	case "server":
		srv, err := s.deps.Store.Servers.Get(ctx, t.ID)
		if err != nil || srv.OrganizationID != scope.OrganizationID {
			return "", domain.ErrNotFound
		}
		return fmt.Sprintf("Check the health of the server %q (host %s) over the last 6 hours: CPU, memory, disk, network, services, containers, errors in logs and active alerts. Report problems and their likely causes.", srv.Name, srv.Hostname), nil
	}
	return "", fmt.Errorf("%w: analyze.kind must be alert, trace, service, exception or server", domain.ErrInvalid)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
