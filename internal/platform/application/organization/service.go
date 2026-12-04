// Package organization implements organization, membership and project use cases.
package organization

import (
	"context"
	"fmt"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/project"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Service manages organizations and projects.
type Service struct {
	store port.Store
	audit *audit.Service
	now   port.Clock
}

// NewService creates the service.
func NewService(store port.Store, a *audit.Service, now port.Clock) *Service {
	return &Service{store: store, audit: a, now: now}
}

// ListForPrincipal returns the organizations the user belongs to.
func (s *Service) ListForPrincipal(ctx context.Context) ([]contract.Organization, error) {
	p, ok := auth.FromContext(ctx)
	if !ok {
		return nil, domain.ErrUnauthorized
	}
	var out []contract.Organization
	for orgID := range p.Memberships {
		o, err := s.store.Orgs.Get(ctx, orgID)
		if err != nil {
			continue
		}
		out = append(out, contract.Organization{ID: o.ID, Slug: o.Slug, Name: o.Name, CreatedAt: o.CreatedAt})
	}
	return out, nil
}

// Create creates an organization owned by the caller.
func (s *Service) Create(ctx context.Context, name, slug string) (contract.Organization, error) {
	p, ok := auth.FromContext(ctx)
	if !ok {
		return contract.Organization{}, domain.ErrUnauthorized
	}
	if slug == "" {
		slug = organization.Slugify(name)
	}
	o := organization.Organization{ID: application.NewID("org"), Slug: slug, Name: name, CreatedAt: s.now()}
	if err := o.Validate(); err != nil {
		return contract.Organization{}, err
	}
	if _, err := s.store.Orgs.GetBySlug(ctx, slug); err == nil {
		return contract.Organization{}, fmt.Errorf("%w: organization slug %q exists", domain.ErrConflict, slug)
	}
	if err := s.store.Orgs.Create(ctx, o); err != nil {
		return contract.Organization{}, err
	}
	if err := s.store.Orgs.AddMember(ctx, organization.Membership{OrganizationID: o.ID, UserID: p.User.ID, Role: organization.RoleOwner, CreatedAt: s.now()}); err != nil {
		return contract.Organization{}, err
	}
	s.audit.Record(ctx, o.ID, "organization.create", o.ID, nil)
	return contract.Organization{ID: o.ID, Slug: o.Slug, Name: o.Name, CreatedAt: o.CreatedAt}, nil
}

// AddMember grants a role to a user (owner only).
func (s *Service) AddMember(ctx context.Context, orgID, userID string, role organization.Role) error {
	if _, err := auth.Require(ctx, orgID, organization.PermManageMembers); err != nil {
		return err
	}
	if !role.Valid() {
		return fmt.Errorf("%w: unknown role %q", domain.ErrInvalid, role)
	}
	if err := s.store.Orgs.AddMember(ctx, organization.Membership{OrganizationID: orgID, UserID: userID, Role: role, CreatedAt: s.now()}); err != nil {
		return err
	}
	s.audit.Record(ctx, orgID, "member.add", userID, map[string]any{"role": role})
	return nil
}

// Members lists organization members.
func (s *Service) Members(ctx context.Context, orgID string) ([]organization.Membership, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	return s.store.Orgs.Members(ctx, orgID)
}

// UpdateQuota changes organization quotas (owner only).
func (s *Service) UpdateQuota(ctx context.Context, orgID string, q organization.Quota) error {
	if _, err := auth.Require(ctx, orgID, organization.PermManageMembers); err != nil {
		return err
	}
	if err := s.store.Orgs.UpdateQuota(ctx, orgID, q); err != nil {
		return err
	}
	s.audit.Record(ctx, orgID, "organization.quota", orgID, map[string]any{"max_servers": q.MaxServers, "ingest_rps": q.IngestRPS, "retention_days": q.RetentionDays})
	return nil
}

// ListProjects lists projects of an organization.
func (s *Service) ListProjects(ctx context.Context, orgID string) ([]contract.Project, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	ps, err := s.store.Projects.ListByOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Project, 0, len(ps))
	for _, p := range ps {
		out = append(out, ProjectDTO(p))
	}
	return out, nil
}

// CreateProject creates a project.
func (s *Service) CreateProject(ctx context.Context, orgID, name, slug string) (contract.Project, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermManageProject); err != nil {
		return contract.Project{}, err
	}
	if slug == "" {
		slug = organization.Slugify(name)
	}
	p := project.Project{ID: application.NewID("prj"), OrganizationID: orgID, Slug: slug, Name: name, CreatedAt: s.now()}
	if err := p.Validate(); err != nil {
		return contract.Project{}, err
	}
	existing, _ := s.store.Projects.ListByOrg(ctx, orgID)
	for _, e := range existing {
		if e.Slug == slug {
			return contract.Project{}, fmt.Errorf("%w: project slug %q exists", domain.ErrConflict, slug)
		}
	}
	if err := s.store.Projects.Create(ctx, p); err != nil {
		return contract.Project{}, err
	}
	s.audit.Record(ctx, orgID, "project.create", p.ID, map[string]any{"name": name})
	return ProjectDTO(p), nil
}

// ResolveProject loads a project and checks the permission in its organization.
func (s *Service) ResolveProject(ctx context.Context, projectID string, perm organization.Permission) (project.Project, error) {
	p, err := s.store.Projects.Get(ctx, projectID)
	if err != nil {
		return p, err
	}
	if _, err := auth.Require(ctx, p.OrganizationID, perm); err != nil {
		return p, err
	}
	return p, nil
}

// ProjectDTO maps a project.
func ProjectDTO(p project.Project) contract.Project {
	return contract.Project{ID: p.ID, OrganizationID: p.OrganizationID, Slug: p.Slug, Name: p.Name, CreatedAt: p.CreatedAt}
}
