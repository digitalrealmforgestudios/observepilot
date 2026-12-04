package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/project"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/user"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// --- organizations ------------------------------------------------------------------

type orgRepo struct{ db *sqlx.DB }

type orgRow struct {
	ID            string    `db:"id"`
	Slug          string    `db:"slug"`
	Name          string    `db:"name"`
	MaxServers    int       `db:"max_servers"`
	IngestRPS     int       `db:"ingest_rps"`
	RetentionDays int       `db:"retention_days"`
	CreatedAt     time.Time `db:"created_at"`
}

func (r orgRow) domain() organization.Organization {
	return organization.Organization{ID: r.ID, Slug: r.Slug, Name: r.Name, CreatedAt: r.CreatedAt,
		Quota: organization.Quota{MaxServers: r.MaxServers, IngestRPS: r.IngestRPS, RetentionDays: r.RetentionDays}}
}

func (r *orgRepo) Create(ctx context.Context, o organization.Organization) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO organizations (id, slug, name, max_servers, ingest_rps, retention_days, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		o.ID, o.Slug, o.Name, o.Quota.MaxServers, o.Quota.IngestRPS, o.Quota.RetentionDays, o.CreatedAt)
	return mapErr(err)
}
func (r *orgRepo) get(ctx context.Context, where string, arg any) (organization.Organization, error) {
	var row orgRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM organizations WHERE `+where+` = $1`, arg)
	return row.domain(), mapErr(err)
}
func (r *orgRepo) Get(ctx context.Context, id string) (organization.Organization, error) {
	return r.get(ctx, "id", id)
}
func (r *orgRepo) GetBySlug(ctx context.Context, slug string) (organization.Organization, error) {
	return r.get(ctx, "slug", slug)
}
func (r *orgRepo) List(ctx context.Context) ([]organization.Organization, error) {
	var rows []orgRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM organizations ORDER BY slug`); err != nil {
		return nil, mapErr(err)
	}
	out := make([]organization.Organization, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *orgRepo) UpdateQuota(ctx context.Context, id string, q organization.Quota) error {
	res, err := r.db.ExecContext(ctx, `UPDATE organizations SET max_servers=$2, ingest_rps=$3, retention_days=$4 WHERE id=$1`, id, q.MaxServers, q.IngestRPS, q.RetentionDays)
	return affected(res, err)
}
func (r *orgRepo) AddMember(ctx context.Context, m organization.Membership) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO memberships (organization_id, user_id, role, created_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (organization_id, user_id) DO UPDATE SET role = EXCLUDED.role`, m.OrganizationID, m.UserID, string(m.Role), m.CreatedAt)
	return mapErr(err)
}
func (r *orgRepo) RemoveMember(ctx context.Context, orgID, userID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM memberships WHERE organization_id=$1 AND user_id=$2`, orgID, userID)
	return mapErr(err)
}

type memberRow struct {
	OrganizationID string    `db:"organization_id"`
	UserID         string    `db:"user_id"`
	Role           string    `db:"role"`
	CreatedAt      time.Time `db:"created_at"`
}

func (m memberRow) domain() organization.Membership {
	return organization.Membership{OrganizationID: m.OrganizationID, UserID: m.UserID, Role: organization.Role(m.Role), CreatedAt: m.CreatedAt}
}
func (r *orgRepo) members(ctx context.Context, q string, args ...any) ([]organization.Membership, error) {
	var rows []memberRow
	if err := r.db.SelectContext(ctx, &rows, q, args...); err != nil {
		return nil, mapErr(err)
	}
	out := make([]organization.Membership, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *orgRepo) Membership(ctx context.Context, orgID, userID string) (organization.Membership, error) {
	var row memberRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM memberships WHERE organization_id=$1 AND user_id=$2`, orgID, userID)
	return row.domain(), mapErr(err)
}
func (r *orgRepo) MembershipsForUser(ctx context.Context, userID string) ([]organization.Membership, error) {
	return r.members(ctx, `SELECT * FROM memberships WHERE user_id=$1`, userID)
}
func (r *orgRepo) Members(ctx context.Context, orgID string) ([]organization.Membership, error) {
	return r.members(ctx, `SELECT * FROM memberships WHERE organization_id=$1 ORDER BY created_at`, orgID)
}

// --- projects / users -------------------------------------------------------------------

type projectRepo struct{ db *sqlx.DB }

type projectRow struct {
	ID             string    `db:"id"`
	OrganizationID string    `db:"organization_id"`
	Slug           string    `db:"slug"`
	Name           string    `db:"name"`
	CreatedAt      time.Time `db:"created_at"`
}

func (p projectRow) domain() project.Project {
	return project.Project{ID: p.ID, OrganizationID: p.OrganizationID, Slug: p.Slug, Name: p.Name, CreatedAt: p.CreatedAt}
}

func (r *projectRepo) Create(ctx context.Context, p project.Project) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO projects (id, organization_id, slug, name, created_at) VALUES ($1,$2,$3,$4,$5)`, p.ID, p.OrganizationID, p.Slug, p.Name, p.CreatedAt)
	return mapErr(err)
}
func (r *projectRepo) Get(ctx context.Context, id string) (project.Project, error) {
	var row projectRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM projects WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *projectRepo) ListByOrg(ctx context.Context, orgID string) ([]project.Project, error) {
	var rows []projectRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM projects WHERE organization_id=$1 ORDER BY slug`, orgID); err != nil {
		return nil, mapErr(err)
	}
	out := make([]project.Project, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}

type userRepo struct{ db *sqlx.DB }

func (r *userRepo) Upsert(ctx context.Context, u user.User) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO users (id, email, name, last_login) VALUES ($1,$2,$3,$4)
		ON CONFLICT (id) DO UPDATE SET email=EXCLUDED.email, name=EXCLUDED.name, last_login=EXCLUDED.last_login`, u.ID, u.Email, u.Name, u.LastLogin)
	return mapErr(err)
}
func (r *userRepo) Get(ctx context.Context, id string) (user.User, error) {
	var row struct {
		ID        string       `db:"id"`
		Email     string       `db:"email"`
		Name      string       `db:"name"`
		CreatedAt time.Time    `db:"created_at"`
		LastLogin sql.NullTime `db:"last_login"`
	}
	err := r.db.GetContext(ctx, &row, `SELECT * FROM users WHERE id=$1`, id)
	return user.User{ID: row.ID, Email: row.Email, Name: row.Name, CreatedAt: row.CreatedAt, LastLogin: row.LastLogin.Time}, mapErr(err)
}

// --- enrollment tokens ------------------------------------------------------------------

type tokenRepo struct{ db *sqlx.DB }

type tokenRow struct {
	ID             string         `db:"id"`
	OrganizationID string         `db:"organization_id"`
	ProjectID      string         `db:"project_id"`
	TokenHash      string         `db:"token_hash"`
	Description    string         `db:"description"`
	Labels         JSONMap        `db:"labels"`
	ExpiresAt      time.Time      `db:"expires_at"`
	UsedAt         sql.NullTime   `db:"used_at"`
	UsedByAgent    sql.NullString `db:"used_by_agent"`
	RevokedAt      sql.NullTime   `db:"revoked_at"`
	CreatedBy      string         `db:"created_by"`
	CreatedAt      time.Time      `db:"created_at"`
}

func (t tokenRow) domain() agent.EnrollmentToken {
	return agent.EnrollmentToken{ID: t.ID, OrganizationID: t.OrganizationID, ProjectID: t.ProjectID, TokenHash: t.TokenHash, Description: t.Description,
		Labels: t.Labels, ExpiresAt: t.ExpiresAt, UsedAt: ptrTime(t.UsedAt), UsedByAgent: t.UsedByAgent.String, RevokedAt: ptrTime(t.RevokedAt),
		CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt}
}

func (r *tokenRepo) Create(ctx context.Context, t agent.EnrollmentToken) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO enrollment_tokens (id, organization_id, project_id, token_hash, description, labels, expires_at, created_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, t.ID, t.OrganizationID, t.ProjectID, t.TokenHash, t.Description, JSONMap(t.Labels), t.ExpiresAt, t.CreatedBy, t.CreatedAt)
	return mapErr(err)
}
func (r *tokenRepo) Get(ctx context.Context, id string) (agent.EnrollmentToken, error) {
	var row tokenRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM enrollment_tokens WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *tokenRepo) GetByHash(ctx context.Context, hash string) (agent.EnrollmentToken, error) {
	var row tokenRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM enrollment_tokens WHERE token_hash=$1`, hash)
	return row.domain(), mapErr(err)
}
func (r *tokenRepo) Consume(ctx context.Context, id, agentID string, at time.Time) error {
	// Atomic single-use: only one concurrent enrollment can succeed.
	res, err := r.db.ExecContext(ctx, `UPDATE enrollment_tokens SET used_at=$2, used_by_agent=$3
		WHERE id=$1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > $2`, id, at, agentID)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return domain.ErrConflict
	}
	return nil
}
func (r *tokenRepo) Revoke(ctx context.Context, id string, at time.Time) error {
	res, err := r.db.ExecContext(ctx, `UPDATE enrollment_tokens SET revoked_at=$2 WHERE id=$1 AND revoked_at IS NULL`, id, at)
	return affected(res, err)
}
func (r *tokenRepo) ListByProject(ctx context.Context, projectID string) ([]agent.EnrollmentToken, error) {
	var rows []tokenRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM enrollment_tokens WHERE project_id=$1 ORDER BY created_at DESC LIMIT 500`, projectID); err != nil {
		return nil, mapErr(err)
	}
	out := make([]agent.EnrollmentToken, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}

// --- agents ---------------------------------------------------------------------------------

type agentRepo struct{ db *sqlx.DB }

type agentRow struct {
	ID                  string       `db:"id"`
	OrganizationID      string       `db:"organization_id"`
	ProjectID           string       `db:"project_id"`
	ServerID            string       `db:"server_id"`
	Hostname            string       `db:"hostname"`
	HostID              string       `db:"host_id"`
	Mode                string       `db:"mode"`
	Version             string       `db:"version"`
	DesiredVersion      string       `db:"desired_version"`
	CredentialHash      string       `db:"credential_hash"`
	PrevCredentialHash  string       `db:"prev_credential_hash"`
	CredentialExpiresAt time.Time    `db:"credential_expires_at"`
	RotateRequested     bool         `db:"rotate_requested"`
	LastHeartbeat       sql.NullTime `db:"last_heartbeat"`
	AppliedConfig       int64        `db:"applied_config"`
	Status              []byte       `db:"status"`
	RevokedAt           sql.NullTime `db:"revoked_at"`
	CreatedAt           time.Time    `db:"created_at"`
	UpdatedAt           time.Time    `db:"updated_at"`
}

func (a agentRow) domain() agent.Agent {
	return agent.Agent{ID: a.ID, OrganizationID: a.OrganizationID, ProjectID: a.ProjectID, ServerID: a.ServerID, Hostname: a.Hostname, HostID: a.HostID,
		Mode: a.Mode, Version: a.Version, DesiredVersion: a.DesiredVersion, CredentialHash: a.CredentialHash, PrevCredentialHash: a.PrevCredentialHash,
		CredentialExpiresAt: a.CredentialExpiresAt, RotateRequested: a.RotateRequested, LastHeartbeat: ptrTime(a.LastHeartbeat),
		AppliedConfig: a.AppliedConfig, StatusJSON: a.Status, RevokedAt: ptrTime(a.RevokedAt), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

func statusArg(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func (r *agentRepo) Create(ctx context.Context, a agent.Agent) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO agents (id, organization_id, project_id, server_id, hostname, host_id, mode, version, desired_version,
		credential_hash, prev_credential_hash, credential_expires_at, rotate_requested, last_heartbeat, applied_config, status, revoked_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17,$18,$19)`,
		a.ID, a.OrganizationID, a.ProjectID, a.ServerID, a.Hostname, a.HostID, a.Mode, a.Version, a.DesiredVersion, a.CredentialHash, a.PrevCredentialHash,
		a.CredentialExpiresAt, a.RotateRequested, nullTime(a.LastHeartbeat), a.AppliedConfig, statusArg(a.StatusJSON), nullTime(a.RevokedAt), a.CreatedAt, a.UpdatedAt)
	return mapErr(err)
}
func (r *agentRepo) Get(ctx context.Context, id string) (agent.Agent, error) {
	var row agentRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM agents WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *agentRepo) Update(ctx context.Context, a agent.Agent) error {
	res, err := r.db.ExecContext(ctx, `UPDATE agents SET server_id=$2, hostname=$3, host_id=$4, mode=$5, version=$6, desired_version=$7, credential_hash=$8,
		prev_credential_hash=$9, credential_expires_at=$10, rotate_requested=$11, last_heartbeat=$12, applied_config=$13, status=$14::jsonb, revoked_at=$15, updated_at=$16
		WHERE id=$1`, a.ID, a.ServerID, a.Hostname, a.HostID, a.Mode, a.Version, a.DesiredVersion, a.CredentialHash, a.PrevCredentialHash,
		a.CredentialExpiresAt, a.RotateRequested, nullTime(a.LastHeartbeat), a.AppliedConfig, statusArg(a.StatusJSON), nullTime(a.RevokedAt), a.UpdatedAt)
	return affected(res, err)
}
func (r *agentRepo) List(ctx context.Context, orgID, projectID string) ([]agent.Agent, error) {
	var rows []agentRow
	err := r.db.SelectContext(ctx, &rows, `SELECT * FROM agents WHERE organization_id=$1 AND ($2 = '' OR project_id=$2) ORDER BY hostname`, orgID, projectID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]agent.Agent, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *agentRepo) ListStale(ctx context.Context, before time.Time) ([]agent.Agent, error) {
	var rows []agentRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM agents WHERE revoked_at IS NULL AND last_heartbeat < $1`, before); err != nil {
		return nil, mapErr(err)
	}
	out := make([]agent.Agent, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}

// --- servers --------------------------------------------------------------------------------

type serverRepo struct{ db *sqlx.DB }

type serverRow struct {
	ID             string       `db:"id"`
	OrganizationID string       `db:"organization_id"`
	ProjectID      string       `db:"project_id"`
	Name           string       `db:"name"`
	Hostname       string       `db:"hostname"`
	HostID         string       `db:"host_id"`
	OS             string       `db:"os"`
	Platform       string       `db:"platform"`
	Arch           string       `db:"arch"`
	Labels         JSONMap      `db:"labels"`
	AgentID        string       `db:"agent_id"`
	LastHeartbeat  sql.NullTime `db:"last_heartbeat"`
	AgentVersion   string       `db:"agent_version"`
	CreatedAt      time.Time    `db:"created_at"`
	UpdatedAt      time.Time    `db:"updated_at"`
}

func (s serverRow) domain() server.Server {
	return server.Server{ID: s.ID, OrganizationID: s.OrganizationID, ProjectID: s.ProjectID, Name: s.Name, Hostname: s.Hostname, HostID: s.HostID,
		OS: s.OS, Platform: s.Platform, Arch: s.Arch, Labels: s.Labels, AgentID: s.AgentID, LastHeartbeat: ptrTime(s.LastHeartbeat),
		AgentVersion: s.AgentVersion, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}

func (r *serverRepo) Create(ctx context.Context, s server.Server) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO servers (id, organization_id, project_id, name, hostname, host_id, os, platform, arch, labels, agent_id, last_heartbeat, agent_version, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, s.ID, s.OrganizationID, s.ProjectID, s.Name, s.Hostname, s.HostID, s.OS, s.Platform, s.Arch,
		JSONMap(s.Labels), s.AgentID, nullTime(s.LastHeartbeat), s.AgentVersion, s.CreatedAt, s.UpdatedAt)
	return mapErr(err)
}
func (r *serverRepo) Get(ctx context.Context, id string) (server.Server, error) {
	var row serverRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM servers WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *serverRepo) FindByHost(ctx context.Context, projectID, hostID string) (server.Server, error) {
	var row serverRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM servers WHERE project_id=$1 AND host_id=$2`, projectID, hostID)
	return row.domain(), mapErr(err)
}
func (r *serverRepo) Update(ctx context.Context, s server.Server) error {
	res, err := r.db.ExecContext(ctx, `UPDATE servers SET name=$2, hostname=$3, os=$4, platform=$5, arch=$6, labels=$7, agent_id=$8, last_heartbeat=$9, agent_version=$10, updated_at=$11 WHERE id=$1`,
		s.ID, s.Name, s.Hostname, s.OS, s.Platform, s.Arch, JSONMap(s.Labels), s.AgentID, nullTime(s.LastHeartbeat), s.AgentVersion, s.UpdatedAt)
	return affected(res, err)
}
func (r *serverRepo) List(ctx context.Context, f server.Filter) ([]server.Server, int, error) {
	where := `organization_id=$1 AND ($2 = '' OR project_id=$2) AND ($3 = '' OR name ILIKE '%'||$3||'%' OR hostname ILIKE '%'||$3||'%' OR id=$3)`
	var total int
	if err := r.db.GetContext(ctx, &total, `SELECT count(*) FROM servers WHERE `+where, f.OrganizationID, f.ProjectID, f.Search); err != nil {
		return nil, 0, mapErr(err)
	}
	var rows []serverRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM servers WHERE `+where+` ORDER BY name LIMIT $4 OFFSET $5`,
		f.OrganizationID, f.ProjectID, f.Search, limitOr(f.Limit, 100), f.Offset); err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]server.Server, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, total, nil
}
func (r *serverRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM servers WHERE id=$1`, id)
	return mapErr(err)
}
func (r *serverRepo) Count(ctx context.Context, orgID string) (int, error) {
	var n int
	err := r.db.GetContext(ctx, &n, `SELECT count(*) FROM servers WHERE organization_id=$1`, orgID)
	return n, mapErr(err)
}

// --- configs / releases / audit ------------------------------------------------------------

type configRepo struct{ db *sqlx.DB }

func (r *configRepo) Get(ctx context.Context, projectID, agentID string) (agent.RemoteConfig, error) {
	var row struct {
		ProjectID string    `db:"project_id"`
		AgentID   string    `db:"agent_id"`
		Version   int64     `db:"version"`
		Document  []byte    `db:"document"`
		UpdatedBy string    `db:"updated_by"`
		UpdatedAt time.Time `db:"updated_at"`
	}
	err := r.db.GetContext(ctx, &row, `SELECT * FROM agent_configs WHERE project_id=$1 AND agent_id=$2`, projectID, agentID)
	return agent.RemoteConfig{ProjectID: row.ProjectID, AgentID: row.AgentID, Version: row.Version, Document: row.Document, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt}, mapErr(err)
}
func (r *configRepo) Put(ctx context.Context, c agent.RemoteConfig) (agent.RemoteConfig, error) {
	err := r.db.GetContext(ctx, &c.Version, `INSERT INTO agent_configs (project_id, agent_id, version, document, updated_by, updated_at)
		VALUES ($1,$2,1,$3::jsonb,$4,$5)
		ON CONFLICT (project_id, agent_id) DO UPDATE SET version = agent_configs.version + 1, document = EXCLUDED.document,
		updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
		RETURNING version`, c.ProjectID, c.AgentID, string(c.Document), c.UpdatedBy, c.UpdatedAt)
	return c, mapErr(err)
}

type releaseRepo struct{ db *sqlx.DB }

func (r *releaseRepo) Find(ctx context.Context, version, os, arch string) (agent.Release, error) {
	var rel agent.Release
	err := r.db.QueryRowxContext(ctx, `SELECT version, os, arch, url, sha256 FROM agent_releases WHERE version=$1 AND os=$2 AND arch=$3`, version, os, arch).
		Scan(&rel.Version, &rel.OS, &rel.Arch, &rel.URL, &rel.SHA256)
	return rel, mapErr(err)
}
func (r *releaseRepo) Put(ctx context.Context, rel agent.Release) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO agent_releases (version, os, arch, url, sha256) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (version, os, arch) DO UPDATE SET url=EXCLUDED.url, sha256=EXCLUDED.sha256`, rel.Version, rel.OS, rel.Arch, rel.URL, rel.SHA256)
	return mapErr(err)
}

type auditRepo struct{ db *sqlx.DB }

func (r *auditRepo) Append(ctx context.Context, e contract.AuditLog) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO audit_logs (id, organization_id, actor, actor_type, action, target, metadata, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		e.ID, e.OrganizationID, e.Actor, e.ActorType, e.Action, e.Target, JSONAny(e.Metadata), e.CreatedAt)
	return mapErr(err)
}
func (r *auditRepo) List(ctx context.Context, orgID string, limit int) ([]contract.AuditLog, error) {
	rows, err := r.db.QueryxContext(ctx, `SELECT id, organization_id, actor, actor_type, action, target, metadata, created_at FROM audit_logs
		WHERE organization_id=$1 ORDER BY created_at DESC LIMIT $2`, orgID, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []contract.AuditLog
	for rows.Next() {
		var e contract.AuditLog
		var meta JSONAny
		if err := rows.Scan(&e.ID, &e.OrganizationID, &e.Actor, &e.ActorType, &e.Action, &e.Target, &meta, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Metadata = meta
		out = append(out, e)
	}
	return out, rows.Err()
}
func (r *auditRepo) PurgeBefore(ctx context.Context, before time.Time) (int, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM audit_logs WHERE created_at < $1`, before)
	if err != nil {
		return 0, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func limitOr(l, def int) int {
	if l <= 0 {
		return def
	}
	return l
}

// placeholders renders $n,$n+1,... for IN lists.
func placeholders(start, n int) string {
	ps := make([]string, n)
	for i := range ps {
		ps[i] = fmt.Sprintf("$%d", start+i)
	}
	return strings.Join(ps, ",")
}
