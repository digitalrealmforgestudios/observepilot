package postgres

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/terminal"
)

type terminalRepo struct{ db *sqlx.DB }

const credCols = `server_id, organization_id, project_id, host, port, username, auth_type, secret, host_key, updated_by, created_at, updated_at`

func scanCred(sc interface{ Scan(...any) error }) (terminal.Credential, error) {
	var c terminal.Credential
	err := sc.Scan(&c.ServerID, &c.OrganizationID, &c.ProjectID, &c.Host, &c.Port, &c.Username, &c.AuthType, &c.Secret, &c.HostKey, &c.UpdatedBy, &c.CreatedAt, &c.UpdatedAt)
	return c, mapErr(err)
}

func (r *terminalRepo) PutCredential(ctx context.Context, c terminal.Credential) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO terminal_credentials (`+credCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (server_id) DO UPDATE SET host=EXCLUDED.host, port=EXCLUDED.port, username=EXCLUDED.username, auth_type=EXCLUDED.auth_type,
		secret=EXCLUDED.secret, host_key=EXCLUDED.host_key, updated_by=EXCLUDED.updated_by, updated_at=EXCLUDED.updated_at`,
		c.ServerID, c.OrganizationID, c.ProjectID, c.Host, c.Port, c.Username, c.AuthType, c.Secret, c.HostKey, c.UpdatedBy, c.CreatedAt, c.UpdatedAt)
	return mapErr(err)
}

func (r *terminalRepo) GetCredential(ctx context.Context, serverID string) (terminal.Credential, error) {
	return scanCred(r.db.QueryRowContext(ctx, `SELECT `+credCols+` FROM terminal_credentials WHERE server_id=$1`, serverID))
}

func (r *terminalRepo) ListCredentials(ctx context.Context, orgID string) ([]terminal.Credential, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+credCols+` FROM terminal_credentials WHERE organization_id=$1 ORDER BY host`, orgID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []terminal.Credential
	for rows.Next() {
		c, err := scanCred(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *terminalRepo) DeleteCredential(ctx context.Context, serverID string) error {
	return affected(r.db.ExecContext(ctx, `DELETE FROM terminal_credentials WHERE server_id=$1`, serverID))
}

func (r *terminalRepo) PinHostKey(ctx context.Context, serverID, fp string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE terminal_credentials SET host_key=$2 WHERE server_id=$1 AND host_key=''`, serverID, fp)
	return mapErr(err)
}

const sessCols = `id, organization_id, project_id, server_id, server_name, user_id, user_email, username, address, ticket_hash, status,
	cols, rows, client_ip, recording, recording_bytes, exit_code, error, created_at, expires_at, started_at, ended_at`

func scanSession(sc interface{ Scan(...any) error }) (terminal.Session, error) {
	var s terminal.Session
	var exit sql.NullInt64
	var started, ended sql.NullTime
	err := sc.Scan(&s.ID, &s.OrganizationID, &s.ProjectID, &s.ServerID, &s.ServerName, &s.UserID, &s.UserEmail, &s.Username, &s.Address,
		&s.TicketHash, &s.Status, &s.Cols, &s.Rows, &s.ClientIP, &s.Recording, &s.RecordingBytes, &exit, &s.Error, &s.CreatedAt, &s.ExpiresAt, &started, &ended)
	if err != nil {
		return s, mapErr(err)
	}
	if exit.Valid {
		v := int(exit.Int64)
		s.ExitCode = &v
	}
	if started.Valid {
		s.StartedAt = &started.Time
	}
	if ended.Valid {
		s.EndedAt = &ended.Time
	}
	return s, nil
}

func nullInt(v *int) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*v), Valid: true}
}

func (r *terminalRepo) CreateSession(ctx context.Context, s terminal.Session) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO terminal_sessions (`+sessCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`,
		s.ID, s.OrganizationID, s.ProjectID, s.ServerID, s.ServerName, s.UserID, s.UserEmail, s.Username, s.Address, s.TicketHash, s.Status,
		s.Cols, s.Rows, s.ClientIP, s.Recording, s.RecordingBytes, nullInt(s.ExitCode), s.Error, s.CreatedAt, s.ExpiresAt, nullTime(s.StartedAt), nullTime(s.EndedAt))
	return mapErr(err)
}

func (r *terminalRepo) GetSession(ctx context.Context, id string) (terminal.Session, error) {
	return scanSession(r.db.QueryRowContext(ctx, `SELECT `+sessCols+` FROM terminal_sessions WHERE id=$1`, id))
}

func (r *terminalRepo) ActivateSession(ctx context.Context, id string, at time.Time, clientIP string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE terminal_sessions SET status=$2, started_at=$3, client_ip=$4 WHERE id=$1 AND status=$5 AND expires_at >= $3`,
		id, terminal.StatusActive, at, clientIP, terminal.StatusPending)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (r *terminalRepo) UpdateSession(ctx context.Context, s terminal.Session) error {
	_, err := r.db.ExecContext(ctx, `UPDATE terminal_sessions SET status=$2, recording=$3, recording_bytes=$4, exit_code=$5, error=$6, started_at=$7, ended_at=$8, client_ip=$9 WHERE id=$1`,
		s.ID, s.Status, s.Recording, s.RecordingBytes, nullInt(s.ExitCode), s.Error, nullTime(s.StartedAt), nullTime(s.EndedAt), s.ClientIP)
	return mapErr(err)
}

func (r *terminalRepo) ListSessions(ctx context.Context, f terminal.Filter) ([]terminal.Session, error) {
	q := `SELECT ` + sessCols + ` FROM terminal_sessions WHERE organization_id=$1 AND status <> 'pending'`
	args := []any{f.OrganizationID}
	if f.ServerID != "" {
		q += ` AND server_id=$2`
		args = append(args, f.ServerID)
	}
	args = append(args, f.Limit)
	q += ` ORDER BY created_at DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []terminal.Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *terminalRepo) PurgeSessionsBefore(ctx context.Context, before time.Time) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `DELETE FROM terminal_sessions
		WHERE COALESCE(ended_at, created_at) < $1 RETURNING recording`, before)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}
