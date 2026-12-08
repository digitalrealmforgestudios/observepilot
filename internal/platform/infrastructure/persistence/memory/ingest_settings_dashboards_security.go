package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/dashboard"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/ingestkey"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/security"
)

// IngestKeyRepo is the in-memory port.IngestKeyRepository.
type IngestKeyRepo struct {
	mu   sync.RWMutex
	keys map[string]ingestkey.Key
}

// NewIngestKeyRepo creates an empty repository.
func NewIngestKeyRepo() *IngestKeyRepo { return &IngestKeyRepo{keys: map[string]ingestkey.Key{}} }

func (r *IngestKeyRepo) Create(_ context.Context, k ingestkey.Key) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.keys {
		if x.Hash == k.Hash {
			return domain.ErrConflict
		}
	}
	r.keys[k.ID] = k
	return nil
}
func (r *IngestKeyRepo) Get(_ context.Context, id string) (ingestkey.Key, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	k, ok := r.keys[id]
	if !ok {
		return k, domain.ErrNotFound
	}
	return k, nil
}
func (r *IngestKeyRepo) GetByHash(_ context.Context, hash string) (ingestkey.Key, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, k := range r.keys {
		if k.Hash == hash {
			return k, nil
		}
	}
	return ingestkey.Key{}, domain.ErrNotFound
}
func (r *IngestKeyRepo) List(_ context.Context, orgID, projectID string) ([]ingestkey.Key, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []ingestkey.Key
	for _, k := range r.keys {
		if k.OrganizationID == orgID && (projectID == "" || k.ProjectID == projectID) {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (r *IngestKeyRepo) Revoke(_ context.Context, id string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, ok := r.keys[id]
	if !ok || k.RevokedAt != nil {
		return domain.ErrNotFound
	}
	k.RevokedAt = &at
	r.keys[id] = k
	return nil
}
func (r *IngestKeyRepo) Touch(_ context.Context, id string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if k, ok := r.keys[id]; ok {
		k.LastUsedAt = &at
		r.keys[id] = k
	}
	return nil
}

// SettingsRepo is the in-memory port.SettingsRepository.
type SettingsRepo struct {
	mu sync.RWMutex
	m  map[string][]byte
}

// NewSettingsRepo creates an empty repository.
func NewSettingsRepo() *SettingsRepo { return &SettingsRepo{m: map[string][]byte{}} }

func (r *SettingsRepo) Get(_ context.Context, orgID, projectID, key string) ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.m[orgID+"|"+projectID+"|"+key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return append([]byte(nil), v...), nil
}
func (r *SettingsRepo) Put(_ context.Context, orgID, projectID, key string, value []byte, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[orgID+"|"+projectID+"|"+key] = append([]byte(nil), value...)
	return nil
}

// DashboardRepo is the in-memory port.DashboardRepository.
type DashboardRepo struct {
	mu      sync.RWMutex
	dash    map[string]dashboard.Dashboard
	queries map[string]dashboard.SavedQuery
}

// NewDashboardRepo creates an empty repository.
func NewDashboardRepo() *DashboardRepo {
	return &DashboardRepo{dash: map[string]dashboard.Dashboard{}, queries: map[string]dashboard.SavedQuery{}}
}

func (r *DashboardRepo) Create(_ context.Context, d dashboard.Dashboard) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.dash {
		if x.OrganizationID == d.OrganizationID && x.UID == d.UID {
			return domain.ErrConflict
		}
	}
	r.dash[d.ID] = d
	return nil
}
func (r *DashboardRepo) Update(_ context.Context, d dashboard.Dashboard) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.dash[d.ID]
	if !ok {
		return domain.ErrNotFound
	}
	if cur.Version != d.Version-1 {
		return domain.ErrConflict
	}
	for _, x := range r.dash {
		if x.ID != d.ID && x.OrganizationID == d.OrganizationID && x.UID == d.UID {
			return domain.ErrConflict
		}
	}
	d.CreatedAt, d.CreatedBy = cur.CreatedAt, cur.CreatedBy
	r.dash[d.ID] = d
	return nil
}
func (r *DashboardRepo) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.dash[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.dash, id)
	return nil
}
func (r *DashboardRepo) Get(_ context.Context, id string) (dashboard.Dashboard, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.dash[id]
	if !ok {
		return d, domain.ErrNotFound
	}
	return d, nil
}
func (r *DashboardRepo) GetByUID(_ context.Context, orgID, uid string) (dashboard.Dashboard, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, d := range r.dash {
		if d.OrganizationID == orgID && d.UID == uid {
			return d, nil
		}
	}
	return dashboard.Dashboard{}, domain.ErrNotFound
}
func (r *DashboardRepo) List(_ context.Context, orgID, projectID string) ([]dashboard.Dashboard, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []dashboard.Dashboard
	for _, d := range r.dash {
		if d.OrganizationID == orgID && (projectID == "" || d.ProjectID == "" || d.ProjectID == projectID) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}
func (r *DashboardRepo) CreateQuery(_ context.Context, q dashboard.SavedQuery) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queries[q.ID] = q
	return nil
}
func (r *DashboardRepo) UpdateQuery(_ context.Context, q dashboard.SavedQuery) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.queries[q.ID]
	if !ok {
		return domain.ErrNotFound
	}
	q.CreatedAt, q.CreatedBy, q.OrganizationID, q.ProjectID = cur.CreatedAt, cur.CreatedBy, cur.OrganizationID, cur.ProjectID
	r.queries[q.ID] = q
	return nil
}
func (r *DashboardRepo) DeleteQuery(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.queries[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.queries, id)
	return nil
}
func (r *DashboardRepo) GetQuery(_ context.Context, id string) (dashboard.SavedQuery, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	q, ok := r.queries[id]
	if !ok {
		return q, domain.ErrNotFound
	}
	return q, nil
}
func (r *DashboardRepo) ListQueries(_ context.Context, orgID, projectID, kind string) ([]dashboard.SavedQuery, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []dashboard.SavedQuery
	for _, q := range r.queries {
		if q.OrganizationID == orgID && (projectID == "" || q.ProjectID == "" || q.ProjectID == projectID) && (kind == "" || q.Kind == kind) {
			out = append(out, q)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SecurityRepo is the in-memory port.SecurityRepository.
type SecurityRepo struct {
	mu sync.RWMutex
	m  map[string]security.Report
}

// NewSecurityRepo creates an empty repository.
func NewSecurityRepo() *SecurityRepo { return &SecurityRepo{m: map[string]security.Report{}} }

func (r *SecurityRepo) Put(_ context.Context, x security.Report) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[x.ServerID] = x
	return nil
}
func (r *SecurityRepo) Get(_ context.Context, serverID string) (security.Report, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	x, ok := r.m[serverID]
	if !ok {
		return x, domain.ErrNotFound
	}
	return x, nil
}
func (r *SecurityRepo) List(_ context.Context, orgID, projectID string) ([]security.Report, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []security.Report
	for _, x := range r.m {
		if x.OrganizationID == orgID && (projectID == "" || x.ProjectID == projectID) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score < out[j].Score
		}
		return out[i].Hostname < out[j].Hostname
	})
	return out, nil
}
func (r *SecurityRepo) Delete(_ context.Context, serverID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.m, serverID)
	return nil
}
