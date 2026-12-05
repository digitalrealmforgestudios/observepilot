# Deployment

## Production (single server, HTTPS)

`deployments/docker/production/` holds the production overlay. `.env` (from `production/.env.example`)
selects the pieces through `COMPOSE_FILE` and `COMPOSE_PROFILES`:

| File / profile | Purpose |
|---|---|
| `docker-compose.prod.yaml` | production settings: no published ports, `observepilot-*` aliases, external or bundled PostgreSQL / Keycloak |
| `proxy-caddy.yaml` | Caddy with automatic Let's Encrypt certificates (ports 80/443) |
| `proxy-traefik.yaml` | routes through an existing Traefik (`OP_TRAEFIK_NETWORK`, entry point, cert resolver) |
| `shared-network.yaml` | joins the API to an existing Docker network (`OP_SHARED_NETWORK`) to reach existing PostgreSQL / Keycloak |
| profile `bundled-postgres` | run PostgreSQL in the stack; otherwise `OP_POSTGRES_DSN` |
| profile `bundled-keycloak` | run Keycloak (production mode, PostgreSQL-backed) at `auth.${OP_DOMAIN}`; otherwise `OP_AUTH_ISSUER` |

```bash
cd deployments/docker
cp production/.env.example .env && chmod 600 .env   # choose pieces, fill in values
docker compose pull && docker compose up -d
```

All state is in named volumes; `docker compose down` keeps it, `down -v` deletes it. Step-by-step guide:
[README → Production installation](../../README.md#production-installation).

## Single node for evaluation (Docker Compose)

```bash
docker compose -f deployments/docker/docker-compose.yaml up -d --build
# optional: --profile traces (Tempo) --profile archive (MinIO) --profile grafana
```

| Service | Port | Notes |
|---|---|---|
| dashboard | 3000 | proxies `/api/v1` to the API |
| api (control plane) | 8080 | CLI, dashboard, agent enrollment / heartbeat / config |
| api (ingest) | 4319 | OTLP/HTTP from agents only |
| api (gRPC control stream) | 9090 | agents connect outbound |
| keycloak | 8081 | realm `observepilot`, user `admin` / `change-me-now` (temporary) |

Ports are overridable (`OP_API_PORT`, `OP_DASHBOARD_PORT`, …). Set
`OP_PUBLIC_URL`, `OP_INGEST_URL` and `OP_CONTROL_ADDR` to the addresses agents use.

## Kubernetes

* Platform (HA): `deployments/kubernetes/platform/platform.yaml` — 3 API replicas
  with PDB, HPA and topology spread, 2 dashboard replicas. Provide PostgreSQL,
  Redis, VictoriaMetrics, Loki, the OpenTelemetry Collector
  (`deployments/observability/otel-collector/config.yaml`) and Keycloak via their
  operators / charts. Redis is required for more than one API replica
  (presence, control bus, leader locks).
* Agents: `kubectl apply -k deployments/kubernetes/agent` after putting
  enrollment tokens into `observepilot-enrollment` and the platform URL into the
  ConfigMap. The node agent (DaemonSet) and cluster collector (Deployment) use
  separate ServiceAccounts with read-only RBAC; no cluster-admin.

## Linux servers

`packaging/linux/install-agent.sh` (served by the API at `/install-agent.sh`):
detects OS / architecture, downloads the release, verifies the SHA-256 checksum
and the cosign signature of `checksums.txt`, installs the binary, creates the
`observepilot` user, writes `/etc/observepilot/agent.yaml`, installs the
hardened systemd unit and capability profiles, starts the service and prints
enrollment instructions. deb / rpm packages are produced by GoReleaser.

## TLS

Terminate TLS at a load balancer or set `http.tls_cert/tls_key` and
`grpc.tls_cert/tls_key`. Agents verify certificates (custom CA via
`platform.tls.ca_file`). `platform.tls.grpc_insecure` exists for development only.

## Retention

| Data | Setting |
|---|---|
| Metrics | VictoriaMetrics `-retentionPeriod` (compose: `OP_METRICS_RETENTION`, default 30d) |
| Logs | Loki `limits_config.retention_period` (720h) with the compactor |
| Traces | Tempo `block_retention` (168h) |
| Removed inventory resources | `retention.removed_resources_days` (per-organization override `quota.retention_days`) |
| Audit log | `retention.audit_days` |
| Agent buffer | `buffer.max_bytes`, `buffer.max_age` |

## Quotas

`PUT /api/v1/organizations/{org}/quota` — `max_servers` (enforced at
enrollment), `ingest_rps` (enforced by the ingest gateway, Redis-backed across
replicas), `retention_days`.

## Backup and restore

`scripts/backup.sh <dir>` dumps PostgreSQL (`pg_dump -Fc`), creates a
VictoriaMetrics snapshot (copied with `vmbackup` when `VMBACKUP_DST` is set) and
archives a filesystem Loki volume. In production, keep Loki / Tempo data in
versioned object storage. `scripts/restore.sh <dir>` restores PostgreSQL and,
optionally, VictoriaMetrics / Loki. Migrations run automatically at API start
(guarded by a PostgreSQL advisory lock).

## Upgrades

Releases are signed (cosign keyless). Agents with `upgrade.enabled: true`
download the release advertised by the platform (`observe agent upgrade <id>
<version>`), verify its SHA-256 and restart through their service manager.
