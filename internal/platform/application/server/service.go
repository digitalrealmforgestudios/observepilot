// Package server implements server inventory use cases.
package server

import (
	"context"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Service exposes server inventory.
type Service struct {
	store port.Store
	audit *audit.Service
	now   port.Clock
}

// NewService creates the service.
func NewService(store port.Store, a *audit.Service, now port.Clock) *Service {
	return &Service{store: store, audit: a, now: now}
}

// List lists servers in an organization (optionally a project).
func (s *Service) List(ctx context.Context, orgID, projectID, search string, limit, offset int) (contract.Page[contract.Server], error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return contract.Page[contract.Server]{}, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	list, total, err := s.store.Servers.List(ctx, server.Filter{OrganizationID: orgID, ProjectID: projectID, Search: search, Limit: limit, Offset: offset})
	if err != nil {
		return contract.Page[contract.Server]{}, err
	}
	out := contract.Page[contract.Server]{Total: total, Limit: limit, Offset: offset, Items: make([]contract.Server, 0, len(list))}
	for _, sv := range list {
		dto := s.DTO(sv)
		if counts, err := s.store.Resources.Counts(ctx, resource.Filter{ServerID: sv.ID}); err == nil {
			dto.ResourceCounts = map[string]int{}
			for _, c := range counts {
				dto.ResourceCounts[c.Type] += c.N
			}
		}
		out.Items = append(out.Items, dto)
	}
	return out, nil
}

// Get returns a server by ID or name / hostname within the caller's organizations.
func (s *Service) Get(ctx context.Context, idOrName string) (contract.Server, server.Server, error) {
	sv, err := s.Resolve(ctx, idOrName)
	if err != nil {
		return contract.Server{}, sv, err
	}
	dto := s.DTO(sv)
	if counts, err := s.store.Resources.Counts(ctx, resource.Filter{ServerID: sv.ID}); err == nil {
		dto.ResourceCounts = map[string]int{}
		for _, c := range counts {
			dto.ResourceCounts[c.Type] += c.N
		}
	}
	return dto, sv, nil
}

// Resolve finds a server by ID or (host)name and enforces read access.
func (s *Service) Resolve(ctx context.Context, idOrName string) (server.Server, error) {
	sv, err := s.store.Servers.Get(ctx, idOrName)
	if err != nil {
		p, ok := auth.FromContext(ctx)
		if !ok {
			return sv, err
		}
		for orgID := range p.Memberships {
			list, _, lerr := s.store.Servers.List(ctx, server.Filter{OrganizationID: orgID, Search: idOrName, Limit: 50})
			if lerr != nil {
				continue
			}
			for _, cand := range list {
				if cand.Name == idOrName || cand.Hostname == idOrName {
					sv, err = cand, nil
					break
				}
			}
			if err == nil {
				break
			}
		}
		if err != nil {
			return sv, err
		}
	}
	if _, err := auth.Require(ctx, sv.OrganizationID, organization.PermRead); err != nil {
		return sv, err
	}
	return sv, nil
}

// Delete removes a server record (its agent is revoked). Monitoring data
// already stored is subject to retention policies.
func (s *Service) Delete(ctx context.Context, id string) error {
	sv, err := s.store.Servers.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, sv.OrganizationID, organization.PermManageAgents); err != nil {
		return err
	}
	if sv.AgentID != "" {
		if a, err := s.store.Agents.Get(ctx, sv.AgentID); err == nil && a.RevokedAt == nil {
			now := s.now()
			a.RevokedAt = &now
			_ = s.store.Agents.Update(ctx, a)
		}
	}
	if err := s.store.Servers.Delete(ctx, id); err != nil {
		return err
	}
	s.audit.Record(ctx, sv.OrganizationID, "server.delete", id, map[string]any{"hostname": sv.Hostname})
	return nil
}

// DTO maps a server.
func (s *Service) DTO(sv server.Server) contract.Server {
	return contract.Server{ID: sv.ID, OrganizationID: sv.OrganizationID, ProjectID: sv.ProjectID, Name: sv.Name, Hostname: sv.Hostname,
		HostID: sv.HostID, OS: sv.OS, Platform: sv.Platform, Arch: sv.Arch, Status: sv.Status(s.now()), AgentID: sv.AgentID,
		AgentVersion: sv.AgentVersion, LastHeartbeat: sv.LastHeartbeat, Labels: sv.Labels, CreatedAt: sv.CreatedAt}
}
