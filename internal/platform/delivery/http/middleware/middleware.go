// Package middleware contains HTTP middleware: request logging, user and
// agent authentication.
package middleware

import (
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	agentapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/ingest"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/ingestkey"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

const (
	agentKey  = "observepilot.agent"
	tenantKey = "observepilot.ingest.tenant"
)

// IngestKeyHeader carries an ingestion key (alternative to Authorization: Bearer).
const IngestKeyHeader = "X-ObservePilot-Ingest-Key"

// Logger logs each request with structured fields.
func Logger(log *zap.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			err := next(c)
			if err != nil {
				c.Error(err)
			}
			req, res := c.Request(), c.Response()
			if req.URL.Path == "/healthz" || req.URL.Path == "/readyz" {
				return nil
			}
			fields := []zap.Field{
				zap.String("method", req.Method), zap.String("path", c.Path()), zap.Int("status", res.Status),
				zap.Duration("latency", time.Since(start)), zap.String("request_id", res.Header().Get(echo.HeaderXRequestID)),
				zap.String("remote_ip", c.RealIP()),
			}
			switch {
			case res.Status >= 500:
				log.Error("request", fields...)
			case res.Status >= 400:
				log.Info("request", fields...)
			default:
				log.Debug("request", fields...)
			}
			return nil
		}
	}
}

func bearer(c echo.Context) string {
	h := c.Request().Header.Get(echo.HeaderAuthorization)
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// User authenticates human users with Keycloak access tokens.
func User(svc *auth.Service) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			tok := bearer(c)
			if tok == "" {
				// EventSource cannot set headers; allow access_token for SSE endpoints only.
				if strings.HasSuffix(c.Path(), "/stream") {
					tok = c.QueryParam("access_token")
				}
			}
			if tok == "" {
				return response.Error(c, domain.ErrUnauthorized)
			}
			p, err := svc.Authenticate(c.Request().Context(), tok)
			if err != nil {
				return response.Error(c, err)
			}
			ctx := auth.WithPrincipal(c.Request().Context(), p)
			ctx = audit.WithActor(ctx, audit.Actor{ID: firstNonEmpty(p.User.Email, p.User.ID), Type: "user"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// Agent authenticates agents with their dedicated credential.
func Agent(svc *agentapp.Service) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			a, err := svc.Authenticate(c.Request().Context(), c.Request().Header.Get(contract.HeaderAgentID), bearer(c))
			if err != nil {
				return response.Error(c, err)
			}
			c.Set(agentKey, a)
			ctx := audit.WithActor(c.Request().Context(), audit.Actor{ID: a.ID, Type: "agent"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// Ingest authenticates the data plane: an agent (agent ID header + agent
// credential) or an application with a project ingestion key
// ("Authorization: Bearer opk_…" or the X-ObservePilot-Ingest-Key header).
func Ingest(agents *agentapp.Service, keys *ingest.KeyCache) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			tok := bearer(c)
			if k := strings.TrimSpace(c.Request().Header.Get(IngestKeyHeader)); k != "" {
				tok = k
			}
			if ingestkey.IsKey(tok) && c.Request().Header.Get(contract.HeaderAgentID) == "" {
				t, err := keys.Authenticate(c.Request().Context(), tok)
				if err != nil {
					return response.Error(c, err)
				}
				c.Set(tenantKey, t)
				ctx := audit.WithActor(c.Request().Context(), audit.Actor{ID: t.KeyID, Type: "ingest_key"})
				c.SetRequest(c.Request().WithContext(ctx))
				return next(c)
			}
			a, err := agents.Authenticate(c.Request().Context(), c.Request().Header.Get(contract.HeaderAgentID), tok)
			if err != nil {
				return response.Error(c, err)
			}
			c.Set(agentKey, a)
			c.Set(tenantKey, ingest.TenantFromAgent(a))
			ctx := audit.WithActor(c.Request().Context(), audit.Actor{ID: a.ID, Type: "agent"})
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

// TenantFrom returns the authenticated data-plane tenant.
func TenantFrom(c echo.Context) ingest.Tenant {
	t, _ := c.Get(tenantKey).(ingest.Tenant)
	return t
}

// AgentFrom returns the authenticated agent.
func AgentFrom(c echo.Context) agent.Agent {
	a, _ := c.Get(agentKey).(agent.Agent)
	return a
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
