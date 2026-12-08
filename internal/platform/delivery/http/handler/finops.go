package handler

import (
	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// FinOpsSettings handles GET /api/v1/finops/settings.
func (h *Handler) FinOpsSettings(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.FinOps.Settings(c.Request().Context(), scope)
	return response.OK(c, out, err)
}

// PutFinOpsSettings handles PUT /api/v1/finops/settings.
func (h *Handler) PutFinOpsSettings(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.FinOpsSettings
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.FinOps.PutSettings(c.Request().Context(), scope, in)
	return response.OK(c, out, err)
}

// FinOpsSummary handles GET /api/v1/finops/summary.
func (h *Handler) FinOpsSummary(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.FinOps.Summary(c.Request().Context(), scope)
	return response.OK(c, out, err)
}

// FinOpsRightsizing handles GET /api/v1/finops/rightsizing?window=7d.
func (h *Handler) FinOpsRightsizing(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.FinOps.Rightsizing(c.Request().Context(), scope, c.QueryParam("window"))
	if out == nil {
		out = []contract.RightsizingRecommendation{}
	}
	return response.OK(c, out, err)
}

// FinOpsIdle handles GET /api/v1/finops/idle?window=7d.
func (h *Handler) FinOpsIdle(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.FinOps.Idle(c.Request().Context(), scope, c.QueryParam("window"))
	if out == nil {
		out = []contract.IdleResource{}
	}
	return response.OK(c, out, err)
}

// FinOpsNodes handles GET /api/v1/finops/nodes.
func (h *Handler) FinOpsNodes(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.FinOps.Nodes(c.Request().Context(), scope)
	if out == nil {
		out = []contract.NodeEfficiency{}
	}
	return response.OK(c, out, err)
}

// FinOpsCosts handles GET /api/v1/finops/costs?group_by=namespace&window=7d.
func (h *Handler) FinOpsCosts(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.FinOps.Costs(c.Request().Context(), scope, c.QueryParam("group_by"), c.QueryParam("window"))
	if out == nil {
		out = []contract.CostAllocation{}
	}
	return response.OK(c, out, err)
}
