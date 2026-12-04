// Package request parses common request parameters.
package request

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Scope resolves ?org= (ID or slug) and ?project= (ID or slug) for the
// caller. When org is omitted and the user belongs to exactly one
// organization, that organization is used.
func Scope(c echo.Context, store port.Store) (port.Scope, error) {
	ctx := c.Request().Context()
	p, ok := auth.FromContext(ctx)
	if !ok {
		return port.Scope{}, domain.ErrUnauthorized
	}
	org := strings.TrimSpace(c.QueryParam("org"))
	var orgID string
	switch {
	case org == "" && len(p.Memberships) == 1:
		for id := range p.Memberships {
			orgID = id
		}
	case org == "":
		return port.Scope{}, fmt.Errorf("%w: org parameter required (member of %d organizations)", domain.ErrInvalid, len(p.Memberships))
	default:
		if _, ok := p.Memberships[org]; ok {
			orgID = org
		} else if o, err := store.Orgs.GetBySlug(ctx, org); err == nil {
			orgID = o.ID
		} else {
			return port.Scope{}, fmt.Errorf("%w: organization %q", domain.ErrNotFound, org)
		}
	}
	if _, ok := p.Memberships[orgID]; !ok {
		return port.Scope{}, domain.ErrForbidden
	}
	scope := port.Scope{OrganizationID: orgID}
	if proj := strings.TrimSpace(c.QueryParam("project")); proj != "" {
		pid, err := resolveProject(ctx, store, orgID, proj)
		if err != nil {
			return port.Scope{}, err
		}
		scope.ProjectID = pid
	}
	return scope, nil
}

// ProjectFromParam resolves a project ID or slug among the caller's organizations.
func ProjectFromParam(c echo.Context, store port.Store, idOrSlug string) (string, error) {
	p, ok := auth.FromContext(c.Request().Context())
	if !ok {
		return "", domain.ErrUnauthorized
	}
	if org := strings.TrimSpace(c.QueryParam("org")); org != "" {
		scope, err := Scope(c, store)
		if err != nil {
			return "", err
		}
		return resolveProject(c.Request().Context(), store, scope.OrganizationID, idOrSlug)
	}
	for orgID := range p.Memberships {
		if id, err := resolveProject(c.Request().Context(), store, orgID, idOrSlug); err == nil {
			return id, nil
		}
	}
	return "", fmt.Errorf("%w: project %q", domain.ErrNotFound, idOrSlug)
}

func resolveProject(ctx context.Context, store port.Store, orgID, idOrSlug string) (string, error) {
	if p, err := store.Projects.Get(ctx, idOrSlug); err == nil {
		if p.OrganizationID != orgID {
			return "", domain.ErrForbidden
		}
		return p.ID, nil
	}
	ps, err := store.Projects.ListByOrg(ctx, orgID)
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if p.Slug == idOrSlug {
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("%w: project %q", domain.ErrNotFound, idOrSlug)
}

// Int parses an integer query parameter.
func Int(c echo.Context, name string, def int) int {
	if v, err := strconv.Atoi(c.QueryParam(name)); err == nil {
		return v
	}
	return def
}

// Duration parses a duration query parameter (supports d suffix).
func Duration(c echo.Context, name string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(c.QueryParam(name))
	if v == "" {
		return def, nil
	}
	return ParseDuration(v)
}

// ParseDuration parses Go durations plus a "d" (days) suffix.
func ParseDuration(v string) (time.Duration, error) {
	if strings.HasSuffix(v, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(v, "d"))
		if err != nil {
			return 0, fmt.Errorf("%w: invalid duration %q", domain.ErrInvalid, v)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid duration %q", domain.ErrInvalid, v)
	}
	return d, nil
}

// Time parses RFC3339 or unix seconds.
func Time(c echo.Context, name string) (time.Time, error) {
	v := strings.TrimSpace(c.QueryParam(name))
	if v == "" {
		return time.Time{}, nil
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		return time.Unix(int64(n), 0), nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return t, fmt.Errorf("%w: invalid time %q", domain.ErrInvalid, v)
	}
	return t, nil
}

// Attrs collects attr.<key>=<value> query parameters.
func Attrs(c echo.Context) map[string]string {
	out := map[string]string{}
	for k, vs := range c.QueryParams() {
		if strings.HasPrefix(k, "attr.") && len(vs) > 0 {
			out[strings.TrimPrefix(k, "attr.")] = vs[0]
		}
	}
	return out
}
