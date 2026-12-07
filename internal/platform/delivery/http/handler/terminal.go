package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// TerminalOptions configure the terminal WebSocket.
type TerminalOptions struct {
	// OriginPatterns are the browser origins (host[:port] patterns) allowed
	// to open the WebSocket, usually the dashboard (http.cors_origins).
	OriginPatterns []string
	IdleTimeout    time.Duration // no keyboard input for this long closes the session (0 = never)
	MaxDuration    time.Duration // hard session limit (0 = none)
	Record         bool
}

// TerminalConfig handles GET /api/v1/terminal/config.
func (h *Handler) TerminalConfig(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]any{
		"enabled": h.Terminal.Enabled(), "recorded": h.TerminalOpts.Record,
		"idle_timeout_seconds": int(h.TerminalOpts.IdleTimeout.Seconds()), "max_duration_seconds": int(h.TerminalOpts.MaxDuration.Seconds()),
	})
}

// ListTerminalCredentials handles GET /api/v1/terminal/credentials.
func (h *Handler) ListTerminalCredentials(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Terminal.ListCredentials(c.Request().Context(), scope.OrganizationID)
	return response.OK(c, out, err)
}

// GetTerminalCredential handles GET /api/v1/servers/:id/terminal/credential.
func (h *Handler) GetTerminalCredential(c echo.Context) error {
	out, err := h.Terminal.GetCredential(c.Request().Context(), c.Param("id"))
	return response.OK(c, out, err)
}

// PutTerminalCredential handles PUT /api/v1/servers/:id/terminal/credential.
func (h *Handler) PutTerminalCredential(c echo.Context) error {
	var in contract.PutTerminalCredentialRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Terminal.PutCredential(c.Request().Context(), c.Param("id"), in)
	return response.OK(c, out, err)
}

// TestTerminalCredential handles POST /api/v1/servers/:id/terminal/credential/test.
func (h *Handler) TestTerminalCredential(c echo.Context) error {
	var in contract.PutTerminalCredentialRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Terminal.TestCredential(c.Request().Context(), c.Param("id"), in)
	return response.OK(c, out, err)
}

// DeleteTerminalCredential handles DELETE /api/v1/servers/:id/terminal/credential.
func (h *Handler) DeleteTerminalCredential(c echo.Context) error {
	return response.NoContent(c, h.Terminal.DeleteCredential(c.Request().Context(), c.Param("id")))
}

// OpenTerminal handles POST /api/v1/servers/:id/terminal/sessions — returns a
// single-use ticket for the terminal WebSocket.
func (h *Handler) OpenTerminal(c echo.Context) error {
	var in contract.OpenTerminalRequest
	_ = c.Bind(&in)
	out, err := h.Terminal.Open(c.Request().Context(), c.Param("id"), in)
	return response.Created(c, out, err)
}

// ListTerminalSessions handles GET /api/v1/terminal/sessions.
func (h *Handler) ListTerminalSessions(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	out, err := h.Terminal.ListSessions(c.Request().Context(), scope.OrganizationID, c.QueryParam("server_id"), limit)
	return response.OK(c, out, err)
}

// TerminalRecording handles GET /api/v1/terminal/sessions/:id/recording
// (asciicast v2).
func (h *Handler) TerminalRecording(c echo.Context) error {
	r, size, err := h.Terminal.Recording(c.Request().Context(), c.Param("id"))
	if err != nil {
		return response.Error(c, err)
	}
	defer r.Close()
	w := c.Response()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(echo.HeaderContentLength, strconv.FormatInt(size, 10))
	w.Header().Set(echo.HeaderContentDisposition, `attachment; filename="`+c.Param("id")+`.cast"`)
	return c.Stream(http.StatusOK, "application/x-asciicast", r)
}

// TerminalWS handles GET /api/v1/terminal/sessions/:id/ws?ticket= — the
// interactive terminal. It is authenticated by the single-use ticket (a
// browser WebSocket cannot send an Authorization header).
//
// Binary frames carry raw terminal bytes both ways; text frames carry
// contract.TerminalControl messages.
func (h *Handler) TerminalWS(c echo.Context) error {
	ws, err := websocket.Accept(c.Response(), c.Request(), &websocket.AcceptOptions{
		OriginPatterns:  h.TerminalOpts.OriginPatterns,
		CompressionMode: websocket.CompressionDisabled, // lowest latency for keystrokes
	})
	if err != nil {
		return nil // Accept already answered (bad origin / not a WebSocket)
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(1 << 20)

	ctx, cancel := context.WithCancel(c.Request().Context())
	defer cancel()
	sendCtl := func(m contract.TerminalControl) {
		b, _ := json.Marshal(m)
		wctx, wc := context.WithTimeout(ctx, 5*time.Second)
		_ = ws.Write(wctx, websocket.MessageText, b)
		wc()
	}

	live, err := h.Terminal.Attach(ctx, c.Param("id"), c.QueryParam("ticket"), c.RealIP())
	if err != nil {
		msg := err.Error()
		if code, _ := response.Status(err); code == http.StatusInternalServerError {
			h.Log.Error("terminal attach", zap.String("session_id", c.Param("id")), zap.Error(err))
			msg = "internal server error"
		}
		sendCtl(contract.TerminalControl{Type: contract.TerminalMsgError, Message: msg})
		_ = ws.Close(websocket.StatusPolicyViolation, "attach failed")
		return nil
	}
	sess := live.Session()
	sendCtl(contract.TerminalControl{Type: contract.TerminalMsgReady, Address: sess.Address, Username: sess.Username, Recorded: live.Recorded()})

	var lastInput atomic.Int64
	lastInput.Store(time.Now().UnixNano())

	// Remote output -> browser.
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		buf := make([]byte, 32<<10)
		for {
			n, rerr := live.Read(buf)
			if n > 0 {
				wctx, wc := context.WithTimeout(ctx, 30*time.Second)
				werr := ws.Write(wctx, websocket.MessageBinary, buf[:n])
				wc()
				if werr != nil {
					cancel()
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	// Browser input -> remote.
	go func() {
		defer cancel()
		for {
			typ, data, rerr := ws.Read(ctx)
			if rerr != nil {
				return
			}
			switch typ {
			case websocket.MessageBinary:
				lastInput.Store(time.Now().UnixNano())
				if _, werr := live.Write(data); werr != nil {
					return
				}
			case websocket.MessageText:
				var m contract.TerminalControl
				if json.Unmarshal(data, &m) != nil {
					continue
				}
				if m.Type == contract.TerminalMsgResize {
					_ = live.Resize(m.Cols, m.Rows)
				}
			}
		}
	}()

	exited := make(chan int, 1)
	go func() {
		code, _ := live.Wait()
		exited <- code
	}()

	ping := time.NewTicker(25 * time.Second) // keeps proxies from closing an idle connection
	defer ping.Stop()
	var deadline <-chan time.Time
	if h.TerminalOpts.MaxDuration > 0 {
		t := time.NewTimer(h.TerminalOpts.MaxDuration)
		defer t.Stop()
		deadline = t.C
	}
	end := func(reason string) {
		sendCtl(contract.TerminalControl{Type: contract.TerminalMsgError, Message: reason})
		live.Finish(nil, reason)
		_ = ws.Close(websocket.StatusNormalClosure, "closed")
	}
	for {
		select {
		case code := <-exited:
			select {
			case <-outDone: // deliver the last output before the exit notice
			case <-time.After(2 * time.Second):
			}
			sendCtl(contract.TerminalControl{Type: contract.TerminalMsgExit, Code: &code})
			live.Finish(&code, "")
			_ = ws.Close(websocket.StatusNormalClosure, "shell exited")
			return nil
		case <-ctx.Done():
			live.Finish(nil, "client disconnected")
			return nil
		case <-deadline:
			end("maximum session duration reached")
			return nil
		case <-ping.C:
			if idle := h.TerminalOpts.IdleTimeout; idle > 0 && time.Since(time.Unix(0, lastInput.Load())) > idle {
				end("session closed after " + idle.String() + " without input")
				return nil
			}
			go func() {
				pctx, pc := context.WithTimeout(ctx, 20*time.Second)
				defer pc()
				if err := ws.Ping(pctx); err != nil && !errors.Is(err, context.Canceled) {
					cancel()
				}
			}()
		}
	}
}
