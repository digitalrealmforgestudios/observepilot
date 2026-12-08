package handler

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/middleware"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/telemetry/otlpforward"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// readBody reads a (possibly gzip-compressed) bounded request body.
func readBody(c echo.Context, max int) ([]byte, error) {
	var r io.Reader = c.Request().Body
	if c.Request().Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid gzip body", domain.ErrInvalid)
		}
		defer zr.Close()
		r = zr
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, fmt.Errorf("%w: body too large", domain.ErrInvalid)
	}
	return b, nil
}

func bindJSON(c echo.Context, v any, max int) error {
	b, err := readBody(c, max)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%w: invalid JSON: %v", domain.ErrInvalid, err)
	}
	return nil
}

// Enroll handles POST /api/v1/agent/enroll (authenticated by the enrollment token).
func (h *Handler) Enroll(c echo.Context) error {
	var req contract.EnrollRequest
	if err := bindJSON(c, &req, 64<<10); err != nil {
		return response.Error(c, err)
	}
	resp, err := h.Agents.Enroll(c.Request().Context(), req)
	return response.Created(c, resp, err)
}

// Heartbeat handles POST /api/v1/agent/heartbeat.
func (h *Handler) Heartbeat(c echo.Context) error {
	var req contract.HeartbeatRequest
	if err := bindJSON(c, &req, 4<<20); err != nil {
		return response.Error(c, err)
	}
	resp, err := h.Agents.Heartbeat(c.Request().Context(), middleware.AgentFrom(c), req)
	return response.OK(c, resp, err)
}

// AgentConfig handles GET /api/v1/agent/config.
func (h *Handler) AgentConfig(c echo.Context) error {
	cfg, err := h.Agents.Config(c.Request().Context(), middleware.AgentFrom(c))
	return response.OK(c, cfg, err)
}

// AgentInventory handles POST /api/v1/agent/inventory.
func (h *Handler) AgentInventory(c echo.Context) error {
	var rep contract.InventoryReport
	if err := bindJSON(c, &rep, 128<<20); err != nil {
		return response.Error(c, err)
	}
	ack, err := h.Inventory.Ingest(c.Request().Context(), middleware.AgentFrom(c), rep)
	return response.OK(c, ack, err)
}

// AgentRotate handles POST /api/v1/agent/credential/rotate.
func (h *Handler) AgentRotate(c echo.Context) error {
	resp, err := h.Agents.RotateCredential(c.Request().Context(), middleware.AgentFrom(c))
	return response.OK(c, resp, err)
}

// AgentUpgrade handles GET /api/v1/agent/upgrade.
func (h *Handler) AgentUpgrade(c echo.Context) error {
	a := middleware.AgentFrom(c)
	info, err := h.Agents.UpgradeInfo(c.Request().Context(), a, c.QueryParam("os"), c.QueryParam("arch"))
	if err != nil {
		return response.Error(c, err)
	}
	if info == nil {
		return c.NoContent(http.StatusNoContent)
	}
	return c.JSON(http.StatusOK, info)
}

// OTLP handles POST /v1/{metrics,logs,traces} on the data-plane listener.
func (h *Handler) OTLP(signal string) echo.HandlerFunc {
	return func(c echo.Context) error {
		ct := strings.ToLower(strings.TrimSpace(strings.SplitN(c.Request().Header.Get(echo.HeaderContentType), ";", 2)[0]))
		isJSON := ct == "application/json"
		if ct != "" && ct != "application/x-protobuf" && ct != "application/protobuf" && !isJSON {
			return response.Error(c, fmt.Errorf("%w: content type must be application/x-protobuf or application/json (OTLP/HTTP)", domain.ErrInvalid))
		}
		body, err := readBody(c, h.Ingest.MaxBytes())
		if err != nil {
			return response.Error(c, err)
		}
		err = h.Ingest.IngestTenant(c.Request().Context(), middleware.TenantFrom(c), signal, body, isJSON)
		var ce *otlpforward.Error
		switch {
		case err == nil:
			if isJSON {
				return c.JSONBlob(http.StatusOK, []byte("{}"))
			}
			// Empty ExportXServiceResponse (protobuf) is a zero-length body.
			return c.Blob(http.StatusOK, "application/x-protobuf", nil)
		case errors.As(err, &ce):
			if ce.Status == http.StatusTooManyRequests || ce.Status >= 500 {
				return c.JSON(http.StatusServiceUnavailable, contract.ErrorResponse{Error: "collector_unavailable", Message: ce.Message})
			}
			return c.JSON(http.StatusBadRequest, contract.ErrorResponse{Error: "rejected", Message: ce.Message})
		case errors.Is(err, domain.ErrInvalid), errors.Is(err, domain.ErrQuota), errors.Is(err, domain.ErrUnauthorized):
			return response.Error(c, err)
		default:
			// Collector unreachable: tell the agent to retry (it keeps data queued).
			return c.JSON(http.StatusServiceUnavailable, contract.ErrorResponse{Error: "unavailable", Message: err.Error()})
		}
	}
}
