// Package memory provides an in-memory implementation of every repository
// port. It is used for development (`--storage memory`) and tests; the
// production store is PostgreSQL.
package memory

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/project"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/user"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// DB is the in-memory database.
type DB struct {
	mu        sync.RWMutex
	orgs      map[string]organization.Organization
	members   map[string]organization.Membership // org|user
	projects  map[string]project.Project
	users     map[string]user.User
	tokens    map[string]agent.EnrollmentToken
	agents    map[string]agent.Agent
	servers   map[string]server.Server
	resources map[string]resource.Resource
	configs   map[string]agent.RemoteConfig // project|agent
	releases  map[string]agent.Release
	rules     map[string]alert.Rule
	alerts    map[string]alert.Alert
	events    []alert.Event
	silences  map[string]alert.Silence
	channels  map[string]alert.Channel
	audit     []contract.AuditLog
}

// New creates an empty in-memory database and returns it as a port.Store.
func New() port.Store {
	db := &DB{
		orgs: map[string]organization.Organization{}, members: map[string]organization.Membership{}, projects: map[string]project.Project{},
		users: map[string]user.User{}, tokens: map[string]agent.EnrollmentToken{}, agents: map[string]agent.Agent{},
		servers: map[string]server.Server{}, resources: map[string]resource.Resource{}, configs: map[string]agent.RemoteConfig{},
		releases: map[string]agent.Release{}, rules: map[string]alert.Rule{}, alerts: map[string]alert.Alert{},
		silences: map[string]alert.Silence{}, channels: map[string]alert.Channel{},
	}
	return port.Store{
		Orgs: (*orgRepo)(db), Projects: (*projectRepo)(db), Users: (*userRepo)(db), Tokens: (*tokenRepo)(db), Agents: (*agentRepo)(db),
		Servers: (*serverRepo)(db), Resources: (*resourceRepo)(db), Configs: (*configRepo)(db), Releases: (*releaseRepo)(db),
		Alerts: (*alertRepo)(db), Audit: (*auditRepo)(db), Terminal: NewTerminalRepo(),
		IngestKeys: NewIngestKeyRepo(), Settings: NewSettingsRepo(), Dashboards: NewDashboardRepo(), Security: NewSecurityRepo(),
		Ping: func(context.Context) error { return nil }, Close: func() error { return nil },
	}
}

func copyMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// --- organizations ---------------------------------------------------------------

type orgRepo DB

func (r *orgRepo) Create(_ context.Context, o organization.Organization) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.orgs {
		if e.Slug == o.Slug {
			return domain.ErrConflict
		}
	}
	r.orgs[o.ID] = o
	return nil
}
func (r *orgRepo) Get(_ context.Context, id string) (organization.Organization, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	o, ok := r.orgs[id]
	if !ok {
		return o, domain.ErrNotFound
	}
	return o, nil
}
func (r *orgRepo) GetBySlug(_ context.Context, slug string) (organization.Organization, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, o := range r.orgs {
		if o.Slug == slug {
			return o, nil
		}
	}
	return organization.Organization{}, domain.ErrNotFound
}
func (r *orgRepo) List(context.Context) ([]organization.Organization, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]organization.Organization, 0, len(r.orgs))
	for _, o := range r.orgs {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}
func (r *orgRepo) UpdateQuota(_ context.Context, id string, q organization.Quota) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orgs[id]
	if !ok {
		return domain.ErrNotFound
	}
	o.Quota = q
	r.orgs[id] = o
	return nil
}
func (r *orgRepo) AddMember(_ context.Context, m organization.Membership) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.members[m.OrganizationID+"|"+m.UserID] = m
	return nil
}
func (r *orgRepo) RemoveMember(_ context.Context, orgID, userID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.members, orgID+"|"+userID)
	return nil
}
func (r *orgRepo) Membership(_ context.Context, orgID, userID string) (organization.Membership, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.members[orgID+"|"+userID]
	if !ok {
		return m, domain.ErrNotFound
	}
	return m, nil
}
func (r *orgRepo) MembershipsForUser(_ context.Context, userID string) ([]organization.Membership, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []organization.Membership
	for _, m := range r.members {
		if m.UserID == userID {
			out = append(out, m)
		}
	}
	return out, nil
}
func (r *orgRepo) Members(_ context.Context, orgID string) ([]organization.Membership, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []organization.Membership
	for _, m := range r.members {
		if m.OrganizationID == orgID {
			out = append(out, m)
		}
	}
	return out, nil
}

// --- projects / users ----------------------------------------------------------------

type projectRepo DB

func (r *projectRepo) Create(_ context.Context, p project.Project) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.projects[p.ID] = p
	return nil
}
func (r *projectRepo) Get(_ context.Context, id string) (project.Project, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.projects[id]
	if !ok {
		return p, domain.ErrNotFound
	}
	return p, nil
}
func (r *projectRepo) ListByOrg(_ context.Context, orgID string) ([]project.Project, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []project.Project
	for _, p := range r.projects {
		if p.OrganizationID == orgID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

type userRepo DB

func (r *userRepo) Upsert(_ context.Context, u user.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur, ok := r.users[u.ID]; ok {
		u.CreatedAt = cur.CreatedAt
	} else if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now()
	}
	r.users[u.ID] = u
	return nil
}
func (r *userRepo) Get(_ context.Context, id string) (user.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.users[id]
	if !ok {
		return u, domain.ErrNotFound
	}
	return u, nil
}

// --- enrollment tokens / agents / configs / releases -------------------------------------

type tokenRepo DB

func (r *tokenRepo) Create(_ context.Context, t agent.EnrollmentToken) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tokens[t.ID] = t
	return nil
}
func (r *tokenRepo) Get(_ context.Context, id string) (agent.EnrollmentToken, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tokens[id]
	if !ok {
		return t, domain.ErrNotFound
	}
	return t, nil
}
func (r *tokenRepo) GetByHash(_ context.Context, hash string) (agent.EnrollmentToken, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, t := range r.tokens {
		if t.TokenHash == hash {
			return t, nil
		}
	}
	return agent.EnrollmentToken{}, domain.ErrNotFound
}
func (r *tokenRepo) Consume(_ context.Context, id, agentID string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tokens[id]
	if !ok || !t.Usable(at) {
		return domain.ErrConflict
	}
	t.UsedAt, t.UsedByAgent = &at, agentID
	r.tokens[id] = t
	return nil
}
func (r *tokenRepo) Revoke(_ context.Context, id string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tokens[id]
	if !ok {
		return domain.ErrNotFound
	}
	t.RevokedAt = &at
	r.tokens[id] = t
	return nil
}
func (r *tokenRepo) ListByProject(_ context.Context, projectID string) ([]agent.EnrollmentToken, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []agent.EnrollmentToken
	for _, t := range r.tokens {
		if t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

type agentRepo DB

func (r *agentRepo) Create(_ context.Context, a agent.Agent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agents[a.ID] = a
	return nil
}
func (r *agentRepo) Get(_ context.Context, id string) (agent.Agent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.agents[id]
	if !ok {
		return a, domain.ErrNotFound
	}
	return a, nil
}
func (r *agentRepo) Update(_ context.Context, a agent.Agent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.agents[a.ID]; !ok {
		return domain.ErrNotFound
	}
	r.agents[a.ID] = a
	return nil
}
func (r *agentRepo) List(_ context.Context, orgID, projectID string) ([]agent.Agent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []agent.Agent
	for _, a := range r.agents {
		if a.OrganizationID == orgID && (projectID == "" || a.ProjectID == projectID) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hostname < out[j].Hostname })
	return out, nil
}
func (r *agentRepo) ListStale(_ context.Context, before time.Time) ([]agent.Agent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []agent.Agent
	for _, a := range r.agents {
		if a.LastHeartbeat != nil && a.LastHeartbeat.Before(before) && a.RevokedAt == nil {
			out = append(out, a)
		}
	}
	return out, nil
}

type configRepo DB

func (r *configRepo) Get(_ context.Context, projectID, agentID string) (agent.RemoteConfig, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.configs[projectID+"|"+agentID]
	if !ok {
		return c, domain.ErrNotFound
	}
	return c, nil
}
func (r *configRepo) Put(_ context.Context, c agent.RemoteConfig) (agent.RemoteConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := c.ProjectID + "|" + c.AgentID
	c.Version = r.configs[key].Version + 1
	r.configs[key] = c
	return c, nil
}

type releaseRepo DB

func (r *releaseRepo) Find(_ context.Context, version, os, arch string) (agent.Release, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rel, ok := r.releases[version+"|"+os+"|"+arch]
	if !ok {
		return rel, domain.ErrNotFound
	}
	return rel, nil
}
func (r *releaseRepo) Put(_ context.Context, rel agent.Release) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releases[rel.Version+"|"+rel.OS+"|"+rel.Arch] = rel
	return nil
}

// --- servers --------------------------------------------------------------------------

type serverRepo DB

func (r *serverRepo) Create(_ context.Context, s server.Server) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.servers {
		if e.ProjectID == s.ProjectID && e.HostID == s.HostID {
			return domain.ErrConflict
		}
	}
	r.servers[s.ID] = s
	return nil
}
func (r *serverRepo) Get(_ context.Context, id string) (server.Server, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.servers[id]
	if !ok {
		return s, domain.ErrNotFound
	}
	return s, nil
}
func (r *serverRepo) FindByHost(_ context.Context, projectID, hostID string) (server.Server, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.servers {
		if s.ProjectID == projectID && s.HostID == hostID {
			return s, nil
		}
	}
	return server.Server{}, domain.ErrNotFound
}
func (r *serverRepo) Update(_ context.Context, s server.Server) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[s.ID]; !ok {
		return domain.ErrNotFound
	}
	r.servers[s.ID] = s
	return nil
}
func (r *serverRepo) List(_ context.Context, f server.Filter) ([]server.Server, int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []server.Server
	for _, s := range r.servers {
		if s.OrganizationID != f.OrganizationID || (f.ProjectID != "" && s.ProjectID != f.ProjectID) {
			continue
		}
		if f.Search != "" && !strings.Contains(strings.ToLower(s.Name+" "+s.Hostname+" "+s.ID), strings.ToLower(f.Search)) {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return page(out, f.Limit, f.Offset), len(out), nil
}
func (r *serverRepo) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.servers, id)
	return nil
}
func (r *serverRepo) Count(_ context.Context, orgID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n := 0
	for _, s := range r.servers {
		if s.OrganizationID == orgID {
			n++
		}
	}
	return n, nil
}

func page[T any](in []T, limit, offset int) []T {
	if offset >= len(in) {
		return []T{}
	}
	in = in[offset:]
	if limit > 0 && limit < len(in) {
		in = in[:limit]
	}
	return in
}

// --- resources --------------------------------------------------------------------------

type resourceRepo DB

func (r *resourceRepo) Upsert(_ context.Context, rs []resource.Resource) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range rs {
		if cur, ok := r.resources[x.ID]; ok {
			if cur.OrganizationID != x.OrganizationID {
				continue // never let one tenant overwrite another's resource
			}
			if !cur.FirstSeen.IsZero() && cur.FirstSeen.Before(x.FirstSeen) {
				x.FirstSeen = cur.FirstSeen
			}
		}
		x.Attributes = copyMap(x.Attributes)
		x.RemovedAt = nil
		r.resources[x.ID] = x
	}
	return nil
}
func (r *resourceRepo) MarkRemoved(_ context.Context, agentID string, ids []string, at time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, id := range ids {
		x, ok := r.resources[id]
		if ok && x.AgentID == agentID && x.RemovedAt == nil {
			t := at
			x.RemovedAt, x.State = &t, "removed"
			r.resources[id] = x
			n++
		}
	}
	return n, nil
}
func (r *resourceRepo) MarkRemovedExcept(_ context.Context, agentID string, keep []string, at time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := make(map[string]bool, len(keep))
	for _, id := range keep {
		k[id] = true
	}
	n := 0
	for id, x := range r.resources {
		if x.AgentID == agentID && x.RemovedAt == nil && !k[id] {
			t := at
			x.RemovedAt, x.State = &t, "removed"
			r.resources[id] = x
			n++
		}
	}
	return n, nil
}
func (r *resourceRepo) Get(_ context.Context, id string) (resource.Resource, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	x, ok := r.resources[id]
	if !ok {
		return x, domain.ErrNotFound
	}
	return x, nil
}
func match(x resource.Resource, f resource.Filter) bool {
	if f.OrganizationID != "" && x.OrganizationID != f.OrganizationID {
		return false
	}
	if f.ProjectID != "" && x.ProjectID != f.ProjectID {
		return false
	}
	if f.ServerID != "" && x.ServerID != f.ServerID {
		return false
	}
	if f.AgentID != "" && x.AgentID != f.AgentID {
		return false
	}
	if f.ParentID != "" && x.ParentID != f.ParentID {
		return false
	}
	if !f.IncludeRemoved && x.RemovedAt != nil {
		return false
	}
	if len(f.Types) > 0 {
		ok := false
		for _, t := range f.Types {
			if t == x.Type {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	for k, v := range f.Attr {
		if x.Attributes[k] != v {
			return false
		}
	}
	if f.Search != "" && !strings.Contains(strings.ToLower(x.Name+" "+x.NativeID), strings.ToLower(f.Search)) {
		return false
	}
	return true
}
func (r *resourceRepo) List(_ context.Context, f resource.Filter) ([]resource.Resource, int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []resource.Resource
	for _, x := range r.resources {
		if match(x, f) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].Name < out[j].Name
	})
	return page(out, f.Limit, f.Offset), len(out), nil
}
func (r *resourceRepo) Counts(_ context.Context, f resource.Filter) ([]resource.Count, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	agg := map[[2]string]int{}
	for _, x := range r.resources {
		if match(x, f) {
			agg[[2]string{x.Type, x.State}]++
		}
	}
	out := make([]resource.Count, 0, len(agg))
	for k, n := range agg {
		out = append(out, resource.Count{Type: k[0], State: k[1], N: n})
	}
	return out, nil
}
func (r *resourceRepo) PurgeRemovedBefore(_ context.Context, orgID string, before time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for id, x := range r.resources {
		if x.OrganizationID == orgID && x.RemovedAt != nil && x.RemovedAt.Before(before) {
			delete(r.resources, id)
			n++
		}
	}
	return n, nil
}

// --- alerts --------------------------------------------------------------------------------

type alertRepo DB

func (r *alertRepo) CreateRule(_ context.Context, x alert.Rule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rules[x.ID] = x
	return nil
}
func (r *alertRepo) UpdateRule(_ context.Context, x alert.Rule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.rules[x.ID]; !ok {
		return domain.ErrNotFound
	}
	r.rules[x.ID] = x
	return nil
}
func (r *alertRepo) DeleteRule(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rules, id)
	return nil
}
func (r *alertRepo) GetRule(_ context.Context, id string) (alert.Rule, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	x, ok := r.rules[id]
	if !ok {
		return x, domain.ErrNotFound
	}
	return x, nil
}
func (r *alertRepo) ListRules(_ context.Context, orgID, projectID string) ([]alert.Rule, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Rule
	for _, x := range r.rules {
		if x.OrgID == orgID && (projectID == "" || x.ProjectID == projectID) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (r *alertRepo) ListEnabledRules(context.Context) ([]alert.Rule, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Rule
	for _, x := range r.rules {
		if x.Enabled {
			out = append(out, x)
		}
	}
	return out, nil
}
func (r *alertRepo) UpsertAlert(_ context.Context, a alert.Alert) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.alerts[a.ID] = a
	return nil
}
func (r *alertRepo) GetAlert(_ context.Context, id string) (alert.Alert, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.alerts[id]
	if !ok {
		return a, domain.ErrNotFound
	}
	return a, nil
}
func (r *alertRepo) ListAlerts(_ context.Context, orgID, projectID string, activeOnly bool) ([]alert.Alert, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Alert
	for _, a := range r.alerts {
		if a.OrgID != orgID || (projectID != "" && a.ProjectID != projectID) {
			continue
		}
		if activeOnly && a.State == alert.StateResolved {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}
func (r *alertRepo) ListAlertsForRule(_ context.Context, ruleID string) ([]alert.Alert, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Alert
	for _, a := range r.alerts {
		if a.RuleID == ruleID {
			out = append(out, a)
		}
	}
	return out, nil
}
func (r *alertRepo) AppendEvent(_ context.Context, e alert.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
	if len(r.events) > 10000 {
		r.events = r.events[len(r.events)-10000:]
	}
	return nil
}
func (r *alertRepo) ListEvents(_ context.Context, orgID, projectID string, limit int) ([]alert.Event, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Event
	for i := len(r.events) - 1; i >= 0 && len(out) < limit; i-- {
		e := r.events[i]
		if e.OrgID == orgID && (projectID == "" || e.ProjectID == projectID) {
			out = append(out, e)
		}
	}
	return out, nil
}
func (r *alertRepo) CreateSilence(_ context.Context, s alert.Silence) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.silences[s.ID] = s
	return nil
}
func (r *alertRepo) ListSilences(_ context.Context, orgID, projectID string, activeAt *time.Time) ([]alert.Silence, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Silence
	for _, s := range r.silences {
		if s.OrgID != orgID || (projectID != "" && s.ProjectID != projectID) {
			continue
		}
		if activeAt != nil && !s.Active(*activeAt) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}
func (r *alertRepo) DeleteSilence(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.silences, id)
	return nil
}
func (r *alertRepo) CreateChannel(_ context.Context, c alert.Channel) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.channels[c.ID] = c
	return nil
}
func (r *alertRepo) ListChannels(_ context.Context, orgID, projectID string) ([]alert.Channel, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []alert.Channel
	for _, c := range r.channels {
		if c.OrgID == orgID && (projectID == "" || c.ProjectID == projectID) {
			out = append(out, c)
		}
	}
	return out, nil
}
func (r *alertRepo) DeleteChannel(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.channels, id)
	return nil
}

// --- audit ------------------------------------------------------------------------------------

type auditRepo DB

func (r *auditRepo) Append(_ context.Context, e contract.AuditLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.audit = append(r.audit, e)
	return nil
}
func (r *auditRepo) List(_ context.Context, orgID string, limit int) ([]contract.AuditLog, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []contract.AuditLog
	for i := len(r.audit) - 1; i >= 0 && len(out) < limit; i-- {
		if r.audit[i].OrganizationID == orgID {
			out = append(out, r.audit[i])
		}
	}
	return out, nil
}
func (r *auditRepo) PurgeBefore(_ context.Context, before time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.audit[:0]
	n := 0
	for _, e := range r.audit {
		if e.CreatedAt.Before(before) {
			n++
			continue
		}
		kept = append(kept, e)
	}
	r.audit = kept
	return n, nil
}
