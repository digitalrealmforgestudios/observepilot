// Package auth resolves authenticated principals and enforces tenant-scoped
// RBAC at the API layer (AGENTS.md §18).
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/project"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/user"
)

// Principal is an authenticated human user with memberships.
type Principal struct {
	User        user.User
	Memberships map[string]organization.Role // org ID -> role
}

// Can reports whether the principal holds a permission in an organization.
func (p Principal) Can(orgID string, perm organization.Permission) bool {
	r, ok := p.Memberships[orgID]
	return ok && r.Allows(perm)
}

type ctxKey struct{}

// WithPrincipal stores the principal in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the principal from ctx.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// Service authenticates users and bootstraps tenants.
type Service struct {
	store    port.Store
	verifier port.TokenVerifier
	now      port.Clock
	// BootstrapOrg is the organization new users join when they have no
	// membership yet (single-tenant installs). Empty disables auto-join.
	BootstrapOrg string
	// FirstUserOwner makes the very first user owner of the bootstrap org.
	FirstUserOwner bool
}

// NewService creates the auth service.
func NewService(store port.Store, verifier port.TokenVerifier, now port.Clock) *Service {
	return &Service{store: store, verifier: verifier, now: now}
}

// Authenticate verifies a bearer token and loads memberships.
func (s *Service) Authenticate(ctx context.Context, raw string) (Principal, error) {
	claims, err := s.verifier.Verify(ctx, raw)
	if err != nil {
		return Principal{}, fmt.Errorf("%w: %v", domain.ErrUnauthorized, err)
	}
	u := user.User{ID: claims.Subject, Email: claims.Email, Name: claims.Name, LastLogin: s.now()}
	if err := s.store.Users.Upsert(ctx, u); err != nil {
		return Principal{}, err
	}
	ms, err := s.store.Orgs.MembershipsForUser(ctx, u.ID)
	if err != nil {
		return Principal{}, err
	}
	if len(ms) == 0 && s.BootstrapOrg != "" {
		if m, err := s.joinBootstrap(ctx, u.ID); err == nil {
			ms = append(ms, m)
		}
	}
	p := Principal{User: u, Memberships: map[string]organization.Role{}}
	for _, m := range ms {
		p.Memberships[m.OrganizationID] = m.Role
	}
	return p, nil
}

func (s *Service) joinBootstrap(ctx context.Context, userID string) (organization.Membership, error) {
	org, err := s.store.Orgs.GetBySlug(ctx, s.BootstrapOrg)
	if err != nil {
		return organization.Membership{}, err
	}
	role := organization.RoleViewer
	if s.FirstUserOwner {
		members, err := s.store.Orgs.Members(ctx, org.ID)
		if err == nil && len(members) == 0 {
			role = organization.RoleOwner
		}
	}
	m := organization.Membership{OrganizationID: org.ID, UserID: userID, Role: role, CreatedAt: s.now()}
	return m, s.store.Orgs.AddMember(ctx, m)
}

// EnsureBootstrap creates the default organization and project if missing.
func EnsureBootstrap(ctx context.Context, store port.Store, orgSlug, projectSlug string, now time.Time) (organization.Organization, project.Project, error) {
	org, err := store.Orgs.GetBySlug(ctx, orgSlug)
	if errors.Is(err, domain.ErrNotFound) {
		org = organization.Organization{ID: application.NewID("org"), Slug: orgSlug, Name: titleCase(orgSlug), CreatedAt: now}
		if err := store.Orgs.Create(ctx, org); err != nil {
			return org, project.Project{}, err
		}
	} else if err != nil {
		return org, project.Project{}, err
	}
	projects, err := store.Projects.ListByOrg(ctx, org.ID)
	if err != nil {
		return org, project.Project{}, err
	}
	for _, p := range projects {
		if p.Slug == projectSlug {
			return org, p, nil
		}
	}
	p := project.Project{ID: application.NewID("prj"), OrganizationID: org.ID, Slug: projectSlug, Name: titleCase(projectSlug), CreatedAt: now}
	return org, p, store.Projects.Create(ctx, p)
}

// Require returns ErrForbidden unless the principal in ctx has perm in orgID.
func Require(ctx context.Context, orgID string, perm organization.Permission) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return Principal{}, domain.ErrUnauthorized
	}
	if !p.Can(orgID, perm) {
		return p, fmt.Errorf("%w: requires %s in organization", domain.ErrForbidden, perm)
	}
	return p, nil
}

func titleCase(s string) string {
	parts := strings.Split(s, "-")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
