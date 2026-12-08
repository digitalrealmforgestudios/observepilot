// Package http wires the Platform API routes. The control plane (REST for
// CLI, dashboard and agent management) and the data plane (OTLP ingestion)
// are served by separate Echo instances on separate listeners.
package http

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/handler"
	mw "github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/middleware"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Options configure the routers.
type Options struct {
	CORSOrigins []string
	StaticDir   string // serves install-agent.sh and agent release artifacts
}

func base(log *zap.Logger) *echo.Echo {
	e := echo.New()
	e.HideBanner, e.HidePort = true, true
	e.HTTPErrorHandler = func(err error, c echo.Context) {
		if c.Response().Committed {
			return
		}
		_ = response.Error(c, err)
	}
	e.Use(echomw.RequestID())
	e.Use(mw.Logger(log))
	e.Use(echomw.RecoverWithConfig(echomw.RecoverConfig{LogErrorFunc: func(c echo.Context, err error, stack []byte) error {
		log.Error("panic in handler", zap.Error(err), zap.ByteString("stack", stack))
		return err
	}}))
	e.Use(echomw.SecureWithConfig(echomw.SecureConfig{XSSProtection: "", ContentTypeNosniff: "nosniff", XFrameOptions: "DENY", HSTSMaxAge: 31536000}))
	return e
}

// NewControlPlane builds the control-plane API.
func NewControlPlane(h *handler.Handler, log *zap.Logger, o Options) *echo.Echo {
	e := base(log)
	if len(o.CORSOrigins) > 0 {
		e.Use(echomw.CORSWithConfig(echomw.CORSConfig{AllowOrigins: o.CORSOrigins, AllowCredentials: true,
			AllowHeaders: []string{echo.HeaderAuthorization, echo.HeaderContentType}}))
	}
	e.Use(echomw.BodyLimit("130M"))

	e.GET("/healthz", h.Healthz)
	e.GET("/readyz", h.Readyz)
	if o.StaticDir != "" {
		e.GET("/install-agent.sh", func(c echo.Context) error {
			return c.File(filepath.Join(o.StaticDir, "install-agent.sh"))
		})
		if st, err := os.Stat(filepath.Join(o.StaticDir, "releases")); err == nil && st.IsDir() {
			e.Static("/releases", filepath.Join(o.StaticDir, "releases"))
		}
	}

	v1 := e.Group("/api/v1")
	v1.GET("/auth/config", h.AuthConfig)

	// Agent API: outbound connections from monitored servers only.
	v1.POST("/agent/enroll", h.Enroll)
	ag := v1.Group("/agent", mw.Agent(h.Agents))
	ag.POST("/heartbeat", h.Heartbeat)
	ag.GET("/config", h.AgentConfig)
	ag.POST("/inventory", h.AgentInventory)
	ag.POST("/credential/rotate", h.AgentRotate)
	ag.GET("/upgrade", h.AgentUpgrade)
	ag.POST("/security", h.AgentSecurity)

	// Web terminal WebSocket: authenticated by a single-use ticket issued by
	// POST /servers/:id/terminal/sessions (browsers cannot send headers).
	v1.GET("/terminal/sessions/:id/ws", h.TerminalWS)

	// Human API (Keycloak OIDC).
	u := v1.Group("", mw.User(h.Auth))
	u.GET("/me", h.Me)
	u.GET("/organizations", h.ListOrganizations)
	u.POST("/organizations", h.CreateOrganization)
	u.GET("/organizations/:org/members", h.ListMembers)
	u.POST("/organizations/:org/members", h.AddMember)
	u.PUT("/organizations/:org/quota", h.UpdateQuota)
	u.GET("/organizations/:org/projects", h.ListProjects)
	u.POST("/organizations/:org/projects", h.CreateProject)

	u.GET("/overview", h.Overview)

	u.GET("/servers", h.ListServers)
	u.GET("/servers/:id", h.GetServer)
	u.DELETE("/servers/:id", h.DeleteServer)
	u.GET("/servers/:id/resources", h.ServerResources)
	u.GET("/servers/:id/metrics", h.ServerMetrics)
	u.POST("/servers/:id/tasks", h.ServerTask)
	u.GET("/servers/:id/terminal/credential", h.GetTerminalCredential)
	u.PUT("/servers/:id/terminal/credential", h.PutTerminalCredential)
	u.DELETE("/servers/:id/terminal/credential", h.DeleteTerminalCredential)
	u.POST("/servers/:id/terminal/credential/test", h.TestTerminalCredential)
	u.POST("/servers/:id/terminal/sessions", h.OpenTerminal)
	u.GET("/terminal/config", h.TerminalConfig)
	u.GET("/terminal/credentials", h.ListTerminalCredentials)
	u.GET("/terminal/sessions", h.ListTerminalSessions)
	u.GET("/terminal/sessions/:id/recording", h.TerminalRecording)
	u.GET("/resources", h.ListResources)
	u.GET("/resources/:id", h.GetResource)

	u.GET("/docker/engines", h.ResourcesByType(contract.ResourceDockerEngine))
	u.GET("/docker/containers", h.ResourcesByType(contract.ResourceContainer))
	u.GET("/docker/containers/:id/stats", h.ContainerStats)
	u.GET("/docker/images", h.ResourcesByType(contract.ResourceImage))
	u.GET("/docker/volumes", h.ResourcesByType(contract.ResourceDockerVolume))
	u.GET("/docker/networks", h.ResourcesByType(contract.ResourceDockerNetwork))
	u.GET("/docker/compose", h.ResourcesByType(contract.ResourceComposeProject))

	u.GET("/kubernetes/clusters", h.ResourcesByType(contract.ResourceK8sCluster))
	u.GET("/kubernetes/collectors", h.KubernetesCollectors)
	u.POST("/kubernetes/tasks", h.KubernetesTask)
	u.GET("/kubernetes/nodes", h.ResourcesByType(contract.ResourceK8sNode))
	u.GET("/kubernetes/namespaces", h.ResourcesByType(contract.ResourceK8sNamespace))
	u.GET("/kubernetes/pods", h.ResourcesByType(contract.ResourceK8sPod))
	u.GET("/kubernetes/workloads", h.ResourcesByType(contract.ResourceK8sDeployment, contract.ResourceK8sStatefulSet, contract.ResourceK8sDaemonSet, contract.ResourceK8sJob))
	u.GET("/kubernetes/deployments", h.ResourcesByType(contract.ResourceK8sDeployment))

	u.POST("/metrics/query", h.QueryMetrics)
	u.GET("/metrics/top", h.TopMetrics)
	u.GET("/logs", h.QueryLogs)
	u.GET("/logs/stream", h.StreamLogs)
	u.GET("/logs/patterns", h.LogPatterns)
	u.POST("/logs/metrics", h.LogMetrics)

	u.GET("/alerts", h.ListAlerts)
	u.GET("/alerts/:id", h.GetAlert)
	u.POST("/alerts/:id/silence", h.SilenceAlert)
	u.GET("/incidents", h.Incidents)
	u.GET("/alert-rules", h.ListRules)
	u.POST("/alert-rules", h.CreateRule)
	u.PUT("/alert-rules/:id", h.UpdateRule)
	u.DELETE("/alert-rules/:id", h.DeleteRule)
	u.GET("/silences", h.ListSilences)
	u.POST("/silences", h.CreateSilence)
	u.DELETE("/silences/:id", h.DeleteSilence)
	u.GET("/channels", h.ListChannels)
	u.POST("/channels", h.CreateChannel)
	u.DELETE("/channels/:id", h.DeleteChannel)

	u.GET("/agents", h.ListAgents)
	u.GET("/agents/:id", h.GetAgent)
	u.DELETE("/agents/:id", h.RevokeAgent)
	u.POST("/agents/:id/rotate", h.RotateAgent)
	u.PUT("/agents/:id/version", h.SetAgentVersion)
	u.GET("/projects/:project/agent-config", h.GetAgentConfigDoc)
	u.PUT("/projects/:project/agent-config", h.PutAgentConfigDoc)
	u.POST("/enrollment-tokens", h.CreateEnrollmentToken)
	u.GET("/enrollment-tokens", h.ListEnrollmentTokens)
	u.DELETE("/enrollment-tokens/:id", h.RevokeEnrollmentToken)

	// APM / distributed tracing.
	u.GET("/apm/endpoints", h.APMEndpoints)
	u.GET("/apm/settings", h.APMSettings)
	u.PUT("/apm/settings", h.PutAPMSettings)
	u.GET("/apm/services", h.APMServices)
	u.GET("/apm/services/:service/series", h.APMServiceSeries)
	u.GET("/apm/services/:service/operations", h.APMOperations)
	u.GET("/apm/services/:service/dependencies", h.APMDependencies)
	u.GET("/apm/service-map", h.APMServiceMap)
	u.GET("/apm/exceptions", h.APMExceptions)
	u.POST("/apm/traces/search", h.SearchTraces)
	u.GET("/apm/traces/:id", h.GetTrace)
	u.GET("/apm/traces/:id/logs", h.TraceLogs)
	u.GET("/apm/attributes", h.TraceAttributes)
	u.GET("/apm/attributes/values", h.TraceAttributeValues)
	// Custom dashboards, dashboard-as-code and saved queries.
	u.GET("/dashboards", h.ListDashboards)
	u.POST("/dashboards", h.CreateDashboard)
	u.POST("/dashboards/apply", h.ApplyDashboard)
	u.POST("/dashboards/import/grafana", h.ImportGrafana)
	u.GET("/dashboards/:id", h.GetDashboard)
	u.PUT("/dashboards/:id", h.UpdateDashboard)
	u.DELETE("/dashboards/:id", h.DeleteDashboard)
	u.GET("/dashboards/:id/export", h.ExportDashboard)
	u.GET("/saved-queries", h.ListSavedQueries)
	u.POST("/saved-queries", h.CreateSavedQuery)
	u.PUT("/saved-queries/:id", h.UpdateSavedQuery)
	u.DELETE("/saved-queries/:id", h.DeleteSavedQuery)
	u.GET("/metrics/labels/:label/values", h.LabelValues)

	// Security posture.
	u.GET("/security/summary", h.SecuritySummary)
	u.GET("/security/servers", h.SecurityServers)
	u.GET("/security/servers/:id", h.SecurityServer)
	u.GET("/security/findings", h.SecurityFindings)
	u.GET("/security/vulnerabilities", h.SecurityVulnerabilities)

	// FinOps: Kubernetes rightsizing, idle resources, node efficiency, costs.
	u.GET("/finops/settings", h.FinOpsSettings)
	u.PUT("/finops/settings", h.PutFinOpsSettings)
	u.GET("/finops/summary", h.FinOpsSummary)
	u.GET("/finops/rightsizing", h.FinOpsRightsizing)
	u.GET("/finops/idle", h.FinOpsIdle)
	u.GET("/finops/nodes", h.FinOpsNodes)
	u.GET("/finops/costs", h.FinOpsCosts)

	// AI assistant (read-only tools in the caller's scope).
	u.GET("/assistant/status", h.AssistantStatus)
	u.POST("/assistant/chat", h.AssistantChat)

	u.GET("/ingest-keys", h.ListIngestKeys)
	u.POST("/ingest-keys", h.CreateIngestKey)
	u.DELETE("/ingest-keys/:id", h.RevokeIngestKey)

	u.GET("/audit", h.AuditLog)
	u.GET("/diagnose/server/:id", h.Diagnose)
	return e
}

// NewDataPlane builds the OTLP ingestion gateway (agents, and applications
// with a project ingestion key).
func NewDataPlane(h *handler.Handler, log *zap.Logger, corsOrigins []string) *echo.Echo {
	e := base(log)
	if len(corsOrigins) > 0 { // browser instrumentation (OTel web SDK) with an ingestion key
		e.Use(echomw.CORSWithConfig(echomw.CORSConfig{AllowOrigins: corsOrigins, AllowMethods: []string{http.MethodPost, http.MethodOptions},
			AllowHeaders: []string{echo.HeaderAuthorization, echo.HeaderContentType, echo.HeaderContentEncoding, mw.IngestKeyHeader}}))
	}
	e.GET("/healthz", h.Healthz)
	auth := mw.Ingest(h.Agents, h.Ingest.Keys())
	for _, prefix := range []string{"", "/otlp"} {
		g := e.Group(prefix+"/v1", auth)
		g.POST("/metrics", h.OTLP("metrics"))
		g.POST("/logs", h.OTLP("logs"))
		g.POST("/traces", h.OTLP("traces"))
	}
	e.Any("/*", func(c echo.Context) error { return c.NoContent(http.StatusNotFound) })
	return e
}
