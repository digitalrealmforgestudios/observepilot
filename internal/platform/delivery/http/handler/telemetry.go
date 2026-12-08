package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// QueryMetrics handles POST /api/v1/metrics/query.
func (h *Handler) QueryMetrics(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.MetricQueryRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Telemetry.QueryMetrics(c.Request().Context(), scope, in)
	return response.OK(c, out, err)
}

// TopRow is one entry of a top-N listing.
type TopRow struct {
	Labels map[string]string `json:"labels"`
	Value  float64           `json:"value"`
}

// topQueries are predefined top-N queries (kind/metric).
var topQueries = map[string]string{
	"host/cpu":         `topk(%d, avg by (host_name, host_id) (system_cpu_busy))`,
	"host/memory":      `topk(%d, max by (host_name, host_id) (system_memory_utilization))`,
	"host/disk":        `topk(%d, max by (host_name, mountpoint) (system_filesystem_utilization))`,
	"container/cpu":    `topk(%d, max by (host_name, container_name) (container_cpu_utilization))`,
	"container/memory": `topk(%d, max by (host_name, container_name) (container_memory_usage))`,
	"process/cpu":      `topk(%d, max by (host_name, process_executable_name, process_pid) (process_cpu_utilization))`,
	"process/memory":   `topk(%d, max by (host_name, process_executable_name, process_pid) (process_memory_usage))`,
	"pod/cpu":          `topk(%d, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_cpu_usage))`,
	"pod/memory":       `topk(%d, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_memory_working_set))`,
}

// TopMetrics handles GET /api/v1/metrics/top?kind=host&metric=cpu&limit=10.
func (h *Handler) TopMetrics(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	key := c.QueryParam("kind") + "/" + c.QueryParam("metric")
	q, ok := topQueries[key]
	if !ok {
		keys := make([]string, 0, len(topQueries))
		for k := range topQueries {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return response.Error(c, fmt.Errorf("%w: supported kind/metric: %v", domain.ErrInvalid, keys))
	}
	limit := request.Int(c, "limit", 10)
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	series, err := h.Telemetry.Instant(c.Request().Context(), scope, fmt.Sprintf(q, limit))
	if err != nil {
		return response.Error(c, err)
	}
	out := make([]TopRow, 0, len(series))
	for _, s := range series {
		if len(s.Points) > 0 {
			out = append(out, TopRow{Labels: s.Labels, Value: s.Points[0][1]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value > out[j].Value })
	return c.JSON(http.StatusOK, out)
}

func (h *Handler) logQuery(c echo.Context) (telemetry.LogQuery, error) {
	start, end, err := since(c, time.Hour)
	if err != nil {
		return telemetry.LogQuery{}, err
	}
	return telemetry.LogQuery{
		Server: c.QueryParam("server"), Source: c.QueryParam("source"), Container: c.QueryParam("container"),
		Namespace: c.QueryParam("namespace"), Pod: c.QueryParam("pod"), Service: c.QueryParam("service"),
		Severity: c.QueryParam("severity"), Search: c.QueryParam("search"), SearchMode: c.QueryParam("search_mode"), Raw: c.QueryParam("query"),
		Start: start, End: end, Limit: request.Int(c, "limit", 500), Forward: c.QueryParam("direction") == "forward",
	}, nil
}

// QueryLogs handles GET /api/v1/logs.
func (h *Handler) QueryLogs(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	q, err := h.logQuery(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Telemetry.QueryLogs(c.Request().Context(), scope, q)
	return response.OK(c, out, err)
}

// LogPatterns handles GET /api/v1/logs/patterns (same filters as /logs).
func (h *Handler) LogPatterns(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	q, err := h.logQuery(c)
	if err != nil {
		return response.Error(c, err)
	}
	q.Limit = request.Int(c, "limit", 5000)
	out, err := h.Telemetry.LogPatterns(c.Request().Context(), scope, q)
	return response.OK(c, out, err)
}

// LogMetrics handles POST /api/v1/logs/metrics (LogQL metric query).
func (h *Handler) LogMetrics(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.LogMetricRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Telemetry.LogMetrics(c.Request().Context(), scope, in)
	return response.OK(c, out, err)
}

// StreamLogs handles GET /api/v1/logs/stream — live tail over Server-Sent
// Events. The platform polls Loki and pushes new lines; the browser never
// talks to Loki directly.
func (h *Handler) StreamLogs(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	q, err := h.logQuery(c)
	if err != nil {
		return response.Error(c, err)
	}
	ctx := c.Request().Context()
	w := c.Response()
	w.Header().Set(echo.HeaderContentType, "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	cursor := time.Now().Add(-30 * time.Second)
	if !q.Start.IsZero() && c.QueryParam("since") != "" {
		cursor = q.Start
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	seen := map[string]bool{}
	for {
		q.Start, q.End, q.Forward, q.Limit = cursor, time.Now(), true, 1000
		res, err := h.Telemetry.QueryLogs(ctx, scope, q)
		if err != nil {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", jsonString(err.Error()))
			w.Flush()
		} else {
			next := map[string]bool{}
			for _, e := range res.Entries {
				key := strconv.FormatInt(e.Timestamp.UnixNano(), 10) + e.Line
				next[key] = true
				if seen[key] {
					continue
				}
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "data: %s\n\n", b)
				if e.Timestamp.After(cursor) {
					cursor = e.Timestamp
				}
			}
			seen = next
			w.Flush()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-heartbeat.C:
			fmt.Fprint(w, ": keep-alive\n\n")
			w.Flush()
		case <-ticker.C:
		}
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
