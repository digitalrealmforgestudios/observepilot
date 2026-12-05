# Deployment

## Production (single server, HTTPS)

`deployments/docker/production/` contains the production overlay: Caddy with automatic Let's Encrypt
certificates as the only public entry point (80/443), Keycloak in production mode backed by PostgreSQL, a
realm whose redirect URIs come from `OP_DOMAIN`, and all other ports unpublished. Step-by-step guide:
[README → Production installation](../../README.md#production-installation).

```bash
cd deployments/docker
cp production/.env.example .env && chmod 600 .env   # fill in OP_DOMAIN, passwords, e-mail
docker compose -f docker-compose.yaml -f production/docker-compose.prod.yaml up -d --build
```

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
