package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/dashboard"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/ingestkey"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/security"
)

// --- ingestion keys ------------------------------------------------------------------

type ingestKeyRepo struct{ db *sqlx.DB }

type ingestKeyRow struct {
	ID             string       `db:"id"`
	OrganizationID string       `db:"organization_id"`
	ProjectID      string       `db:"project_id"`
	Name           string       `db:"name"`
	Hint           string       `db:"hint"`
	Hash           string       `db:"hash"`
	CreatedBy      string       `db:"created_by"`
	CreatedAt      time.Time    `db:"created_at"`
	ExpiresAt      sql.NullTime `db:"expires_at"`
	RevokedAt      sql.NullTime `db:"revoked_at"`
	LastUsedAt     sql.NullTime `db:"last_used_at"`
}

func (r ingestKeyRow) domain() ingestkey.Key {
	return ingestkey.Key{ID: r.ID, OrganizationID: r.OrganizationID, ProjectID: r.ProjectID, Name: r.Name, Hint: r.Hint, Hash: r.Hash,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, ExpiresAt: ptrTime(r.ExpiresAt), RevokedAt: ptrTime(r.RevokedAt), LastUsedAt: ptrTime(r.LastUsedAt)}
}

func (r *ingestKeyRepo) Create(ctx context.Context, k ingestkey.Key) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO ingest_keys (id, organization_id, project_id, name, hint, hash, created_by, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, k.ID, k.OrganizationID, k.ProjectID, k.Name, k.Hint, k.Hash, k.CreatedBy, k.CreatedAt, nullTime(k.ExpiresAt))
	return mapErr(err)
}
func (r *ingestKeyRepo) Get(ctx context.Context, id string) (ingestkey.Key, error) {
	var row ingestKeyRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM ingest_keys WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *ingestKeyRepo) GetByHash(ctx context.Context, hash string) (ingestkey.Key, error) {
	var row ingestKeyRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM ingest_keys WHERE hash=$1`, hash)
	return row.domain(), mapErr(err)
}
func (r *ingestKeyRepo) List(ctx context.Context, orgID, projectID string) ([]ingestkey.Key, error) {
	var rows []ingestKeyRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM ingest_keys WHERE organization_id=$1 AND ($2='' OR project_id=$2) ORDER BY created_at DESC`, orgID, projectID); err != nil {
		return nil, mapErr(err)
	}
	out := make([]ingestkey.Key, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *ingestKeyRepo) Revoke(ctx context.Context, id string, at time.Time) error {
	res, err := r.db.ExecContext(ctx, `UPDATE ingest_keys SET revoked_at=$2 WHERE id=$1 AND revoked_at IS NULL`, id, at)
	return affected(res, err)
}
func (r *ingestKeyRepo) Touch(ctx context.Context, id string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE ingest_keys SET last_used_at=$2 WHERE id=$1`, id, at)
	return mapErr(err)
}

// --- settings ------------------------------------------------------------------------

type settingsRepo struct{ db *sqlx.DB }

func (r *settingsRepo) Get(ctx context.Context, orgID, projectID, key string) ([]byte, error) {
	var v []byte
	err := r.db.GetContext(ctx, &v, `SELECT value FROM tenant_settings WHERE organization_id=$1 AND project_id=$2 AND key=$3`, orgID, projectID, key)
	return v, mapErr(err)
}
func (r *settingsRepo) Put(ctx context.Context, orgID, projectID, key string, value []byte, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO tenant_settings (organization_id, project_id, key, value, updated_at) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (organization_id, project_id, key) DO UPDATE SET value=EXCLUDED.value, updated_at=EXCLUDED.updated_at`, orgID, projectID, key, value, at)
	return mapErr(err)
}

// --- dashboards ----------------------------------------------------------------------

type dashboardRepo struct{ db *sqlx.DB }

type dashboardRow struct {
	ID             string    `db:"id"`
	OrganizationID string    `db:"organization_id"`
	ProjectID      string    `db:"project_id"`
	UID            string    `db:"uid"`
	Title          string    `db:"title"`
	Description    string    `db:"description"`
	Tags           []byte    `db:"tags"`
	Definition     []byte    `db:"definition"`
	Version        int       `db:"version"`
	CreatedBy      string    `db:"created_by"`
	UpdatedBy      string    `db:"updated_by"`
	CreatedAt      time.Time `db:"created_at"`
	UpdatedAt      time.Time `db:"updated_at"`
}

func (r dashboardRow) domain() dashboard.Dashboard {
	var tags []string
	_ = json.Unmarshal(r.Tags, &tags)
	return dashboard.Dashboard{ID: r.ID, OrganizationID: r.OrganizationID, ProjectID: r.ProjectID, UID: r.UID, Title: r.Title,
		Description: r.Description, Tags: tags, Definition: json.RawMessage(r.Definition), Version: r.Version, CreatedBy: r.CreatedBy,
		UpdatedBy: r.UpdatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func jsonOr(b []byte, def string) []byte {
	if len(b) == 0 {
		return []byte(def)
	}
	return b
}

func tagsJSON(tags []string) []byte {
	if tags == nil {
		tags = []string{}
	}
	b, _ := json.Marshal(tags)
	return b
}

func (r *dashboardRepo) Create(ctx context.Context, d dashboard.Dashboard) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO dashboards (id, organization_id, project_id, uid, title, description, tags, definition, version, created_by, updated_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, d.ID, d.OrganizationID, d.ProjectID, d.UID, d.Title, d.Description, tagsJSON(d.Tags),
		jsonOr(d.Definition, "{}"), d.Version, d.CreatedBy, d.UpdatedBy, d.CreatedAt, d.UpdatedAt)
	return mapErr(err)
}
func (r *dashboardRepo) Update(ctx context.Context, d dashboard.Dashboard) error {
	res, err := r.db.ExecContext(ctx, `UPDATE dashboards SET project_id=$2, uid=$3, title=$4, description=$5, tags=$6, definition=$7, version=$8, updated_by=$9, updated_at=$10
		WHERE id=$1 AND version=$8-1`, d.ID, d.ProjectID, d.UID, d.Title, d.Description, tagsJSON(d.Tags), jsonOr(d.Definition, "{}"), d.Version, d.UpdatedBy, d.UpdatedAt)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, gerr := r.Get(ctx, d.ID); gerr != nil {
			return gerr
		}
		return domain.ErrConflict
	}
	return nil
}
func (r *dashboardRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM dashboards WHERE id=$1`, id)
	return affected(res, err)
}
func (r *dashboardRepo) Get(ctx context.Context, id string) (dashboard.Dashboard, error) {
	var row dashboardRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM dashboards WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *dashboardRepo) GetByUID(ctx context.Context, orgID, uid string) (dashboard.Dashboard, error) {
	var row dashboardRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM dashboards WHERE organization_id=$1 AND uid=$2`, orgID, uid)
	return row.domain(), mapErr(err)
}
func (r *dashboardRepo) List(ctx context.Context, orgID, projectID string) ([]dashboard.Dashboard, error) {
	var rows []dashboardRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM dashboards WHERE organization_id=$1 AND ($2='' OR project_id='' OR project_id=$2) ORDER BY title`, orgID, projectID); err != nil {
		return nil, mapErr(err)
	}
	out := make([]dashboard.Dashboard, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}

type savedQueryRow struct {
	ID             string    `db:"id"`
	OrganizationID string    `db:"organization_id"`
	ProjectID      string    `db:"project_id"`
	Name           string    `db:"name"`
	Description    string    `db:"description"`
	Kind           string    `db:"kind"`
	Query          string    `db:"query"`
	Options        []byte    `db:"options"`
	CreatedBy      string    `db:"created_by"`
	CreatedAt      time.Time `db:"created_at"`
	UpdatedAt      time.Time `db:"updated_at"`
}

func (r savedQueryRow) domain() dashboard.SavedQuery {
	return dashboard.SavedQuery{ID: r.ID, OrganizationID: r.OrganizationID, ProjectID: r.ProjectID, Name: r.Name, Description: r.Description,
		Kind: r.Kind, Query: r.Query, Options: json.RawMessage(r.Options), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (r *dashboardRepo) CreateQuery(ctx context.Context, q dashboard.SavedQuery) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO saved_queries (id, organization_id, project_id, name, description, kind, query, options, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, q.ID, q.OrganizationID, q.ProjectID, q.Name, q.Description, q.Kind, q.Query, jsonOr(q.Options, "{}"),
		q.CreatedBy, q.CreatedAt, q.UpdatedAt)
	return mapErr(err)
}
func (r *dashboardRepo) UpdateQuery(ctx context.Context, q dashboard.SavedQuery) error {
	res, err := r.db.ExecContext(ctx, `UPDATE saved_queries SET name=$2, description=$3, kind=$4, query=$5, options=$6, updated_at=$7 WHERE id=$1`,
		q.ID, q.Name, q.Description, q.Kind, q.Query, jsonOr(q.Options, "{}"), q.UpdatedAt)
	return affected(res, err)
}
func (r *dashboardRepo) DeleteQuery(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM saved_queries WHERE id=$1`, id)
	return affected(res, err)
}
func (r *dashboardRepo) GetQuery(ctx context.Context, id string) (dashboard.SavedQuery, error) {
	var row savedQueryRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM saved_queries WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *dashboardRepo) ListQueries(ctx context.Context, orgID, projectID, kind string) ([]dashboard.SavedQuery, error) {
	var rows []savedQueryRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM saved_queries WHERE organization_id=$1 AND ($2='' OR project_id='' OR project_id=$2) AND ($3='' OR kind=$3) ORDER BY name`,
		orgID, projectID, kind); err != nil {
		return nil, mapErr(err)
	}
	out := make([]dashboard.SavedQuery, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}

// --- security reports ----------------------------------------------------------------

type securityRepo struct{ db *sqlx.DB }

type securityRow struct {
	ServerID       string    `db:"server_id"`
	OrganizationID string    `db:"organization_id"`
	ProjectID      string    `db:"project_id"`
	AgentID        string    `db:"agent_id"`
	Hostname       string    `db:"hostname"`
	Score          int       `db:"score"`
	Critical       int       `db:"critical"`
	High           int       `db:"high"`
	Medium         int       `db:"medium"`
	Low            int       `db:"low"`
	CollectedAt    time.Time `db:"collected_at"`
	ReceivedAt     time.Time `db:"received_at"`
	Data           []byte    `db:"data"`
}

func (r securityRow) domain() security.Report {
	return security.Report{ServerID: r.ServerID, OrganizationID: r.OrganizationID, ProjectID: r.ProjectID, AgentID: r.AgentID, Hostname: r.Hostname,
		Score: r.Score, Critical: r.Critical, High: r.High, Medium: r.Medium, Low: r.Low, CollectedAt: r.CollectedAt, ReceivedAt: r.ReceivedAt,
		Data: json.RawMessage(r.Data)}
}

func (r *securityRepo) Put(ctx context.Context, x security.Report) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO security_reports (server_id, organization_id, project_id, agent_id, hostname, score, critical, high, medium, low, collected_at, received_at, data)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (server_id) DO UPDATE SET organization_id=EXCLUDED.organization_id, project_id=EXCLUDED.project_id, agent_id=EXCLUDED.agent_id,
		hostname=EXCLUDED.hostname, score=EXCLUDED.score, critical=EXCLUDED.critical, high=EXCLUDED.high, medium=EXCLUDED.medium, low=EXCLUDED.low,
		collected_at=EXCLUDED.collected_at, received_at=EXCLUDED.received_at, data=EXCLUDED.data`,
		x.ServerID, x.OrganizationID, x.ProjectID, x.AgentID, x.Hostname, x.Score, x.Critical, x.High, x.Medium, x.Low, x.CollectedAt, x.ReceivedAt, jsonOr(x.Data, "{}"))
	return mapErr(err)
}
func (r *securityRepo) Get(ctx context.Context, serverID string) (security.Report, error) {
	var row securityRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM security_reports WHERE server_id=$1`, serverID)
	return row.domain(), mapErr(err)
}
func (r *securityRepo) List(ctx context.Context, orgID, projectID string) ([]security.Report, error) {
	var rows []securityRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM security_reports WHERE organization_id=$1 AND ($2='' OR project_id=$2) ORDER BY score, hostname`, orgID, projectID); err != nil {
		return nil, mapErr(err)
	}
	out := make([]security.Report, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *securityRepo) Delete(ctx context.Context, serverID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM security_reports WHERE server_id=$1`, serverID)
	return mapErr(err)
}
