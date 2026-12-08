// Package organization models tenants and role-based access (AGENTS.md §18.3, Phase 9 RBAC).
package organization

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Organization is a tenant. All inventory and telemetry is scoped by it.
type Organization struct {
	ID        string
	Slug      string
	Name      string
	Quota     Quota
	CreatedAt time.Time
}

// Quota bounds tenant resource usage.
type Quota struct {
	MaxServers    int // 0 = unlimited
	IngestRPS     int // OTLP requests per second per organization, 0 = unlimited
	RetentionDays int // inventory retention of removed resources
}

// Role is an organization-level role.
type Role string

// Roles ordered by privilege.
const (
	RoleViewer Role = "viewer"
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
	RoleOwner  Role = "owner"
)

// Permission is an action guarded by RBAC.
type Permission string

// Permissions.
const (
	PermRead          Permission = "read"          // view inventory, metrics, logs, alerts
	PermManageAgents  Permission = "agents:manage" // enrollment tokens, agent config, revocation
	PermManageAlerts  Permission = "alerts:manage" // rules, silences, channels
	PermManageProject Permission = "projects:manage"
	PermManageMembers Permission = "members:manage"
	PermAudit         Permission = "audit:read"
	// PermOperate allows remote write actions on servers and clusters
	// (firewall rules, pod eviction, Kubernetes apply). Always audited.
	PermOperate Permission = "infra:operate"
	// PermManageDashboards allows creating and editing custom dashboards and
	// saved queries.
	PermManageDashboards Permission = "dashboards:manage"
)

var rank = map[Role]int{RoleViewer: 1, RoleMember: 2, RoleAdmin: 3, RoleOwner: 4}

var required = map[Permission]Role{
	PermRead:             RoleViewer,
	PermManageAlerts:     RoleMember,
	PermManageAgents:     RoleAdmin,
	PermManageProject:    RoleAdmin,
	PermAudit:            RoleAdmin,
	PermManageMembers:    RoleOwner,
	PermOperate:          RoleAdmin,
	PermManageDashboards: RoleMember,
}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { _, ok := rank[r]; return ok }

// Allows reports whether the role grants the permission.
func (r Role) Allows(p Permission) bool {
	need, ok := required[p]
	if !ok {
		return false
	}
	return rank[r] >= rank[need]
}

// Membership links a user to an organization.
type Membership struct {
	OrganizationID string
	UserID         string
	Role           Role
	CreatedAt      time.Time
}

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Slugify derives a slug from a name.
func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// Validate checks invariants.
func (o Organization) Validate() error {
	if strings.TrimSpace(o.Name) == "" {
		return fmt.Errorf("%w: organization name is required", domain.ErrInvalid)
	}
	if !slugRe.MatchString(o.Slug) {
		return fmt.Errorf("%w: invalid organization slug %q", domain.ErrInvalid, o.Slug)
	}
	return nil
}
