package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/apm"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func (h *Handler) apmWindow(c echo.Context) (apm.Window, error) {
	start, end, err := since(c, time.Hour)
	return apm.Window{Start: start, End: end}, err
}

// APMEndpoints handles GET /api/v1/apm/endpoints.
func (h *Handler) APMEndpoints(c echo.Context) error {
	return c.JSON(http.StatusOK, h.APM.Endpoints())
}

// APMSettings handles GET /api/v1/apm/settings.
func (h *Handler) APMSettings(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Settings(c.Request().Context(), scope)
	return response.OK(c, out, err)
}

// PutAPMSettings handles PUT /api/v1/apm/settings.
func (h *Handler) PutAPMSettings(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.APMSettings
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.APM.PutSettings(c.Request().Context(), scope, in)
	return response.OK(c, out, err)
}

// APMServices handles GET /api/v1/apm/services.
func (h *Handler) APMServices(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Services(c.Request().Context(), scope, w, c.QueryParam("env"))
	if out == nil {
		out = []contract.APMService{}
	}
	return response.OK(c, out, err)
}

// APMServiceSeries handles GET /api/v1/apm/services/:service/series.
func (h *Handler) APMServiceSeries(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.ServiceSeries(c.Request().Context(), scope, c.Param("service"), c.QueryParam("operation"), c.QueryParam("entry") != "false", w)
	return response.OK(c, out, err)
}

// APMOperations handles GET /api/v1/apm/services/:service/operations.
func (h *Handler) APMOperations(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Operations(c.Request().Context(), scope, c.Param("service"), c.QueryParam("entry") != "false", w)
	if out == nil {
		out = []contract.APMOperation{}
	}
	return response.OK(c, out, err)
}

// APMDependencies handles GET /api/v1/apm/services/:service/dependencies.
func (h *Handler) APMDependencies(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Dependencies(c.Request().Context(), scope, c.Param("service"), w)
	if out == nil {
		out = []contract.APMDependency{}
	}
	return response.OK(c, out, err)
}

// APMServiceMap handles GET /api/v1/apm/service-map.
func (h *Handler) APMServiceMap(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.ServiceMap(c.Request().Context(), scope, w, c.QueryParam("env"))
	return response.OK(c, out, err)
}

// APMExceptions handles GET /api/v1/apm/exceptions.
func (h *Handler) APMExceptions(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Exceptions(c.Request().Context(), scope, c.QueryParam("service"), w)
	if out == nil {
		out = []contract.APMException{}
	}
	return response.OK(c, out, err)
}

// SearchTraces handles POST /api/v1/apm/traces/search.
func (h *Handler) SearchTraces(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in contract.TraceSearchRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	if in.Start.IsZero() && in.End.IsZero() {
		w, err := h.apmWindow(c)
		if err != nil {
			return response.Error(c, err)
		}
		in.Start, in.End = w.Start, w.End
	}
	out, err := h.APM.SearchTraces(c.Request().Context(), scope, in)
	return response.OK(c, out, err)
}

// GetTrace handles GET /api/v1/apm/traces/:id.
func (h *Handler) GetTrace(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Trace(c.Request().Context(), scope, c.Param("id"))
	return response.OK(c, out, err)
}

// TraceLogs handles GET /api/v1/apm/traces/:id/logs.
func (h *Handler) TraceLogs(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	start, err := request.Time(c, "start")
	if err != nil {
		return response.Error(c, err)
	}
	end, err := request.Time(c, "end")
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.TraceLogs(c.Request().Context(), scope, c.Param("id"), start, end)
	if out == nil {
		out = []contract.LogEntry{}
	}
	return response.OK(c, out, err)
}

// TraceAttributes handles GET /api/v1/apm/attributes?scope=span.
func (h *Handler) TraceAttributes(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.Attributes(c.Request().Context(), scope, c.QueryParam("scope"), w)
	if out == nil {
		out = []string{}
	}
	return response.OK(c, out, err)
}

// TraceAttributeValues handles GET /api/v1/apm/attributes/values?attr=resource.service.name.
func (h *Handler) TraceAttributeValues(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	w, err := h.apmWindow(c)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.APM.AttributeValues(c.Request().Context(), scope, strings.TrimSpace(c.QueryParam("attr")), w)
	if out == nil {
		out = []string{}
	}
	return response.OK(c, out, err)
}

func domainInvalid(msg string) error { return fmt.Errorf("%w: %s", domain.ErrInvalid, msg) }

// --- ingestion keys --------------------------------------------------------------------

// ListIngestKeys handles GET /api/v1/ingest-keys.
func (h *Handler) ListIngestKeys(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.IngestKeys.List(c.Request().Context(), scope)
	if out == nil {
		out = []contract.IngestKey{}
	}
	return response.OK(c, out, err)
}

// CreateIngestKey handles POST /api/v1/ingest-keys.
func (h *Handler) CreateIngestKey(c echo.Context) error {
	var in contract.CreateIngestKeyRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	if in.ProjectID == "" {
		in.ProjectID = c.QueryParam("project")
	}
	if in.ProjectID == "" {
		return response.Error(c, domainInvalid("project_id required"))
	}
	pid, err := request.ProjectFromParam(c, h.Store, in.ProjectID)
	if err != nil {
		return response.Error(c, err)
	}
	in.ProjectID = pid
	var ttl time.Duration
	if in.TTL != "" {
		if ttl, err = request.ParseDuration(in.TTL); err != nil {
			return response.Error(c, err)
		}
	}
	out, err := h.IngestKeys.Create(c.Request().Context(), in, ttl)
	return response.Created(c, out, err)
}

// RevokeIngestKey handles DELETE /api/v1/ingest-keys/:id.
func (h *Handler) RevokeIngestKey(c echo.Context) error {
	if err := h.IngestKeys.Revoke(c.Request().Context(), c.Param("id")); err != nil {
		return response.Error(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
