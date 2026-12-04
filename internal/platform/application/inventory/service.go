// Package inventory implements the unified infrastructure inventory:
// ingestion of agent reports and tenant-scoped queries (AGENTS.md §19).
package inventory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// MaxReportResources bounds a single inventory report.
const MaxReportResources = 50000

// Service manages inventory.
type Service struct {
	store port.Store
	now   port.Clock
}

// NewService creates the service.
func NewService(store port.Store, now port.Clock) *Service { return &Service{store: store, now: now} }

// Ingest stores an agent inventory report. Tenant and ownership fields come
// exclusively from the authenticated agent identity (AGENTS.md §18.3).
func (s *Service) Ingest(ctx context.Context, a agent.Agent, rep contract.InventoryReport) (contract.InventoryAck, error) {
	if len(rep.Resources) > MaxReportResources {
		return contract.InventoryAck{}, fmt.Errorf("%w: report exceeds %d resources", domain.ErrInvalid, MaxReportResources)
	}
	now := s.now()
	rs := make([]resource.Resource, 0, len(rep.Resources))
	keep := make([]string, 0, len(rep.Resources))
	for _, r := range rep.Resources {
		if r.ID == "" || r.Type == "" {
			continue
		}
		first, last := r.FirstSeen, r.LastSeen
		if first.IsZero() || first.After(now.Add(time.Minute)) {
			first = now
		}
		if last.IsZero() || last.After(now.Add(time.Minute)) {
			last = now
		}
		rs = append(rs, resource.Resource{
			ID: r.ID, OrganizationID: a.OrganizationID, ProjectID: a.ProjectID, AgentID: a.ID, ServerID: a.ServerID,
			Type: r.Type, NativeID: r.NativeID, Name: r.Name, HostID: r.HostID, ParentID: r.ParentID, State: r.State,
			Attributes: r.Attributes, FirstSeen: first, LastSeen: last,
		})
		keep = append(keep, r.ID)
		if r.Type == contract.ResourceHost {
			s.syncServer(ctx, a, r)
		}
	}
	if err := s.store.Resources.Upsert(ctx, rs); err != nil {
		return contract.InventoryAck{}, err
	}
	removed := 0
	if len(rep.Removed) > 0 {
		n, err := s.store.Resources.MarkRemoved(ctx, a.ID, rep.Removed, now)
		if err != nil {
			return contract.InventoryAck{}, err
		}
		removed += n
	}
	if rep.Full {
		n, err := s.store.Resources.MarkRemovedExcept(ctx, a.ID, keep, now)
		if err != nil {
			return contract.InventoryAck{}, err
		}
		removed += n
	}
	return contract.InventoryAck{Accepted: len(rs), Removed: removed}, nil
}

func (s *Service) syncServer(ctx context.Context, a agent.Agent, host contract.Resource) {
	srv, err := s.store.Servers.Get(ctx, a.ServerID)
	if err != nil {
		return
	}
	changed := false
	set := func(dst *string, v string) {
		if v != "" && *dst != v {
			*dst, changed = v, true
		}
	}
	set(&srv.Hostname, host.Attributes["host.name"])
	set(&srv.OS, host.Attributes["os.type"])
	set(&srv.Arch, host.Attributes["host.arch"])
	if p := strings.TrimSpace(host.Attributes["os.name"] + " " + host.Attributes["os.version"]); p != "" {
		set(&srv.Platform, p)
	}
	if changed {
		srv.UpdatedAt = s.now()
		_ = s.store.Servers.Update(ctx, srv)
	}
}

// Query describes an inventory query from the API.
type Query struct {
	OrganizationID string
	ProjectID      string
	ServerID       string
	Types          []string
	Attr           map[string]string
	Search         string
	IncludeRemoved bool
	Limit, Offset  int
}

// List returns resources visible to the caller.
func (s *Service) List(ctx context.Context, q Query) (contract.Page[contract.Resource], error) {
	if _, err := auth.Require(ctx, q.OrganizationID, organization.PermRead); err != nil {
		return contract.Page[contract.Resource]{}, err
	}
	if q.Limit <= 0 || q.Limit > 5000 {
		q.Limit = 500
	}
	list, total, err := s.store.Resources.List(ctx, resource.Filter{OrganizationID: q.OrganizationID, ProjectID: q.ProjectID, ServerID: q.ServerID,
		Types: q.Types, Attr: q.Attr, Search: q.Search, IncludeRemoved: q.IncludeRemoved, Limit: q.Limit, Offset: q.Offset})
	if err != nil {
		return contract.Page[contract.Resource]{}, err
	}
	page := contract.Page[contract.Resource]{Total: total, Limit: q.Limit, Offset: q.Offset, Items: make([]contract.Resource, 0, len(list))}
	for _, r := range list {
		page.Items = append(page.Items, DTO(r))
	}
	return page, nil
}

// Get returns one resource.
func (s *Service) Get(ctx context.Context, id string) (contract.Resource, error) {
	r, err := s.store.Resources.Get(ctx, id)
	if err != nil {
		return contract.Resource{}, err
	}
	if _, err := auth.Require(ctx, r.OrganizationID, organization.PermRead); err != nil {
		return contract.Resource{}, err
	}
	return DTO(r), nil
}

// Counts returns resource counts by type for a scope.
func (s *Service) Counts(ctx context.Context, orgID, projectID string) (map[string]int, map[string]map[string]int, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, nil, err
	}
	cs, err := s.store.Resources.Counts(ctx, resource.Filter{OrganizationID: orgID, ProjectID: projectID})
	if err != nil {
		return nil, nil, err
	}
	byType := map[string]int{}
	byState := map[string]map[string]int{}
	for _, c := range cs {
		byType[c.Type] += c.N
		if byState[c.Type] == nil {
			byState[c.Type] = map[string]int{}
		}
		byState[c.Type][c.State] += c.N
	}
	return byType, byState, nil
}

// Purge applies the inventory retention policy for removed resources.
func (s *Service) Purge(ctx context.Context, defaultDays int) (int, error) {
	orgs, err := s.store.Orgs.List(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, o := range orgs {
		days := o.Quota.RetentionDays
		if days <= 0 {
			days = defaultDays
		}
		n, err := s.store.Resources.PurgeRemovedBefore(ctx, o.ID, s.now().Add(-time.Duration(days)*24*time.Hour))
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// DTO maps a resource.
func DTO(r resource.Resource) contract.Resource {
	return contract.Resource{ID: r.ID, Type: r.Type, NativeID: r.NativeID, Name: r.Name, HostID: r.HostID, ParentID: r.ParentID,
		State: r.State, Attributes: r.Attributes, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen}
}
