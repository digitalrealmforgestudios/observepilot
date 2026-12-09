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

// ClusterCollector is one agent connected to the Kubernetes API: a host
// agent with Kubernetes credentials or an in-cluster collector.
type ClusterCollector struct {
	AgentID     string `json:"agent_id"`
	Hostname    string `json:"hostname"`
	Status      string `json:"status"`
	Version     string `json:"version"`
	Mode        string `json:"mode"`
	ClusterName string `json:"cluster_name,omitempty"`
	ClusterUID  string `json:"cluster_uid,omitempty"`
	Actions     bool   `json:"actions"` // Kubernetes write actions enabled on the agent
	Secrets     bool   `json:"secrets"` // Secret access enabled on the agent
}

// KubernetesCollectors handles GET /api/v1/kubernetes/collectors — every
// agent that can serve Kubernetes tasks (YAML, logs, actions).
func (h *Handler) KubernetesCollectors(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	agents, err := h.Tasks.K8sAgents(c.Request().Context(), scope.OrganizationID, scope.ProjectID)
	if err != nil {
		return response.Error(c, err)
	}
	now := h.Now()
	out := make([]ClusterCollector, 0, len(agents))
	for _, k := range agents {
		a := k.Agent
		out = append(out, ClusterCollector{AgentID: a.ID, Hostname: a.Hostname, Status: a.Status(now), Version: a.Version, Mode: a.Mode,
			ClusterName: k.ClusterName, ClusterUID: k.ClusterUID, Actions: k.Actions, Secrets: k.Secrets})
	}
	return c.JSON(http.StatusOK, out)
}

// KubernetesTask handles POST /api/v1/kubernetes/tasks?agent_id=&cluster= —
// runs a Kubernetes task (list, YAML, logs, apply, delete, scale, evict,
// restart, node and CronJob operations) on an agent connected to the cluster.
func (h *Handler) KubernetesTask(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.TaskRequest
	if err := c.Bind(&in); err != nil || in.Kind == "" {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Tasks.RunOnCluster(c.Request().Context(), scope.OrganizationID, scope.ProjectID, c.QueryParam("agent_id"), c.QueryParam("cluster"), in)
	if err != nil {
		return response.Error(c, err)
	}
	return c.JSONBlob(http.StatusOK, out)
}
