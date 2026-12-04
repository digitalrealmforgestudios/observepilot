package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/inventory"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ListServers handles GET /api/v1/servers.
func (h *Handler) ListServers(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Servers.List(c.Request().Context(), scope.OrganizationID, scope.ProjectID, c.QueryParam("search"), request.Int(c, "limit", 100), request.Int(c, "offset", 0))
	return response.OK(c, out, err)
}

// GetServer handles GET /api/v1/servers/:id (ID, name or hostname).
func (h *Handler) GetServer(c echo.Context) error {
	out, _, err := h.Servers.Get(c.Request().Context(), c.Param("id"))
	return response.OK(c, out, err)
}

// DeleteServer handles DELETE /api/v1/servers/:id.
func (h *Handler) DeleteServer(c echo.Context) error {
	sv, err := h.Servers.Resolve(c.Request().Context(), c.Param("id"))
	if err != nil {
		return response.Error(c, err)
	}
	return response.NoContent(c, h.Servers.Delete(c.Request().Context(), sv.ID))
}

// ServerResources handles GET /api/v1/servers/:id/resources?type=…
func (h *Handler) ServerResources(c echo.Context) error {
	sv, err := h.Servers.Resolve(c.Request().Context(), c.Param("id"))
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Inventory.List(c.Request().Context(), inventory.Query{OrganizationID: sv.OrganizationID, ServerID: sv.ID,
		Types: splitTypes(c.QueryParam("type")), Attr: request.Attrs(c), Search: c.QueryParam("search"),
		IncludeRemoved: c.QueryParam("include_removed") == "true", Limit: request.Int(c, "limit", 1000), Offset: request.Int(c, "offset", 0)})
	return response.OK(c, out, err)
}

// ServerMetrics handles GET /api/v1/servers/:id/metrics?period=1h&names=cpu,memory
func (h *Handler) ServerMetrics(c echo.Context) error {
	sv, err := h.Servers.Resolve(c.Request().Context(), c.Param("id"))
	if err != nil {
		return response.Error(c, err)
	}
	period, err := request.Duration(c, "period", time.Hour)
	if err != nil {
		return response.Error(c, err)
	}
	var names []string
	if n := c.QueryParam("names"); n != "" {
		names = strings.Split(n, ",")
	}
	out, err := h.Telemetry.ServerMetrics(c.Request().Context(), port.Scope{OrganizationID: sv.OrganizationID, ProjectID: sv.ProjectID}, sv.HostID, period, names)
	return response.OK(c, out, err)
}

// ListResources handles GET /api/v1/resources.
func (h *Handler) ListResources(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	q := inventory.Query{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID, Types: splitTypes(c.QueryParam("type")),
		Attr: request.Attrs(c), Search: c.QueryParam("search"), IncludeRemoved: c.QueryParam("include_removed") == "true",
		Limit: request.Int(c, "limit", 500), Offset: request.Int(c, "offset", 0)}
	if s := c.QueryParam("server"); s != "" {
		sv, err := h.Servers.Resolve(c.Request().Context(), s)
		if err != nil {
			return response.Error(c, err)
		}
		q.ServerID = sv.ID
	}
	out, err := h.Inventory.List(c.Request().Context(), q)
	return response.OK(c, out, err)
}

// GetResource handles GET /api/v1/resources/:id.
func (h *Handler) GetResource(c echo.Context) error {
	out, err := h.Inventory.Get(c.Request().Context(), c.Param("id"))
	return response.OK(c, out, err)
}

// ResourcesByType returns a handler listing a fixed resource type (Docker /
// Kubernetes views). Supports ?server= and attr.* filters.
func (h *Handler) ResourcesByType(types ...string) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.QueryParams().Set("type", strings.Join(types, ","))
		return h.ListResources(c)
	}
}

// ContainerStats handles GET /api/v1/docker/containers/:id/stats — the
// container is looked up in the inventory, then its metrics are queried.
func (h *Handler) ContainerStats(c echo.Context) error {
	ctx := c.Request().Context()
	r, err := h.findContainer(c, c.Param("id"))
	if err != nil {
		return response.Error(c, err)
	}
	cid := r.Attributes["container.id"]
	if cid == "" || strings.ContainsAny(cid, `"\`) {
		return response.Error(c, domain.ErrNotFound)
	}
	period, err := request.Duration(c, "period", time.Hour)
	if err != nil {
		return response.Error(c, err)
	}
	res, err := h.Store.Resources.Get(ctx, r.ID)
	if err != nil {
		return response.Error(c, err)
	}
	scope := port.Scope{OrganizationID: res.OrganizationID, ProjectID: res.ProjectID}
	queries := map[string]string{
		"cpu":         `max(container_cpu_utilization{container_id="%s"})`,
		"memory":      `max(container_memory_usage{container_id="%s"})`,
		"memory_pct":  `max(container_memory_utilization{container_id="%s"})`,
		"net_rx":      `sum(rate(container_network_io{container_id="%s",direction="receive"}[5m]))`,
		"net_tx":      `sum(rate(container_network_io{container_id="%s",direction="transmit"}[5m]))`,
		"block_read":  `sum(rate(container_blockio_io{container_id="%s",direction="read"}[5m]))`,
		"block_write": `sum(rate(container_blockio_io{container_id="%s",direction="write"}[5m]))`,
		"pids":        `max(container_pids_count{container_id="%s"})`,
	}
	out := map[string]any{"container": r}
	series := map[string][]contract.MetricSeries{}
	end := time.Now()
	for name, q := range queries {
		res, err := h.Telemetry.QueryMetrics(ctx, scope, contract.MetricQueryRequest{Query: fmt.Sprintf(q, cid), Start: end.Add(-period), End: end})
		if err != nil {
			return response.Error(c, err)
		}
		series[name] = res.Series
	}
	out["series"] = series
	return c.JSON(http.StatusOK, out)
}

func (h *Handler) findContainer(c echo.Context, idOrName string) (contract.Resource, error) {
	ctx := c.Request().Context()
	if r, err := h.Inventory.Get(ctx, idOrName); err == nil && r.Type == contract.ResourceContainer {
		return r, nil
	}
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return contract.Resource{}, err
	}
	for _, attr := range []string{"container.id", "container.name"} {
		page, err := h.Inventory.List(ctx, inventory.Query{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID,
			Types: []string{contract.ResourceContainer}, Attr: map[string]string{attr: idOrName}, Limit: 2})
		if err == nil && len(page.Items) > 0 {
			return page.Items[0], nil
		}
	}
	// Short container ID prefix.
	page, err := h.Inventory.List(ctx, inventory.Query{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID, Types: []string{contract.ResourceContainer}, Limit: 5000})
	if err == nil {
		for _, r := range page.Items {
			if len(idOrName) >= 6 && strings.HasPrefix(r.Attributes["container.id"], idOrName) {
				return r, nil
			}
		}
	}
	return contract.Resource{}, fmt.Errorf("%w: container %q", domain.ErrNotFound, idOrName)
}

// Overview handles GET /api/v1/overview.
func (h *Handler) Overview(c echo.Context) error {
	ctx := c.Request().Context()
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	servers, err := h.Servers.List(ctx, scope.OrganizationID, scope.ProjectID, "", 500, 0)
	if err != nil {
		return response.Error(c, err)
	}
	ov := contract.Overview{TotalServers: servers.Total}
	for _, s := range servers.Items {
		if s.Status == "online" {
			ov.OnlineServers++
		} else {
			ov.OfflineServers++
		}
	}
	byType, byState, err := h.Inventory.Counts(ctx, scope.OrganizationID, scope.ProjectID)
	if err != nil {
		return response.Error(c, err)
	}
	ov.ResourceCounts = byType
	ov.ContainerCount = byType[contract.ResourceContainer]
	ov.RunningContainers = byState[contract.ResourceContainer]["running"]
	ov.KubernetesClusters = byType[contract.ResourceK8sCluster]
	if alerts, err := h.Alerts.ListAlerts(ctx, scope.OrganizationID, scope.ProjectID, true); err == nil {
		for _, a := range alerts {
			if a.State == "firing" {
				ov.ActiveAlerts++
			}
		}
	}
	if evs, err := h.Alerts.Events(ctx, scope.OrganizationID, scope.ProjectID, 10); err == nil {
		ov.RecentIncidents = evs
	}
	// Fleet utilisation (best effort: metrics storage may be unavailable).
	avg := func(q string) *float64 {
		series, err := h.Telemetry.Instant(ctx, scope, q)
		if err != nil || len(series) == 0 || len(series[0].Points) == 0 {
			return nil
		}
		v := series[0].Points[0][1]
		return &v
	}
	ov.CPUUtilization = avg(`avg(avg by (host_id) (system_cpu_busy))`)
	ov.MemoryUtilization = avg(`avg(max by (host_id) (system_memory_utilization))`)
	ov.DiskUtilization = avg(`avg(max by (host_id) (system_filesystem_utilization))`)
	return c.JSON(http.StatusOK, ov)
}

// Diagnose handles GET /api/v1/diagnose/server/:id — capability coverage,
// collector health and connectivity findings for a server.
func (h *Handler) Diagnose(c echo.Context) error {
	ctx := c.Request().Context()
	srv, sv, err := h.Servers.Get(ctx, c.Param("id"))
	if err != nil {
		return response.Error(c, err)
	}
	d := contract.Diagnosis{Target: srv.Name, Status: "ok"}
	add := func(check, status, msg string) {
		d.Findings = append(d.Findings, contract.DiagnosisCheck{Check: check, Status: status, Message: msg})
		if status == "critical" || (status == "warning" && d.Status == "ok") {
			d.Status = status
		}
	}
	switch srv.Status {
	case "online":
		add("heartbeat", "ok", "agent is reporting")
	case "pending":
		add("heartbeat", "warning", "agent enrolled but has not sent a heartbeat yet")
	default:
		add("heartbeat", "critical", "agent stopped reporting")
	}
	if sv.AgentID == "" {
		add("agent", "critical", "no agent enrolled for this server")
		return c.JSON(http.StatusOK, d)
	}
	ag, err := h.Agents.Get(ctx, sv.AgentID)
	if err != nil {
		add("agent", "critical", err.Error())
		return c.JSON(http.StatusOK, d)
	}
	for _, col := range ag.Collectors {
		switch col.State {
		case "failed":
			add("collector:"+col.Name, "critical", col.LastError)
		case "degraded":
			add("collector:"+col.Name, "warning", col.LastError)
		}
	}
	for _, cp := range ag.Capabilities {
		switch cp.Status {
		case contract.CapabilityPermissionDenied, contract.CapabilityUnsupported, contract.CapabilityError:
			add("capability:"+cp.Name, "warning", cp.Status+": "+cp.Detail)
		case contract.CapabilityRequiresIntegration:
			add("capability:"+cp.Name, "info", cp.Detail)
		}
	}
	if ag.Stats != nil {
		if ag.Stats.QueueMaxBytes > 0 && float64(ag.Stats.QueueBytes)/float64(ag.Stats.QueueMaxBytes) > 0.8 {
			add("buffer", "warning", "agent telemetry buffer above 80% — check ingestion connectivity")
		}
		if ag.Stats.Dropped > 0 {
			add("buffer", "warning", fmt.Sprintf("%d telemetry items dropped", ag.Stats.Dropped))
		}
	}
	if ag.ConfigVersion != ag.AppliedConfig {
		add("config", "warning", fmt.Sprintf("agent applied config v%d, latest is v%d", ag.AppliedConfig, ag.ConfigVersion))
	}
	if ag.CredentialExpiresAt != nil && time.Until(*ag.CredentialExpiresAt) < 7*24*time.Hour {
		add("credential", "warning", "agent credential expires within 7 days")
	}
	return c.JSON(http.StatusOK, d)
}

func splitTypes(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}
