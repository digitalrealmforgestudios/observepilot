-- Web terminal: per-server SSH credentials (secret encrypted by the API with
-- AES-256-GCM; the key never reaches the database) and session metadata.
-- Recordings themselves are stored outside PostgreSQL.

CREATE TABLE IF NOT EXISTS terminal_credentials (
    server_id       TEXT PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    host            TEXT NOT NULL,
    port            INTEGER NOT NULL DEFAULT 22,
    username        TEXT NOT NULL,
    auth_type       TEXT NOT NULL,
    secret          BYTEA NOT NULL,
    host_key        TEXT NOT NULL DEFAULT '',
    updated_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS terminal_credentials_org ON terminal_credentials(organization_id);

CREATE TABLE IF NOT EXISTS terminal_sessions (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    server_id       TEXT NOT NULL,
    server_name     TEXT NOT NULL DEFAULT '',
    user_id         TEXT NOT NULL,
    user_email      TEXT NOT NULL DEFAULT '',
    username        TEXT NOT NULL DEFAULT '',
    address         TEXT NOT NULL DEFAULT '',
    ticket_hash     TEXT NOT NULL,
    status          TEXT NOT NULL,
    cols            INTEGER NOT NULL DEFAULT 80,
    rows            INTEGER NOT NULL DEFAULT 24,
    client_ip       TEXT NOT NULL DEFAULT '',
    recording       TEXT NOT NULL DEFAULT '',
    recording_bytes BIGINT NOT NULL DEFAULT 0,
    exit_code       INTEGER,
    error           TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    expires_at      TIMESTAMPTZ NOT NULL,
    started_at      TIMESTAMPTZ,
    ended_at        TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS terminal_sessions_scope ON terminal_sessions(organization_id, created_at DESC);
CREATE INDEX IF NOT EXISTS terminal_sessions_server ON terminal_sessions(server_id, created_at DESC);
