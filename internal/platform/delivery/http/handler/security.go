package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/middleware"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// AgentSecurity handles POST /api/v1/agent/security (agent credential).
func (h *Handler) AgentSecurity(c echo.Context) error {
	var in contract.SecurityReport
	if err := bindJSON(c, &in, 8<<20); err != nil {
		return response.Error(c, err)
	}
	if err := h.Security.Ingest(c.Request().Context(), middleware.AgentFrom(c), in); err != nil {
		return response.Error(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// SecuritySummary handles GET /api/v1/security/summary.
func (h *Handler) SecuritySummary(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Security.Summary(c.Request().Context(), scope)
	return response.OK(c, out, err)
}

// SecurityServers handles GET /api/v1/security/servers.
func (h *Handler) SecurityServers(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Security.Servers(c.Request().Context(), scope)
	if out == nil {
		out = []contract.SecurityServer{}
	}
	return response.OK(c, out, err)
}

// SecurityServer handles GET /api/v1/security/servers/:id.
func (h *Handler) SecurityServer(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Security.Server(c.Request().Context(), scope, c.Param("id"))
	return response.OK(c, out, err)
}

// SecurityFindings handles GET /api/v1/security/findings?severity=.
func (h *Handler) SecurityFindings(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Security.Findings(c.Request().Context(), scope, c.QueryParam("severity"))
	if out == nil {
		out = []contract.SecurityFinding{}
	}
	return response.OK(c, out, err)
}

// SecurityVulnerabilities handles GET /api/v1/security/vulnerabilities?severity=.
func (h *Handler) SecurityVulnerabilities(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Security.Vulnerabilities(c.Request().Context(), scope, c.QueryParam("severity"))
	if out == nil {
		out = []contract.ServerVulnerability{}
	}
	return response.OK(c, out, err)
}
