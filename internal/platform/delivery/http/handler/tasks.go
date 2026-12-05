package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ServerTask handles POST /api/v1/servers/:id/tasks — runs an on-demand task
// (inspect, connections, firewall, …) on the server's agent. Write tasks
// require the infra:operate permission and are audited.
func (h *Handler) ServerTask(c echo.Context) error {
	var in contract.TaskRequest
	if err := c.Bind(&in); err != nil || in.Kind == "" {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Tasks.RunOnServer(c.Request().Context(), c.Param("id"), in)
	if err != nil {
		return response.Error(c, err)
	}
	return c.JSONBlob(http.StatusOK, out)
}

// ClusterCollector is one Kubernetes cluster collector agent.
type ClusterCollector struct {
	AgentID  string `json:"agent_id"`
	Hostname string `json:"hostname"`
	Status   string `json:"status"`
	Version  string `json:"version"`
}

// KubernetesCollectors handles GET /api/v1/kubernetes/collectors.
func (h *Handler) KubernetesCollectors(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	agents, err := h.Tasks.ClusterCollectors(c.Request().Context(), scope.OrganizationID, scope.ProjectID)
	if err != nil {
		return response.Error(c, err)
	}
	now := h.Now()
	out := make([]ClusterCollector, 0, len(agents))
	for _, a := range agents {
		out = append(out, ClusterCollector{AgentID: a.ID, Hostname: a.Hostname, Status: a.Status(now), Version: a.Version})
	}
	return c.JSON(http.StatusOK, out)
}

// KubernetesTask handles POST /api/v1/kubernetes/tasks?agent_id= — runs a
// Kubernetes task (list, get YAML, evict, apply, restart) on a cluster collector.
func (h *Handler) KubernetesTask(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.TaskRequest
	if err := c.Bind(&in); err != nil || in.Kind == "" {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Tasks.RunOnCluster(c.Request().Context(), scope.OrganizationID, scope.ProjectID, c.QueryParam("agent_id"), in)
	if err != nil {
		return response.Error(c, err)
	}
	return c.JSONBlob(http.StatusOK, out)
}
