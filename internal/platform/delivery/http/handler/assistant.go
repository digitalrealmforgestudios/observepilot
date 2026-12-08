package handler

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"

	assistantapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/assistant"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
)

// AssistantStatus handles GET /api/v1/assistant/status.
func (h *Handler) AssistantStatus(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]any{"enabled": h.Assistant.Enabled(), "model": h.Assistant.Model()})
}

// AssistantChat handles POST /api/v1/assistant/chat. Progress (tool calls,
// tool results) and the answer are streamed as Server-Sent Events.
func (h *Handler) AssistantChat(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	var in assistantapp.ChatRequest
	if err := bindJSON(c, &in, 1<<20); err != nil {
		return response.Error(c, err)
	}
	if !h.Assistant.Enabled() {
		return response.Error(c, assistantapp.ErrDisabled)
	}
	w := c.Response()
	w.Header().Set(echo.HeaderContentType, "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(ev port.AssistantEvent) {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", b)
		w.Flush()
	}
	if _, err := h.Assistant.Chat(c.Request().Context(), scope, in, send); err != nil {
		send(port.AssistantEvent{Type: "error", Text: err.Error()})
	}
	send(port.AssistantEvent{Type: "done"})
	return nil
}
