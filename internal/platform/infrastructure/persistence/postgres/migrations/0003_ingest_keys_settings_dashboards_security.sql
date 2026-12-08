-- Ingestion keys (APM / direct OTLP), tenant settings (Apdex, FinOps
-- pricing), custom dashboards, saved queries, security posture reports and
-- log-based alert rules.
-- Raw telemetry never goes here (traces → Tempo, metrics → VictoriaMetrics,
-- logs → Loki); these tables hold metadata only.

CREATE TABLE IF NOT EXISTS ingest_keys (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    name            TEXT NOT NULL,
    hint            TEXT NOT NULL DEFAULT '',
    hash            TEXT NOT NULL UNIQUE,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    expires_at      TIMESTAMPTZ,
    revoked_at      TIMESTAMPTZ,
    last_used_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS ingest_keys_scope ON ingest_keys(organization_id, project_id);

CREATE TABLE IF NOT EXISTS tenant_settings (
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL DEFAULT '',
    key             TEXT NOT NULL,
    value           JSONB NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (organization_id, project_id, key)
);

CREATE TABLE IF NOT EXISTS dashboards (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL DEFAULT '',
    uid             TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    tags            JSONB NOT NULL DEFAULT '[]',
    definition      JSONB NOT NULL DEFAULT '{}',
    version         INTEGER NOT NULL DEFAULT 1,
    created_by      TEXT NOT NULL DEFAULT '',
    updated_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    UNIQUE (organization_id, uid)
);
CREATE INDEX IF NOT EXISTS dashboards_scope ON dashboards(organization_id, project_id);

CREATE TABLE IF NOT EXISTS saved_queries (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    kind            TEXT NOT NULL,
    query           TEXT NOT NULL,
    options         JSONB NOT NULL DEFAULT '{}',
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS saved_queries_scope ON saved_queries(organization_id, project_id, kind);

CREATE TABLE IF NOT EXISTS security_reports (
    server_id       TEXT PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
    organization_id TEXT NOT NULL,
    project_id      TEXT NOT NULL,
    agent_id        TEXT NOT NULL DEFAULT '',
    hostname        TEXT NOT NULL DEFAULT '',
    score           INTEGER NOT NULL DEFAULT 0,
    critical        INTEGER NOT NULL DEFAULT 0,
    high            INTEGER NOT NULL DEFAULT 0,
    medium          INTEGER NOT NULL DEFAULT 0,
    low             INTEGER NOT NULL DEFAULT 0,
    collected_at    TIMESTAMPTZ NOT NULL,
    received_at     TIMESTAMPTZ NOT NULL,
    data            JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS security_reports_scope ON security_reports(organization_id, project_id);

-- Log-based alerts: rules evaluate a LogQL metric query instead of MetricsQL.
ALTER TABLE alert_rules ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'metrics';
