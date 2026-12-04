package handler

import (
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ListAlerts handles GET /api/v1/alerts?state=active|all.
func (h *Handler) ListAlerts(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Alerts.ListAlerts(c.Request().Context(), scope.OrganizationID, scope.ProjectID, c.QueryParam("state") != "all")
	return response.OK(c, out, err)
}

// GetAlert handles GET /api/v1/alerts/:id.
func (h *Handler) GetAlert(c echo.Context) error {
	out, err := h.Alerts.GetAlert(c.Request().Context(), c.Param("id"))
	return response.OK(c, out, err)
}

// SilenceAlert handles POST /api/v1/alerts/:id/silence.
func (h *Handler) SilenceAlert(c echo.Context) error {
	var in struct {
		Duration string `json:"duration"`
		Comment  string `json:"comment"`
	}
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	if in.Duration == "" {
		in.Duration = "1h"
	}
	d, err := request.ParseDuration(in.Duration)
	if err != nil || d <= 0 || d > 30*24*time.Hour {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Alerts.SilenceAlert(c.Request().Context(), c.Param("id"), d, in.Comment)
	return response.Created(c, out, err)
}

// Incidents handles GET /api/v1/incidents.
func (h *Handler) Incidents(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Alerts.Events(c.Request().Context(), scope.OrganizationID, scope.ProjectID, request.Int(c, "limit", 100))
	return response.OK(c, out, err)
}

// ListRules handles GET /api/v1/alert-rules.
func (h *Handler) ListRules(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Alerts.ListRules(c.Request().Context(), scope.OrganizationID, scope.ProjectID)
	return response.OK(c, out, err)
}

// CreateRule handles POST /api/v1/alert-rules.
func (h *Handler) CreateRule(c echo.Context) error {
	var in contract.AlertRule
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Alerts.CreateRule(c.Request().Context(), in)
	return response.Created(c, out, err)
}

// UpdateRule handles PUT /api/v1/alert-rules/:id.
func (h *Handler) UpdateRule(c echo.Context) error {
	var in contract.AlertRule
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Alerts.UpdateRule(c.Request().Context(), c.Param("id"), in)
	return response.OK(c, out, err)
}

// DeleteRule handles DELETE /api/v1/alert-rules/:id.
func (h *Handler) DeleteRule(c echo.Context) error {
	return response.NoContent(c, h.Alerts.DeleteRule(c.Request().Context(), c.Param("id")))
}

// ListSilences handles GET /api/v1/silences.
func (h *Handler) ListSilences(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Alerts.ListSilences(c.Request().Context(), scope.OrganizationID, scope.ProjectID)
	return response.OK(c, out, err)
}

// CreateSilence handles POST /api/v1/silences.
func (h *Handler) CreateSilence(c echo.Context) error {
	var in contract.Silence
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Alerts.CreateSilence(c.Request().Context(), in)
	return response.Created(c, out, err)
}

// DeleteSilence handles DELETE /api/v1/silences/:id.
func (h *Handler) DeleteSilence(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	return response.NoContent(c, h.Alerts.DeleteSilence(c.Request().Context(), scope.OrganizationID, c.Param("id")))
}

// ListChannels handles GET /api/v1/channels.
func (h *Handler) ListChannels(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Alerts.ListChannels(c.Request().Context(), scope.OrganizationID, scope.ProjectID)
	return response.OK(c, out, err)
}

// CreateChannel handles POST /api/v1/channels.
func (h *Handler) CreateChannel(c echo.Context) error {
	var in contract.NotificationChannel
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Alerts.CreateChannel(c.Request().Context(), in)
	return response.Created(c, out, err)
}

// DeleteChannel handles DELETE /api/v1/channels/:id.
func (h *Handler) DeleteChannel(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	return response.NoContent(c, h.Alerts.DeleteChannel(c.Request().Context(), scope.OrganizationID, c.Param("id")))
}
