package handler

import (
	"net/http"
	"sort"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/request"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/response"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Me handles GET /api/v1/me.
func (h *Handler) Me(c echo.Context) error {
	p, ok := auth.FromContext(c.Request().Context())
	if !ok {
		return response.Error(c, domain.ErrUnauthorized)
	}
	out := contract.WhoAmI{Subject: p.User.ID, Email: p.User.Email, Name: p.User.Name}
	for orgID, role := range p.Memberships {
		m := contract.Membership{OrganizationID: orgID, Role: string(role)}
		if o, err := h.Store.Orgs.Get(c.Request().Context(), orgID); err == nil {
			m.OrganizationSlug = o.Slug
		}
		out.Organizations = append(out.Organizations, m)
	}
	sort.Slice(out.Organizations, func(i, j int) bool {
		return out.Organizations[i].OrganizationSlug < out.Organizations[j].OrganizationSlug
	})
	return c.JSON(http.StatusOK, out)
}

// AuthConfig handles GET /api/v1/auth/config (public).
func (h *Handler) AuthConfig(c echo.Context) error { return c.JSON(http.StatusOK, h.AuthInfo) }

// ListOrganizations handles GET /api/v1/organizations.
func (h *Handler) ListOrganizations(c echo.Context) error {
	out, err := h.Orgs.ListForPrincipal(c.Request().Context())
	return response.OK(c, out, err)
}

// CreateOrganization handles POST /api/v1/organizations.
func (h *Handler) CreateOrganization(c echo.Context) error {
	var in struct{ Name, Slug string }
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Orgs.Create(c.Request().Context(), in.Name, in.Slug)
	return response.Created(c, out, err)
}

// ListMembers handles GET /api/v1/organizations/:org/members.
func (h *Handler) ListMembers(c echo.Context) error {
	ms, err := h.Orgs.Members(c.Request().Context(), c.Param("org"))
	if err != nil {
		return response.Error(c, err)
	}
	out := make([]map[string]any, 0, len(ms))
	for _, m := range ms {
		out = append(out, map[string]any{"user_id": m.UserID, "role": m.Role, "created_at": m.CreatedAt})
	}
	return c.JSON(http.StatusOK, out)
}

// AddMember handles POST /api/v1/organizations/:org/members.
func (h *Handler) AddMember(c echo.Context) error {
	var in struct {
		UserID string `json:"user_id"`
		Role   string `json:"role"`
	}
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	return response.NoContent(c, h.Orgs.AddMember(c.Request().Context(), c.Param("org"), in.UserID, organization.Role(in.Role)))
}

// UpdateQuota handles PUT /api/v1/organizations/:org/quota.
func (h *Handler) UpdateQuota(c echo.Context) error {
	var in struct {
		MaxServers    int `json:"max_servers"`
		IngestRPS     int `json:"ingest_rps"`
		RetentionDays int `json:"retention_days"`
	}
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	return response.NoContent(c, h.Orgs.UpdateQuota(c.Request().Context(), c.Param("org"),
		organization.Quota{MaxServers: in.MaxServers, IngestRPS: in.IngestRPS, RetentionDays: in.RetentionDays}))
}

// ListProjects handles GET /api/v1/organizations/:org/projects.
func (h *Handler) ListProjects(c echo.Context) error {
	out, err := h.Orgs.ListProjects(c.Request().Context(), c.Param("org"))
	return response.OK(c, out, err)
}

// CreateProject handles POST /api/v1/organizations/:org/projects.
func (h *Handler) CreateProject(c echo.Context) error {
	var in struct{ Name, Slug string }
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Orgs.CreateProject(c.Request().Context(), c.Param("org"), in.Name, in.Slug)
	return response.Created(c, out, err)
}

// --- enrollment tokens / agents ---------------------------------------------------------

// CreateEnrollmentToken handles POST /api/v1/enrollment-tokens.
func (h *Handler) CreateEnrollmentToken(c echo.Context) error {
	var in contract.CreateEnrollmentTokenRequest
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	if in.ProjectID == "" {
		scope, err := request.Scope(c, h.Store)
		if err != nil {
			return response.Error(c, err)
		}
		in.ProjectID = scope.ProjectID
		if in.ProjectID == "" {
			ps, err := h.Store.Projects.ListByOrg(c.Request().Context(), scope.OrganizationID)
			if err != nil || len(ps) == 0 {
				return response.Error(c, domain.ErrNotFound)
			}
			in.ProjectID = ps[0].ID
		}
	}
	out, err := h.Agents.CreateEnrollmentToken(c.Request().Context(), in)
	return response.Created(c, out, err)
}

// ListEnrollmentTokens handles GET /api/v1/enrollment-tokens?project=.
func (h *Handler) ListEnrollmentTokens(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	if scope.ProjectID == "" {
		return response.Error(c, domain.ErrInvalid)
	}
	out, err := h.Agents.ListEnrollmentTokens(c.Request().Context(), scope.ProjectID)
	return response.OK(c, out, err)
}

// RevokeEnrollmentToken handles DELETE /api/v1/enrollment-tokens/:id.
func (h *Handler) RevokeEnrollmentToken(c echo.Context) error {
	return response.NoContent(c, h.Agents.RevokeEnrollmentToken(c.Request().Context(), c.Param("id")))
}

// ListAgents handles GET /api/v1/agents.
func (h *Handler) ListAgents(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Agents.List(c.Request().Context(), scope.OrganizationID, scope.ProjectID)
	return response.OK(c, out, err)
}

// GetAgent handles GET /api/v1/agents/:id.
func (h *Handler) GetAgent(c echo.Context) error {
	out, err := h.Agents.Get(c.Request().Context(), c.Param("id"))
	return response.OK(c, out, err)
}

// RevokeAgent handles DELETE /api/v1/agents/:id.
func (h *Handler) RevokeAgent(c echo.Context) error {
	return response.NoContent(c, h.Agents.Revoke(c.Request().Context(), c.Param("id")))
}

// RotateAgent handles POST /api/v1/agents/:id/rotate.
func (h *Handler) RotateAgent(c echo.Context) error {
	return response.NoContent(c, h.Agents.RequestRotation(c.Request().Context(), c.Param("id")))
}

// SetAgentVersion handles PUT /api/v1/agents/:id/version.
func (h *Handler) SetAgentVersion(c echo.Context) error {
	var in struct {
		Version string `json:"version"`
	}
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	return response.NoContent(c, h.Agents.SetDesiredVersion(c.Request().Context(), c.Param("id"), in.Version))
}

// GetAgentConfigDoc handles GET /api/v1/projects/:project/agent-config[?agent=].
func (h *Handler) GetAgentConfigDoc(c echo.Context) error {
	pid, err := request.ProjectFromParam(c, h.Store, c.Param("project"))
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Agents.GetConfigDocument(c.Request().Context(), pid, c.QueryParam("agent"))
	return response.OK(c, out, err)
}

// PutAgentConfigDoc handles PUT /api/v1/projects/:project/agent-config[?agent=].
func (h *Handler) PutAgentConfigDoc(c echo.Context) error {
	var in contract.RemoteConfig
	if err := c.Bind(&in); err != nil {
		return response.Error(c, domain.ErrInvalid)
	}
	pid, err := request.ProjectFromParam(c, h.Store, c.Param("project"))
	if err != nil {
		return response.Error(c, err)
	}
	out, err := h.Agents.PutConfig(c.Request().Context(), pid, c.QueryParam("agent"), in)
	return response.OK(c, out, err)
}

// AuditLog handles GET /api/v1/audit.
func (h *Handler) AuditLog(c echo.Context) error {
	scope, err := request.Scope(c, h.Store)
	if err != nil {
		return response.Error(c, err)
	}
	if _, err := auth.Require(c.Request().Context(), scope.OrganizationID, organization.PermAudit); err != nil {
		return response.Error(c, err)
	}
	out, err := h.Audit.List(c.Request().Context(), scope.OrganizationID, request.Int(c, "limit", 200))
	return response.OK(c, out, err)
}

// Healthz handles GET /healthz (liveness).
func (h *Handler) Healthz(c echo.Context) error {
	return c.JSON(http.StatusOK, contract.Health{Status: "ok", Version: h.Version})
}

// Readyz handles GET /readyz (dependencies).
func (h *Handler) Readyz(c echo.Context) error {
	out := contract.Health{Status: "ok", Version: h.Version, Checks: map[string]string{}}
	code := http.StatusOK
	for name, check := range h.Checks {
		if err := check(); err != nil {
			out.Checks[name] = err.Error()
			if name == "database" {
				out.Status, code = "unavailable", http.StatusServiceUnavailable
			} else if out.Status == "ok" {
				out.Status = "degraded"
			}
		} else {
			out.Checks[name] = "ok"
		}
	}
	return c.JSON(code, out)
}

func since(c echo.Context, def time.Duration) (time.Time, time.Time, error) {
	end := time.Now()
	if t, err := request.Time(c, "end"); err != nil {
		return time.Time{}, time.Time{}, err
	} else if !t.IsZero() {
		end = t
	}
	if t, err := request.Time(c, "start"); err != nil {
		return time.Time{}, time.Time{}, err
	} else if !t.IsZero() {
		return t, end, nil
	}
	d, err := request.Duration(c, "since", def)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return end.Add(-d), end, nil
}
