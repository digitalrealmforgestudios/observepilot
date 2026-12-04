-- ObservePilot metadata schema. PostgreSQL stores inventory, identities and
-- configuration only — never raw metrics or logs (AGENTS.md §2.2 D, §23.6).

CREATE TABLE IF NOT EXISTS organizations (
    id             TEXT PRIMARY KEY,
    slug           TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL,
    max_servers    INTEGER NOT NULL DEFAULT 0,
    ingest_rps     INTEGER NOT NULL DEFAULT 0,
    retention_days INTEGER NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
    id         TEXT PRIMARY KEY,
    email      TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS memberships (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL,
    role            TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (organization_id, user_id)
);
CREATE INDEX IF NOT EXISTS memberships_user ON memberships(user_id);

CREATE TABLE IF NOT EXISTS projects (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    slug            TEXT NOT NULL,
    name            TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    UNIQUE (organization_id, slug)
);

CREATE TABLE IF NOT EXISTS enrollment_tokens (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    token_hash      TEXT NOT NULL UNIQUE,
    description     TEXT NOT NULL DEFAULT '',
    labels          JSONB NOT NULL DEFAULT '{}',
    expires_at      TIMESTAMPTZ NOT NULL,
    used_at         TIMESTAMPTZ,
    used_by_agent   TEXT,
    revoked_at      TIMESTAMPTZ,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS enrollment_tokens_project ON enrollment_tokens(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS servers (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    hostname        TEXT NOT NULL,
    host_id         TEXT NOT NULL,
    os              TEXT NOT NULL DEFAULT '',
    platform        TEXT NOT NULL DEFAULT '',
    arch            TEXT NOT NULL DEFAULT '',
    labels          JSONB NOT NULL DEFAULT '{}',
    agent_id        TEXT NOT NULL DEFAULT '',
    last_heartbeat  TIMESTAMPTZ,
    agent_version   TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    UNIQUE (project_id, host_id)
);
CREATE INDEX IF NOT EXISTS servers_org ON servers(organization_id, project_id);

CREATE TABLE IF NOT EXISTS agents (
    id                    TEXT PRIMARY KEY,
    organization_id       TEXT NOT NULL,
    project_id            TEXT NOT NULL,
    server_id             TEXT NOT NULL DEFAULT '',
    hostname              TEXT NOT NULL DEFAULT '',
    host_id               TEXT NOT NULL DEFAULT '',
    mode                  TEXT NOT NULL DEFAULT 'host',
    version               TEXT NOT NULL DEFAULT '',
    desired_version       TEXT NOT NULL DEFAULT '',
    credential_hash       TEXT NOT NULL,
    prev_credential_hash  TEXT NOT NULL DEFAULT '',
    credential_expires_at TIMESTAMPTZ NOT NULL,
    rotate_requested      BOOLEAN NOT NULL DEFAULT FALSE,
    last_heartbeat        TIMESTAMPTZ,
    applied_config        BIGINT NOT NULL DEFAULT 0,
    status                JSONB,
    revoked_at            TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL,
    updated_at            TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS agents_scope ON agents(organization_id, project_id);
CREATE INDEX IF NOT EXISTS agents_heartbeat ON agents(last_heartbeat) WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS resources (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    agent_id        TEXT NOT NULL,
    server_id       TEXT NOT NULL DEFAULT '',
    type            TEXT NOT NULL,
    native_id       TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL DEFAULT '',
    host_id         TEXT NOT NULL DEFAULT '',
    parent_id       TEXT NOT NULL DEFAULT '',
    state           TEXT NOT NULL DEFAULT '',
    attributes      JSONB NOT NULL DEFAULT '{}',
    first_seen      TIMESTAMPTZ NOT NULL,
    last_seen       TIMESTAMPTZ NOT NULL,
    removed_at      TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS resources_scope ON resources(organization_id, project_id, type) WHERE removed_at IS NULL;
CREATE INDEX IF NOT EXISTS resources_server ON resources(server_id, type);
CREATE INDEX IF NOT EXISTS resources_agent ON resources(agent_id) WHERE removed_at IS NULL;
CREATE INDEX IF NOT EXISTS resources_parent ON resources(parent_id);
CREATE INDEX IF NOT EXISTS resources_attrs ON resources USING GIN (attributes jsonb_path_ops);
CREATE INDEX IF NOT EXISTS resources_removed ON resources(organization_id, removed_at) WHERE removed_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS agent_configs (
    project_id TEXT NOT NULL,
    agent_id   TEXT NOT NULL DEFAULT '',
    version    BIGINT NOT NULL,
    document   JSONB NOT NULL,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (project_id, agent_id)
);

CREATE TABLE IF NOT EXISTS agent_releases (
    version TEXT NOT NULL,
    os      TEXT NOT NULL,
    arch    TEXT NOT NULL,
    url     TEXT NOT NULL,
    sha256  TEXT NOT NULL,
    PRIMARY KEY (version, os, arch)
);

CREATE TABLE IF NOT EXISTS alert_rules (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    expr            TEXT NOT NULL,
    operator        TEXT NOT NULL,
    threshold       DOUBLE PRECISION NOT NULL,
    for_seconds     BIGINT NOT NULL DEFAULT 0,
    severity        TEXT NOT NULL,
    labels          JSONB NOT NULL DEFAULT '{}',
    enabled         BOOLEAN NOT NULL DEFAULT TRUE,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS alert_rules_scope ON alert_rules(organization_id, project_id);

CREATE TABLE IF NOT EXISTS alerts (
    id              TEXT PRIMARY KEY,
    rule_id         TEXT NOT NULL,
    rule_name       TEXT NOT NULL,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    fingerprint     TEXT NOT NULL,
    state           TEXT NOT NULL,
    severity        TEXT NOT NULL,
    labels          JSONB NOT NULL DEFAULT '{}',
    value           DOUBLE PRECISION NOT NULL DEFAULT 0,
    active_since    TIMESTAMPTZ,
    starts_at       TIMESTAMPTZ,
    ends_at         TIMESTAMPTZ,
    last_eval       TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS alerts_rule ON alerts(rule_id);
CREATE INDEX IF NOT EXISTS alerts_scope ON alerts(organization_id, project_id, state);

CREATE TABLE IF NOT EXISTS alert_events (
    id              TEXT PRIMARY KEY,
    alert_id        TEXT NOT NULL,
    rule_name       TEXT NOT NULL,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    severity        TEXT NOT NULL,
    state           TEXT NOT NULL,
    labels          JSONB NOT NULL DEFAULT '{}',
    value           DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS alert_events_scope ON alert_events(organization_id, created_at DESC);

CREATE TABLE IF NOT EXISTS silences (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    matchers        JSONB NOT NULL,
    comment         TEXT NOT NULL DEFAULT '',
    created_by      TEXT NOT NULL DEFAULT '',
    starts_at       TIMESTAMPTZ NOT NULL,
    ends_at         TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS silences_scope ON silences(organization_id, project_id, ends_at);

CREATE TABLE IF NOT EXISTS notification_channels (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    name            TEXT NOT NULL DEFAULT '',
    type            TEXT NOT NULL,
    url             TEXT NOT NULL,
    min_severity    TEXT NOT NULL DEFAULT '',
    matchers        JSONB NOT NULL DEFAULT '{}',
    enabled         BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL DEFAULT '',
    actor           TEXT NOT NULL DEFAULT '',
    actor_type      TEXT NOT NULL DEFAULT '',
    action          TEXT NOT NULL,
    target          TEXT NOT NULL DEFAULT '',
    metadata        JSONB,
    created_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS audit_logs_scope ON audit_logs(organization_id, created_at DESC);
