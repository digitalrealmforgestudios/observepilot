// Package dashboard implements custom dashboards (CRUD, optimistic
// concurrency, dashboard-as-code upsert by UID, Grafana import) and saved
// queries. Panels query telemetry through the regular, tenant-scoped query
// endpoints; dashboards themselves only hold metadata.
package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/dashboard"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Limits of a dashboard document.
const (
	MaxPanels    = 100
	MaxTargets   = 10
	MaxVariables = 30
)

// Panel and target types understood by the dashboard UI.
var (
	PanelTypes  = map[string]bool{"timeseries": true, "stat": true, "gauge": true, "bar": true, "table": true, "pie": true, "logs": true, "traces": true, "text": true}
	TargetKinds = map[string]bool{"metrics": true, "logs": true, "logs_metric": true, "traces": true}
)

// Service manages dashboards and saved queries.
type Service struct {
	store port.Store
	audit *audit.Service
	now   port.Clock
}

// NewService creates the service.
func NewService(store port.Store, a *audit.Service, now port.Clock) *Service {
	return &Service{store: store, audit: a, now: now}
}

// Document is the validated shape of a dashboard definition.
type Document struct {
	Time      map[string]any `json:"time,omitempty"`
	Refresh   string         `json:"refresh,omitempty"`
	Variables []Variable     `json:"variables,omitempty"`
	Panels    []Panel        `json:"panels"`
}

// Variable is a template variable.
type Variable struct {
	Name       string   `json:"name"`
	Label      string   `json:"label,omitempty"`
	Type       string   `json:"type"` // query, custom, constant, textbox, interval
	Query      string   `json:"query,omitempty"`
	Values     []string `json:"values,omitempty"`
	Default    string   `json:"default,omitempty"`
	Multi      bool     `json:"multi,omitempty"`
	IncludeAll bool     `json:"include_all,omitempty"`
}

// Panel is one dashboard panel.
type Panel struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Type        string         `json:"type"`
	Grid        Grid           `json:"grid"`
	Unit        string         `json:"unit,omitempty"`
	Decimals    *int           `json:"decimals,omitempty"`
	Min         *float64       `json:"min,omitempty"`
	Max         *float64       `json:"max,omitempty"`
	Thresholds  []Threshold    `json:"thresholds,omitempty"`
	Stacked     bool           `json:"stacked,omitempty"`
	Content     string         `json:"content,omitempty"` // text panels
	Targets     []Target       `json:"targets,omitempty"`
	Options     map[string]any `json:"options,omitempty"`
}

// Grid is the panel size / position on a 24-column grid (rows of 30 px).
type Grid struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Threshold colours a value.
type Threshold struct {
	Value float64 `json:"value"`
	Color string  `json:"color"`
}

// Target is a query of a panel.
type Target struct {
	Kind   string `json:"kind"`
	Query  string `json:"query"`
	Legend string `json:"legend,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// Validate parses and normalizes a definition.
func Validate(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage(`{"panels":[]}`)
	}
	var doc Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: invalid dashboard definition: %v", domain.ErrInvalid, err)
	}
	if len(doc.Panels) > MaxPanels {
		return nil, fmt.Errorf("%w: at most %d panels", domain.ErrInvalid, MaxPanels)
	}
	if len(doc.Variables) > MaxVariables {
		return nil, fmt.Errorf("%w: at most %d variables", domain.ErrInvalid, MaxVariables)
	}
	seenVar := map[string]bool{}
	for _, v := range doc.Variables {
		if !varNameRe.MatchString(v.Name) || seenVar[v.Name] {
			return nil, fmt.Errorf("%w: invalid or duplicate variable name %q", domain.ErrInvalid, v.Name)
		}
		seenVar[v.Name] = true
		switch v.Type {
		case "query", "custom", "constant", "textbox", "interval":
		default:
			return nil, fmt.Errorf("%w: variable %s: type must be query, custom, constant, textbox or interval", domain.ErrInvalid, v.Name)
		}
	}
	ids := map[string]bool{}
	for i := range doc.Panels {
		p := &doc.Panels[i]
		if p.ID == "" || ids[p.ID] {
			p.ID = fmt.Sprintf("p%d", i+1)
			for ids[p.ID] {
				p.ID += "x"
			}
		}
		ids[p.ID] = true
		if !PanelTypes[p.Type] {
			return nil, fmt.Errorf("%w: panel %q: unknown type %q", domain.ErrInvalid, p.Title, p.Type)
		}
		if len(p.Targets) > MaxTargets {
			return nil, fmt.Errorf("%w: panel %q: at most %d queries", domain.ErrInvalid, p.Title, MaxTargets)
		}
		for _, t := range p.Targets {
			if !TargetKinds[t.Kind] {
				return nil, fmt.Errorf("%w: panel %q: query kind must be metrics, logs, logs_metric or traces", domain.ErrInvalid, p.Title)
			}
			if len(t.Query) > 16<<10 {
				return nil, fmt.Errorf("%w: panel %q: query too long", domain.ErrInvalid, p.Title)
			}
		}
		if p.Grid.W <= 0 || p.Grid.W > 24 {
			p.Grid.W = 12
		}
		if p.Grid.H <= 0 || p.Grid.H > 40 {
			p.Grid.H = 8
		}
		if p.Grid.X < 0 || p.Grid.X > 23 {
			p.Grid.X = 0
		}
		if p.Grid.Y < 0 {
			p.Grid.Y = 0
		}
	}
	if doc.Panels == nil {
		doc.Panels = []Panel{}
	}
	return json.Marshal(doc)
}

var uidCleanRe = regexp.MustCompile(`[^a-z0-9_-]+`)

// SlugUID derives a UID from a title.
func SlugUID(s string) string {
	u := strings.Trim(uidCleanRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
	if len(u) > 48 {
		u = strings.Trim(u[:48], "-")
	}
	if u == "" {
		u = "dashboard"
	}
	return u
}

func (s *Service) principal(ctx context.Context) string {
	if p, ok := auth.FromContext(ctx); ok {
		if p.User.Email != "" {
			return p.User.Email
		}
		return p.User.ID
	}
	return ""
}

// projectOf validates an optional project of an organization.
func (s *Service) projectOf(ctx context.Context, orgID, projectID string) error {
	if projectID == "" {
		return nil
	}
	p, err := s.store.Projects.Get(ctx, projectID)
	if err != nil {
		return err
	}
	if p.OrganizationID != orgID {
		return domain.ErrForbidden
	}
	return nil
}

// DTO maps a dashboard.
func DTO(d dashboard.Dashboard) contract.Dashboard {
	return contract.Dashboard{ID: d.ID, UID: d.UID, ProjectID: d.ProjectID, Title: d.Title, Description: d.Description, Tags: d.Tags,
		Definition: d.Definition, Version: d.Version, CreatedBy: d.CreatedBy, UpdatedBy: d.UpdatedBy, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

// List lists the dashboards of the scope (definitions omitted).
func (s *Service) List(ctx context.Context, scope port.Scope) ([]contract.Dashboard, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	ds, err := s.store.Dashboards.List(ctx, scope.OrganizationID, scope.ProjectID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Dashboard, 0, len(ds))
	for _, d := range ds {
		x := DTO(d)
		x.Definition = nil
		out = append(out, x)
	}
	return out, nil
}

// Get returns a dashboard by ID or UID.
func (s *Service) Get(ctx context.Context, scope port.Scope, idOrUID string) (contract.Dashboard, error) {
	d, err := s.find(ctx, scope.OrganizationID, idOrUID)
	if err != nil {
		return contract.Dashboard{}, err
	}
	if _, err := auth.Require(ctx, d.OrganizationID, organization.PermRead); err != nil {
		return contract.Dashboard{}, err
	}
	return DTO(d), nil
}

func (s *Service) find(ctx context.Context, orgID, idOrUID string) (dashboard.Dashboard, error) {
	if d, err := s.store.Dashboards.Get(ctx, idOrUID); err == nil {
		if orgID != "" && d.OrganizationID != orgID {
			return d, domain.ErrNotFound
		}
		return d, nil
	}
	if orgID == "" {
		return dashboard.Dashboard{}, domain.ErrNotFound
	}
	return s.store.Dashboards.GetByUID(ctx, orgID, idOrUID)
}

// Create creates a dashboard in the scope's organization.
func (s *Service) Create(ctx context.Context, scope port.Scope, in contract.Dashboard) (contract.Dashboard, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermManageDashboards); err != nil {
		return contract.Dashboard{}, err
	}
	if in.ProjectID == "" {
		in.ProjectID = scope.ProjectID
	}
	if err := s.projectOf(ctx, scope.OrganizationID, in.ProjectID); err != nil {
		return contract.Dashboard{}, err
	}
	def, err := Validate(in.Definition)
	if err != nil {
		return contract.Dashboard{}, err
	}
	uid := in.UID
	if uid == "" {
		uid = SlugUID(in.Title)
		if _, err := s.store.Dashboards.GetByUID(ctx, scope.OrganizationID, uid); err == nil {
			uid = uid + "-" + application.NewID("x")[2:8]
		}
	}
	now, who := s.now(), s.principal(ctx)
	d := dashboard.Dashboard{ID: application.NewID("dsh"), OrganizationID: scope.OrganizationID, ProjectID: in.ProjectID, UID: uid,
		Title: strings.TrimSpace(in.Title), Description: in.Description, Tags: cleanTags(in.Tags), Definition: def, Version: 1,
		CreatedBy: who, UpdatedBy: who, CreatedAt: now, UpdatedAt: now}
	if err := d.Validate(); err != nil {
		return contract.Dashboard{}, err
	}
	if err := s.store.Dashboards.Create(ctx, d); err != nil {
		return contract.Dashboard{}, err
	}
	s.audit.Record(ctx, d.OrganizationID, "dashboard.create", d.ID, map[string]any{"title": d.Title, "uid": d.UID})
	return DTO(d), nil
}

// Update replaces a dashboard. in.Version must be the version the client
// edited (optimistic concurrency: conflicting edits fail with 409).
func (s *Service) Update(ctx context.Context, scope port.Scope, idOrUID string, in contract.Dashboard) (contract.Dashboard, error) {
	cur, err := s.find(ctx, scope.OrganizationID, idOrUID)
	if err != nil {
		return contract.Dashboard{}, err
	}
	if _, err := auth.Require(ctx, cur.OrganizationID, organization.PermManageDashboards); err != nil {
		return contract.Dashboard{}, err
	}
	if in.Version != 0 && in.Version != cur.Version {
		return contract.Dashboard{}, fmt.Errorf("%w: the dashboard was changed by someone else (version %d, yours %d); reload it", domain.ErrConflict, cur.Version, in.Version)
	}
	def, err := Validate(in.Definition)
	if err != nil {
		return contract.Dashboard{}, err
	}
	if in.ProjectID != cur.ProjectID {
		if err := s.projectOf(ctx, cur.OrganizationID, in.ProjectID); err != nil {
			return contract.Dashboard{}, err
		}
	}
	next := cur
	next.Title, next.Description, next.Tags, next.Definition, next.ProjectID = strings.TrimSpace(in.Title), in.Description, cleanTags(in.Tags), def, in.ProjectID
	if in.UID != "" {
		next.UID = in.UID
	}
	next.Version = cur.Version + 1
	next.UpdatedBy, next.UpdatedAt = s.principal(ctx), s.now()
	if err := next.Validate(); err != nil {
		return contract.Dashboard{}, err
	}
	if err := s.store.Dashboards.Update(ctx, next); err != nil {
		return contract.Dashboard{}, err
	}
	s.audit.Record(ctx, next.OrganizationID, "dashboard.update", next.ID, map[string]any{"version": next.Version})
	return DTO(next), nil
}

// Delete deletes a dashboard.
func (s *Service) Delete(ctx context.Context, scope port.Scope, idOrUID string) error {
	cur, err := s.find(ctx, scope.OrganizationID, idOrUID)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, cur.OrganizationID, organization.PermManageDashboards); err != nil {
		return err
	}
	if err := s.store.Dashboards.Delete(ctx, cur.ID); err != nil {
		return err
	}
	s.audit.Record(ctx, cur.OrganizationID, "dashboard.delete", cur.ID, map[string]any{"title": cur.Title})
	return nil
}

// Apply creates or replaces a dashboard by UID (dashboard-as-code).
func (s *Service) Apply(ctx context.Context, scope port.Scope, doc contract.DashboardDocument) (contract.Dashboard, bool, error) {
	if doc.Kind != "" && doc.Kind != "Dashboard" {
		return contract.Dashboard{}, false, fmt.Errorf("%w: kind must be Dashboard", domain.ErrInvalid)
	}
	if doc.UID == "" {
		doc.UID = SlugUID(doc.Title)
	}
	in := contract.Dashboard{UID: doc.UID, Title: doc.Title, Description: doc.Description, Tags: doc.Tags, Definition: doc.Definition, ProjectID: scope.ProjectID}
	if cur, err := s.store.Dashboards.GetByUID(ctx, scope.OrganizationID, doc.UID); err == nil {
		in.Version = cur.Version
		if scope.ProjectID == "" {
			in.ProjectID = cur.ProjectID
		}
		out, err := s.Update(ctx, scope, cur.ID, in)
		return out, false, err
	}
	out, err := s.Create(ctx, scope, in)
	return out, true, err
}

// Export returns the portable document of a dashboard.
func (s *Service) Export(ctx context.Context, scope port.Scope, idOrUID string) (contract.DashboardDocument, error) {
	d, err := s.Get(ctx, scope, idOrUID)
	if err != nil {
		return contract.DashboardDocument{}, err
	}
	return contract.DashboardDocument{APIVersion: "observepilot.io/v1", Kind: "Dashboard", UID: d.UID, Title: d.Title, Description: d.Description,
		Tags: d.Tags, Definition: d.Definition}, nil
}

// ImportGrafana converts and stores a Grafana dashboard.
func (s *Service) ImportGrafana(ctx context.Context, scope port.Scope, in contract.GrafanaImportRequest) (contract.ImportReport, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermManageDashboards); err != nil {
		return contract.ImportReport{}, err
	}
	conv, err := ConvertGrafana(in.Dashboard)
	if err != nil {
		return contract.ImportReport{}, err
	}
	if in.ProjectID != "" {
		scope.ProjectID = in.ProjectID
	}
	var out contract.Dashboard
	if existing, gerr := s.store.Dashboards.GetByUID(ctx, scope.OrganizationID, conv.UID); gerr == nil {
		if !in.Overwrite {
			return contract.ImportReport{}, fmt.Errorf("%w: a dashboard with uid %q exists (set overwrite)", domain.ErrConflict, conv.UID)
		}
		out, err = s.Update(ctx, scope, existing.ID, contract.Dashboard{UID: conv.UID, Title: conv.Title, Description: conv.Description, Tags: conv.Tags,
			Definition: conv.Definition, Version: existing.Version, ProjectID: existing.ProjectID})
	} else {
		out, err = s.Create(ctx, scope, contract.Dashboard{UID: conv.UID, Title: conv.Title, Description: conv.Description, Tags: conv.Tags, Definition: conv.Definition})
	}
	if err != nil {
		return contract.ImportReport{}, err
	}
	return contract.ImportReport{Dashboard: out, Panels: conv.Panels, Warnings: conv.Warnings}, nil
}

func cleanTags(tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || len(t) > 50 || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == 20 {
			break
		}
	}
	return out
}

// --- saved queries ------------------------------------------------------------------

// QueryDTO maps a saved query.
func QueryDTO(q dashboard.SavedQuery) contract.SavedQuery {
	return contract.SavedQuery{ID: q.ID, ProjectID: q.ProjectID, Name: q.Name, Description: q.Description, Kind: q.Kind, Query: q.Query,
		Options: q.Options, CreatedBy: q.CreatedBy, CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt}
}

// ListQueries lists saved queries (optionally of one kind).
func (s *Service) ListQueries(ctx context.Context, scope port.Scope, kind string) ([]contract.SavedQuery, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	qs, err := s.store.Dashboards.ListQueries(ctx, scope.OrganizationID, scope.ProjectID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]contract.SavedQuery, 0, len(qs))
	for _, q := range qs {
		out = append(out, QueryDTO(q))
	}
	return out, nil
}

// CreateQuery saves a query.
func (s *Service) CreateQuery(ctx context.Context, scope port.Scope, in contract.SavedQuery) (contract.SavedQuery, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermManageDashboards); err != nil {
		return contract.SavedQuery{}, err
	}
	if in.ProjectID == "" {
		in.ProjectID = scope.ProjectID
	}
	if err := s.projectOf(ctx, scope.OrganizationID, in.ProjectID); err != nil {
		return contract.SavedQuery{}, err
	}
	now := s.now()
	q := dashboard.SavedQuery{ID: application.NewID("sq"), OrganizationID: scope.OrganizationID, ProjectID: in.ProjectID, Name: strings.TrimSpace(in.Name),
		Description: in.Description, Kind: in.Kind, Query: in.Query, Options: in.Options, CreatedBy: s.principal(ctx), CreatedAt: now, UpdatedAt: now}
	if err := q.Validate(); err != nil {
		return contract.SavedQuery{}, err
	}
	if err := s.store.Dashboards.CreateQuery(ctx, q); err != nil {
		return contract.SavedQuery{}, err
	}
	return QueryDTO(q), nil
}

// UpdateQuery updates a saved query.
func (s *Service) UpdateQuery(ctx context.Context, scope port.Scope, id string, in contract.SavedQuery) (contract.SavedQuery, error) {
	cur, err := s.store.Dashboards.GetQuery(ctx, id)
	if err != nil || cur.OrganizationID != scope.OrganizationID {
		return contract.SavedQuery{}, domain.ErrNotFound
	}
	if _, err := auth.Require(ctx, cur.OrganizationID, organization.PermManageDashboards); err != nil {
		return contract.SavedQuery{}, err
	}
	cur.Name, cur.Description, cur.Kind, cur.Query, cur.Options, cur.UpdatedAt = strings.TrimSpace(in.Name), in.Description, in.Kind, in.Query, in.Options, s.now()
	if err := cur.Validate(); err != nil {
		return contract.SavedQuery{}, err
	}
	if err := s.store.Dashboards.UpdateQuery(ctx, cur); err != nil {
		return contract.SavedQuery{}, err
	}
	return QueryDTO(cur), nil
}

// DeleteQuery deletes a saved query.
func (s *Service) DeleteQuery(ctx context.Context, scope port.Scope, id string) error {
	cur, err := s.store.Dashboards.GetQuery(ctx, id)
	if err != nil || cur.OrganizationID != scope.OrganizationID {
		return domain.ErrNotFound
	}
	if _, err := auth.Require(ctx, cur.OrganizationID, organization.PermManageDashboards); err != nil {
		return err
	}
	return s.store.Dashboards.DeleteQuery(ctx, id)
}
