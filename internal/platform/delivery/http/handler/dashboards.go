package handler

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ListDashboards handles GET /api/v1/dashboards.
func (h *Handler) ListDashboards(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Dashboards.List(c.Request().Context(), scope)
	if out == nil {
		out = []contract.Dashboard{}
	}
	return response.OK(c, out, err)
}

// GetDashboard handles GET /api/v1/dashboards/:id (ID or UID).
func (h *Handler) GetDashboard(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Dashboards.Get(c.Request().Context(), scope, c.Param("id"))
	return response.OK(c, out, err)
}

// CreateDashboard handles POST /api/v1/dashboards.
func (h *Handler) CreateDashboard(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.Dashboard
	if err := bindJSON(c, &in, 4<<20); err != nil {
		return response.Error(c, err)
	}
	out, err := h.Dashboards.Create(c.Request().Context(), scope, in)
	return response.Created(c, out, err)
}

// UpdateDashboard handles PUT /api/v1/dashboards/:id.
func (h *Handler) UpdateDashboard(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.Dashboard
	if err := bindJSON(c, &in, 4<<20); err != nil {
		return response.Error(c, err)
	}
	out, err := h.Dashboards.Update(c.Request().Context(), scope, c.Param("id"), in)
	return response.OK(c, out, err)
}

// DeleteDashboard handles DELETE /api/v1/dashboards/:id.
func (h *Handler) DeleteDashboard(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	if err := h.Dashboards.Delete(c.Request().Context(), scope, c.Param("id")); err != nil {
		return response.Error(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// ExportDashboard handles GET /api/v1/dashboards/:id/export.
func (h *Handler) ExportDashboard(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Dashboards.Export(c.Request().Context(), scope, c.Param("id"))
	return response.OK(c, out, err)
}

// ApplyDashboard handles POST /api/v1/dashboards/apply (upsert by UID).
func (h *Handler) ApplyDashboard(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.DashboardDocument
	if err := bindJSON(c, &in, 4<<20); err != nil {
		return response.Error(c, err)
	}
	out, created, err := h.Dashboards.Apply(c.Request().Context(), scope, in)
	if err != nil {
		return response.Error(c, err)
	}
	if created {
		return c.JSON(http.StatusCreated, out)
	}
	return c.JSON(http.StatusOK, out)
}

// ImportGrafana handles POST /api/v1/dashboards/import/grafana.
func (h *Handler) ImportGrafana(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.GrafanaImportRequest
	if err := bindJSON(c, &in, 8<<20); err != nil {
		return response.Error(c, err)
	}
	if in.ProjectID != "" {
		pid, err := request.ProjectFromParam(c, h.Store, in.ProjectID)
		if err != nil {
			return response.Error(c, err)
		}
		in.ProjectID = pid
	}
	out, err := h.Dashboards.ImportGrafana(c.Request().Context(), scope, in)
	return response.Created(c, out, err)
}

// ListSavedQueries handles GET /api/v1/saved-queries?kind=.
func (h *Handler) ListSavedQueries(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Dashboards.ListQueries(c.Request().Context(), scope, c.QueryParam("kind"))
	if out == nil {
		out = []contract.SavedQuery{}
	}
	return response.OK(c, out, err)
}

// CreateSavedQuery handles POST /api/v1/saved-queries.
func (h *Handler) CreateSavedQuery(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.SavedQuery
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Dashboards.CreateQuery(c.Request().Context(), scope, in)
	return response.Created(c, out, err)
}

// UpdateSavedQuery handles PUT /api/v1/saved-queries/:id.
func (h *Handler) UpdateSavedQuery(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.SavedQuery
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Dashboards.UpdateQuery(c.Request().Context(), scope, c.Param("id"), in)
	return response.OK(c, out, err)
}

// DeleteSavedQuery handles DELETE /api/v1/saved-queries/:id.
func (h *Handler) DeleteSavedQuery(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	if err := h.Dashboards.DeleteQuery(c.Request().Context(), scope, c.Param("id")); err != nil {
		return response.Error(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// LabelValues handles GET /api/v1/metrics/labels/:label/values?match[]=…
// (dashboard variables).
func (h *Handler) LabelValues(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	start, end, err := since(c, 6*time.Hour)
	if err != nil {
		return response.Error(c, err)
	}
	match := c.QueryParams()["match[]"]
	if m := strings.TrimSpace(c.QueryParam("match")); m != "" {
		match = append(match, m)
	}
	out, err := h.Telemetry.LabelValues(c.Request().Context(), scope, c.Param("label"), match, start, end)
	if out == nil {
		out = []string{}
	}
	return response.OK(c, out, err)
}
