package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
)

// --- resources ------------------------------------------------------------------------------

type resourceRepo struct{ db *sqlx.DB }

type resourceRow struct {
	ID             string       `db:"id"`
	OrganizationID string       `db:"organization_id"`
	ProjectID      string       `db:"project_id"`
	AgentID        string       `db:"agent_id"`
	ServerID       string       `db:"server_id"`
	Type           string       `db:"type"`
	NativeID       string       `db:"native_id"`
	Name           string       `db:"name"`
	HostID         string       `db:"host_id"`
	ParentID       string       `db:"parent_id"`
	State          string       `db:"state"`
	Attributes     JSONMap      `db:"attributes"`
	FirstSeen      time.Time    `db:"first_seen"`
	LastSeen       time.Time    `db:"last_seen"`
	RemovedAt      sql.NullTime `db:"removed_at"`
}

func (r resourceRow) domain() resource.Resource {
	return resource.Resource{ID: r.ID, OrganizationID: r.OrganizationID, ProjectID: r.ProjectID, AgentID: r.AgentID, ServerID: r.ServerID,
		Type: r.Type, NativeID: r.NativeID, Name: r.Name, HostID: r.HostID, ParentID: r.ParentID, State: r.State, Attributes: r.Attributes,
		FirstSeen: r.FirstSeen, LastSeen: r.LastSeen, RemovedAt: ptrTime(r.RemovedAt)}
}

// Upsert inserts / updates resources in batches. The organization_id guard
// in the conflict clause prevents cross-tenant overwrites.
func (r *resourceRepo) Upsert(ctx context.Context, rs []resource.Resource) error {
	const batch = 500
	for start := 0; start < len(rs); start += batch {
		end := min(start+batch, len(rs))
		var sb strings.Builder
		args := make([]any, 0, (end-start)*14)
		sb.WriteString(`INSERT INTO resources (id, organization_id, project_id, agent_id, server_id, type, native_id, name, host_id, parent_id, state, attributes, first_seen, last_seen) VALUES `)
		for i, x := range rs[start:end] {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString("(" + placeholders(len(args)+1, 14) + ")")
			args = append(args, x.ID, x.OrganizationID, x.ProjectID, x.AgentID, x.ServerID, x.Type, x.NativeID, x.Name, x.HostID, x.ParentID, x.State,
				JSONMap(x.Attributes), x.FirstSeen, x.LastSeen)
		}
		sb.WriteString(` ON CONFLICT (id) DO UPDATE SET agent_id=EXCLUDED.agent_id, server_id=EXCLUDED.server_id, type=EXCLUDED.type, native_id=EXCLUDED.native_id,
			name=EXCLUDED.name, host_id=EXCLUDED.host_id, parent_id=EXCLUDED.parent_id, state=EXCLUDED.state, attributes=EXCLUDED.attributes,
			first_seen=LEAST(resources.first_seen, EXCLUDED.first_seen), last_seen=EXCLUDED.last_seen, removed_at=NULL
			WHERE resources.organization_id = EXCLUDED.organization_id`)
		if _, err := r.db.ExecContext(ctx, sb.String(), args...); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

func (r *resourceRepo) MarkRemoved(ctx context.Context, agentID string, ids []string, at time.Time) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	q, args, err := sqlx.In(`UPDATE resources SET removed_at=?, state='removed' WHERE agent_id=? AND removed_at IS NULL AND id IN (?)`, at, agentID, ids)
	if err != nil {
		return 0, err
	}
	res, err := r.db.ExecContext(ctx, r.db.Rebind(q), args...)
	if err != nil {
		return 0, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *resourceRepo) MarkRemovedExcept(ctx context.Context, agentID string, keep []string, at time.Time) (int, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE resources SET removed_at=$1, state='removed' WHERE agent_id=$2 AND removed_at IS NULL AND NOT (id = ANY($3))`,
		at, agentID, keep)
	if err != nil {
		return 0, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *resourceRepo) Get(ctx context.Context, id string) (resource.Resource, error) {
	var row resourceRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM resources WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}

func buildFilter(f resource.Filter) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.OrganizationID != "" {
		add("organization_id = ?", f.OrganizationID)
	}
	if f.ProjectID != "" {
		add("project_id = ?", f.ProjectID)
	}
	if f.ServerID != "" {
		add("server_id = ?", f.ServerID)
	}
	if f.AgentID != "" {
		add("agent_id = ?", f.AgentID)
	}
	if f.ParentID != "" {
		add("parent_id = ?", f.ParentID)
	}
	if len(f.Types) > 0 {
		add("type = ANY(?)", f.Types)
	}
	if len(f.Attr) > 0 {
		b, _ := json.Marshal(f.Attr)
		add("attributes @> ?::jsonb", string(b))
	}
	if f.Search != "" {
		add("(name ILIKE '%' || ? || '%')", f.Search)
	}
	if !f.IncludeRemoved {
		conds = append(conds, "removed_at IS NULL")
	}
	if len(conds) == 0 {
		return "TRUE", args
	}
	return strings.Join(conds, " AND "), args
}

func (r *resourceRepo) List(ctx context.Context, f resource.Filter) ([]resource.Resource, int, error) {
	where, args := buildFilter(f)
	var total int
	if err := r.db.GetContext(ctx, &total, `SELECT count(*) FROM resources WHERE `+where, args...); err != nil {
		return nil, 0, mapErr(err)
	}
	q := fmt.Sprintf(`SELECT * FROM resources WHERE %s ORDER BY type, name LIMIT %d OFFSET %d`, where, limitOr(f.Limit, 500), max(f.Offset, 0))
	var rows []resourceRow
	if err := r.db.SelectContext(ctx, &rows, q, args...); err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]resource.Resource, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, total, nil
}

func (r *resourceRepo) Counts(ctx context.Context, f resource.Filter) ([]resource.Count, error) {
	where, args := buildFilter(f)
	rows, err := r.db.QueryxContext(ctx, `SELECT type, state, count(*) FROM resources WHERE `+where+` GROUP BY type, state`, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []resource.Count
	for rows.Next() {
		var c resource.Count
		if err := rows.Scan(&c.Type, &c.State, &c.N); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *resourceRepo) PurgeRemovedBefore(ctx context.Context, orgID string, before time.Time) (int, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM resources WHERE organization_id=$1 AND removed_at IS NOT NULL AND removed_at < $2`, orgID, before)
	if err != nil {
		return 0, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// --- alerts -----------------------------------------------------------------------------------

type alertRepo struct{ db *sqlx.DB }

type ruleRow struct {
	ID             string    `db:"id"`
	OrganizationID string    `db:"organization_id"`
	ProjectID      string    `db:"project_id"`
	Name           string    `db:"name"`
	Description    string    `db:"description"`
	Expr           string    `db:"expr"`
	Operator       string    `db:"operator"`
	Threshold      float64   `db:"threshold"`
	ForSeconds     int64     `db:"for_seconds"`
	Severity       string    `db:"severity"`
	Labels         JSONMap   `db:"labels"`
	Enabled        bool      `db:"enabled"`
	CreatedBy      string    `db:"created_by"`
	CreatedAt      time.Time `db:"created_at"`
	Source         string    `db:"source"`
}

func (r ruleRow) domain() alert.Rule {
	return alert.Rule{ID: r.ID, Source: r.Source, OrgID: r.OrganizationID, ProjectID: r.ProjectID, Name: r.Name, Description: r.Description, Expr: r.Expr,
		Operator: r.Operator, Threshold: r.Threshold, For: time.Duration(r.ForSeconds) * time.Second, Severity: r.Severity, Labels: r.Labels,
		Enabled: r.Enabled, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
}

func (r *alertRepo) CreateRule(ctx context.Context, x alert.Rule) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO alert_rules (id, organization_id, project_id, name, description, expr, operator, threshold, for_seconds, severity, labels, enabled, created_by, created_at, source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, x.ID, x.OrgID, x.ProjectID, x.Name, x.Description, x.Expr, x.Operator, x.Threshold,
		int64(x.For.Seconds()), x.Severity, JSONMap(x.Labels), x.Enabled, x.CreatedBy, x.CreatedAt, ruleSource(x.Source))
	return mapErr(err)
}
func (r *alertRepo) UpdateRule(ctx context.Context, x alert.Rule) error {
	res, err := r.db.ExecContext(ctx, `UPDATE alert_rules SET name=$2, description=$3, expr=$4, operator=$5, threshold=$6, for_seconds=$7, severity=$8, labels=$9, enabled=$10, source=$11 WHERE id=$1`,
		x.ID, x.Name, x.Description, x.Expr, x.Operator, x.Threshold, int64(x.For.Seconds()), x.Severity, JSONMap(x.Labels), x.Enabled, ruleSource(x.Source))
	return affected(res, err)
}
func (r *alertRepo) DeleteRule(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM alert_rules WHERE id=$1`, id)
	return mapErr(err)
}
func (r *alertRepo) GetRule(ctx context.Context, id string) (alert.Rule, error) {
	var row ruleRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM alert_rules WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *alertRepo) rules(ctx context.Context, q string, args ...any) ([]alert.Rule, error) {
	var rows []ruleRow
	if err := r.db.SelectContext(ctx, &rows, q, args...); err != nil {
		return nil, mapErr(err)
	}
	out := make([]alert.Rule, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *alertRepo) ListRules(ctx context.Context, orgID, projectID string) ([]alert.Rule, error) {
	return r.rules(ctx, `SELECT * FROM alert_rules WHERE organization_id=$1 AND ($2='' OR project_id=$2) ORDER BY name`, orgID, projectID)
}
func (r *alertRepo) ListEnabledRules(ctx context.Context) ([]alert.Rule, error) {
	return r.rules(ctx, `SELECT * FROM alert_rules WHERE enabled`)
}

func ruleSource(s string) string {
	if s == "" {
		return alert.SourceMetrics
	}
	return s
}

type alertRow struct {
	ID             string       `db:"id"`
	RuleID         string       `db:"rule_id"`
	RuleName       string       `db:"rule_name"`
	OrganizationID string       `db:"organization_id"`
	ProjectID      string       `db:"project_id"`
	Fingerprint    string       `db:"fingerprint"`
	State          string       `db:"state"`
	Severity       string       `db:"severity"`
	Labels         JSONMap      `db:"labels"`
	Value          float64      `db:"value"`
	ActiveSince    sql.NullTime `db:"active_since"`
	StartsAt       sql.NullTime `db:"starts_at"`
	EndsAt         sql.NullTime `db:"ends_at"`
	LastEval       sql.NullTime `db:"last_eval"`
}

func (a alertRow) domain() alert.Alert {
	return alert.Alert{ID: a.ID, RuleID: a.RuleID, RuleName: a.RuleName, OrgID: a.OrganizationID, ProjectID: a.ProjectID, Fingerprint: a.Fingerprint,
		State: a.State, Severity: a.Severity, Labels: a.Labels, Value: a.Value, ActiveSince: a.ActiveSince.Time, StartsAt: a.StartsAt.Time,
		EndsAt: ptrTime(a.EndsAt), LastEval: a.LastEval.Time}
}

func tz(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }

func (r *alertRepo) UpsertAlert(ctx context.Context, a alert.Alert) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO alerts (id, rule_id, rule_name, organization_id, project_id, fingerprint, state, severity, labels, value, active_since, starts_at, ends_at, last_eval)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (id) DO UPDATE SET state=EXCLUDED.state, labels=EXCLUDED.labels, value=EXCLUDED.value, starts_at=EXCLUDED.starts_at,
		ends_at=EXCLUDED.ends_at, last_eval=EXCLUDED.last_eval`,
		a.ID, a.RuleID, a.RuleName, a.OrgID, a.ProjectID, a.Fingerprint, a.State, a.Severity, JSONMap(a.Labels), a.Value, tz(a.ActiveSince), tz(a.StartsAt), nullTime(a.EndsAt), tz(a.LastEval))
	return mapErr(err)
}
func (r *alertRepo) GetAlert(ctx context.Context, id string) (alert.Alert, error) {
	var row alertRow
	err := r.db.GetContext(ctx, &row, `SELECT * FROM alerts WHERE id=$1`, id)
	return row.domain(), mapErr(err)
}
func (r *alertRepo) alerts(ctx context.Context, q string, args ...any) ([]alert.Alert, error) {
	var rows []alertRow
	if err := r.db.SelectContext(ctx, &rows, q, args...); err != nil {
		return nil, mapErr(err)
	}
	out := make([]alert.Alert, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.domain())
	}
	return out, nil
}
func (r *alertRepo) ListAlerts(ctx context.Context, orgID, projectID string, activeOnly bool) ([]alert.Alert, error) {
	return r.alerts(ctx, `SELECT * FROM alerts WHERE organization_id=$1 AND ($2='' OR project_id=$2) AND (NOT $3 OR state <> 'resolved')
		ORDER BY coalesce(starts_at, active_since) DESC LIMIT 1000`, orgID, projectID, activeOnly)
}
func (r *alertRepo) ListAlertsForRule(ctx context.Context, ruleID string) ([]alert.Alert, error) {
	return r.alerts(ctx, `SELECT * FROM alerts WHERE rule_id=$1 AND (state <> 'resolved' OR ends_at > now() - interval '1 day')`, ruleID)
}
func (r *alertRepo) AppendEvent(ctx context.Context, e alert.Event) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO alert_events (id, alert_id, rule_name, organization_id, project_id, severity, state, labels, value, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, e.ID, e.AlertID, e.RuleName, e.OrgID, e.ProjectID, e.Severity, e.State, JSONMap(e.Labels), e.Value, e.CreatedAt)
	return mapErr(err)
}
func (r *alertRepo) ListEvents(ctx context.Context, orgID, projectID string, limit int) ([]alert.Event, error) {
	var rows []struct {
		ID             string    `db:"id"`
		AlertID        string    `db:"alert_id"`
		RuleName       string    `db:"rule_name"`
		OrganizationID string    `db:"organization_id"`
		ProjectID      string    `db:"project_id"`
		Severity       string    `db:"severity"`
		State          string    `db:"state"`
		Labels         JSONMap   `db:"labels"`
		Value          float64   `db:"value"`
		CreatedAt      time.Time `db:"created_at"`
	}
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM alert_events WHERE organization_id=$1 AND ($2='' OR project_id=$2) ORDER BY created_at DESC LIMIT $3`, orgID, projectID, limit); err != nil {
		return nil, mapErr(err)
	}
	out := make([]alert.Event, 0, len(rows))
	for _, x := range rows {
		out = append(out, alert.Event{ID: x.ID, AlertID: x.AlertID, RuleName: x.RuleName, OrgID: x.OrganizationID, ProjectID: x.ProjectID, Severity: x.Severity,
			State: x.State, Labels: x.Labels, Value: x.Value, CreatedAt: x.CreatedAt})
	}
	return out, nil
}
func (r *alertRepo) CreateSilence(ctx context.Context, s alert.Silence) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO silences (id, organization_id, project_id, matchers, comment, created_by, starts_at, ends_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		s.ID, s.OrgID, s.ProjectID, JSONMap(s.Matchers), s.Comment, s.CreatedBy, s.StartsAt, s.EndsAt)
	return mapErr(err)
}
func (r *alertRepo) ListSilences(ctx context.Context, orgID, projectID string, activeAt *time.Time) ([]alert.Silence, error) {
	var rows []struct {
		ID             string    `db:"id"`
		OrganizationID string    `db:"organization_id"`
		ProjectID      string    `db:"project_id"`
		Matchers       JSONMap   `db:"matchers"`
		Comment        string    `db:"comment"`
		CreatedBy      string    `db:"created_by"`
		StartsAt       time.Time `db:"starts_at"`
		EndsAt         time.Time `db:"ends_at"`
	}
	at := nullTime(activeAt)
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM silences WHERE organization_id=$1 AND ($2='' OR project_id=$2)
		AND ($3::timestamptz IS NULL OR (starts_at <= $3 AND ends_at > $3)) ORDER BY ends_at DESC`, orgID, projectID, at); err != nil {
		return nil, mapErr(err)
	}
	out := make([]alert.Silence, 0, len(rows))
	for _, x := range rows {
		out = append(out, alert.Silence{ID: x.ID, OrgID: x.OrganizationID, ProjectID: x.ProjectID, Matchers: x.Matchers, Comment: x.Comment, CreatedBy: x.CreatedBy, StartsAt: x.StartsAt, EndsAt: x.EndsAt})
	}
	return out, nil
}
func (r *alertRepo) DeleteSilence(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM silences WHERE id=$1`, id)
	return mapErr(err)
}
func (r *alertRepo) CreateChannel(ctx context.Context, c alert.Channel) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO notification_channels (id, organization_id, project_id, name, type, url, min_severity, matchers, enabled) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		c.ID, c.OrgID, c.ProjectID, c.Name, c.Type, c.URL, c.MinSeverity, JSONMap(c.Matchers), c.Enabled)
	return mapErr(err)
}
func (r *alertRepo) ListChannels(ctx context.Context, orgID, projectID string) ([]alert.Channel, error) {
	var rows []struct {
		ID             string  `db:"id"`
		OrganizationID string  `db:"organization_id"`
		ProjectID      string  `db:"project_id"`
		Name           string  `db:"name"`
		Type           string  `db:"type"`
		URL            string  `db:"url"`
		MinSeverity    string  `db:"min_severity"`
		Matchers       JSONMap `db:"matchers"`
		Enabled        bool    `db:"enabled"`
	}
	if err := r.db.SelectContext(ctx, &rows, `SELECT * FROM notification_channels WHERE organization_id=$1 AND ($2='' OR project_id=$2)`, orgID, projectID); err != nil {
		return nil, mapErr(err)
	}
	out := make([]alert.Channel, 0, len(rows))
	for _, x := range rows {
		out = append(out, alert.Channel{ID: x.ID, OrgID: x.OrganizationID, ProjectID: x.ProjectID, Name: x.Name, Type: x.Type, URL: x.URL, MinSeverity: x.MinSeverity, Matchers: x.Matchers, Enabled: x.Enabled})
	}
	return out, nil
}
func (r *alertRepo) DeleteChannel(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id=$1`, id)
	return mapErr(err)
}
