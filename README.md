<div align="center">

# ObservePilot

**Install one agent. Discover and monitor everything on the server.**

Self-hosted observability for servers, Docker, Kubernetes and the applications running on them —
metrics, logs, traces (APM), security posture and cost, built on OpenTelemetry, VictoriaMetrics, Loki and Tempo.

[Features](#features) · [Getting started](#getting-started) · [CLI](#cli) · [Architecture](#architecture) · [Docs](#documentation)

</div>

---

## Table of contents

- [What is ObservePilot?](#what-is-observepilot)
- [Features](#features)
- [Architecture](#architecture)
- [Getting started](#getting-started)
  - [Step 1 — Platform (monitoring server)](#step-1--platform-monitoring-server)
  - [Step 2 — CLI (your workstation)](#step-2--cli-your-workstation)
  - [Step 3 — Agents (every monitored server)](#step-3--agents-every-monitored-server)
  - [Step 4 — Applications (APM / tracing)](#step-4--applications-apm--tracing)
  - [Step 5 — Optional features](#step-5--optional-features)
  - [Updating](#updating)
- [CLI](#cli)
- [Configuration](#configuration)
- [Ports](#ports)
- [Security model](#security-model)
- [Troubleshooting](#troubleshooting)
- [Releasing](#releasing)
- [Repository layout](#repository-layout)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [License](#license)

## What is ObservePilot?

| Component | Binary / app | What it does |
|---|---|---|
| **Agent** | `observe-agent` | Runs on every monitored server. Discovers resources automatically, collects metrics, logs and security posture, receives OpenTelemetry from local applications, buffers on disk and ships everything over OTLP. |
| **Platform API** | `observepilot-api` | Central backend: agent enrollment, inventory, metric / log / trace queries, APM, alerting, dashboards, security, FinOps, AI assistant, multi-tenancy. |
| **CLI** | `observe` | Operator interface for your terminal (also dashboards as code). |
| **Dashboard** | `dashboard/` (Next.js) | Web UI for everything above, with a docked SSH terminal. |

You do **not** register services, containers or pods by hand: when the agent starts on a server that runs,
for example, Docker Compose, nginx, PostgreSQL, Redis and systemd services, all of them appear on their own.

## Features

- **Automatic discovery** — host, filesystems, network interfaces, processes, systemd / launchd / Windows
  services, listening ports, container runtimes, Docker containers / images / networks / volumes, Compose
  projects, containerd, Kubernetes clusters / nodes / namespaces / workloads / pods, and well-known applications.
- **Host, Docker and Kubernetes monitoring** — CPU, memory, disk, network, processes, services; container
  and pod metrics, events and logs with full metadata.
- **APM & distributed tracing** — OpenTelemetry traces from your applications (through the local agent or
  directly with an ingestion key): services with P50/P90/P99 latency, error rate, throughput and Apdex,
  operations, database / external dependencies, traces explorer with TraceQL, **flamegraph** and waterfall,
  service map, exceptions, logs ↔ traces correlation.
- **Log intelligence** — search and live tail, log pattern clustering, metrics derived from logs, log-based
  alerts, PII redaction in the agent.
- **Custom dashboards** — panels over metrics, logs and traces, variables, saved queries, Grafana import,
  dashboards as code (`observe dashboards apply`).
- **Security posture** — SSH hardening and brute force, firewall, pending security updates, exposed
  services, file permissions, container image CVEs (Trivy), TLS certificates, score per server.
- **FinOps** — Kubernetes rightsizing from real usage, idle resources, node efficiency, cost allocation.
- **AI assistant** — root-cause analysis and natural-language questions with read-only tools, on any
  OpenAI-compatible API (OpenAI, OpenRouter, LiteLLM and other AI routers, vLLM, Ollama…).
- **Alerting** — metric and log rules, silences, routing to webhook / Slack, incident history.
- **Reliable & secure** — persistent bounded disk queue, outbound-only agents, single-use hashed enrollment
  tokens, rotatable credentials, tenant isolation, RBAC, audit log, signed releases, non-root agent.

## Architecture

```mermaid
flowchart LR
  subgraph S["Your servers"]
    APP[Instrumented apps] -- OTLP --> A1[observe-agent]
    A2[observe-agent]
  end
  EXT[Apps without agent] -- OTLP + ingestion key --> API
  subgraph P["ObservePilot Platform"]
    API["Platform API<br/>REST · gRPC · OTLP ingest"]
    COL[OpenTelemetry Collector]
  end
  A1 & A2 -- outbound only --> API
  API --> COL
  COL --> VM[(VictoriaMetrics<br/>metrics + APM RED)]
  COL --> LK[(Loki<br/>logs)]
  COL --> TP[(Tempo<br/>traces)]
  API --> PG[(PostgreSQL<br/>inventory, settings)]
  API --> RD[(Redis)]
  API -. optional .-> LLM[OpenAI-compatible LLM]
  CLI[observe CLI] --> API
  UI[Dashboard] --> API
```

Agents never need inbound ports. The CLI and dashboard only talk to the Platform API — never directly to the
storage backends. Details: [docs/architecture/overview.md](docs/architecture/overview.md).

---

## Getting started

A production deployment has four parts. Install them in this order:

| # | What | Where | How |
|---|---|---|---|
| 1 | **Platform** — Platform API, dashboard, Keycloak, PostgreSQL, Redis, VictoriaMetrics, Loki, Tempo, OpenTelemetry Collector, Caddy (HTTPS) | one server ("monitoring server"), Linux recommended | Docker Compose |
| 2 | **CLI** (`observe`) | your workstation — macOS, Linux or Windows | GitHub Releases |
| 3 | **Agent** (`observe-agent`) | every server to monitor — Linux, macOS, Windows, Kubernetes | installer / package |
| 4 | **Applications** (optional) | your services | any OpenTelemetry SDK |

```text
 server-01 ─┐
 server-02 ─┤  observe-agent (outbound HTTPS only)    ┌───────────────────────────┐
 server-03 ─┼───────────────────────────────────────▶ │ Monitoring server         │ ◀── browser (dashboard)
   …        │                                         │ Docker Compose + Caddy    │ ◀── observe CLI
 server-N  ─┘                                         └───────────────────────────┘
```

> [!IMPORTANT]
> The CLI and agent installers download binaries from
> [GitHub Releases](https://github.com/digitalrealmforgestudios/observepilot/releases). They need at least
> one published release (see [Releasing](#releasing)).

### Step 1 — Platform (monitoring server)

#### 1.1 Requirements

- A server with a public IP. **Linux** (Ubuntu 22.04/24.04 or Debian 12) is recommended; macOS and Windows
  work with Docker Desktop. Sizing for up to ~25 monitored servers: **4 vCPU, 8 GB RAM, 80 GB SSD**
  (logs and traces use most of the disk).
- A domain with these DNS **A** records pointing to the server (examples use `observe.example.com`):

  | Record | Used for |
  |---|---|
  | `observe.example.com` | dashboard |
  | `api.observe.example.com` | Platform API (CLI, agents) |
  | `ingest.observe.example.com` | telemetry — OTLP/HTTP (agents, apps with an ingestion key) |
  | `otlp.observe.example.com` | telemetry — OTLP/gRPC (apps with an ingestion key) |
  | `control.observe.example.com` | agent control stream (gRPC) |
  | `auth.observe.example.com` | Keycloak sign-in (only with the bundled Keycloak) |

- Ports **80** and **443** open to the internet (Let's Encrypt certificates are issued automatically).

#### 1.2 Install Docker and download ObservePilot

**Linux**

```bash
curl -fsSL https://get.docker.com | sudo sh
docker compose version        # must be v2.24.4 or newer
sudo ufw allow OpenSSH && sudo ufw allow 80,443/tcp && sudo ufw --force enable

sudo git clone --branch v0.2.0 https://github.com/digitalrealmforgestudios/observepilot.git /opt/observepilot
cd /opt/observepilot/deployments/docker
```

**macOS** — install [Docker Desktop](https://www.docker.com/products/docker-desktop/) (or `brew install --cask docker`), start it, then:

```bash
sudo git clone --branch v0.2.0 https://github.com/digitalrealmforgestudios/observepilot.git /opt/observepilot
cd /opt/observepilot/deployments/docker
```

**Windows** — install [Docker Desktop](https://www.docker.com/products/docker-desktop/) (WSL 2 backend) and
[Git](https://git-scm.com/download/win), then in PowerShell:

```powershell
git clone --branch v0.2.0 https://github.com/digitalrealmforgestudios/observepilot.git C:\observepilot
cd C:\observepilot\deployments\docker
New-NetFirewallRule -DisplayName "ObservePilot HTTP/HTTPS" -Direction Inbound -Protocol TCP -LocalPort 80,443 -Action Allow
```

Use the latest release tag instead of `v0.2.0` for reproducible installs.

#### 1.3 Configure

```bash
sudo cp production/.env.example .env      # Windows: Copy-Item production\.env.example .env
sudo chmod 600 .env
sudo nano .env                            # Windows: notepad .env
```

`.env` selects **what runs** and configures it; every `docker compose` command in `deployments/docker` reads
it. The default is a self-contained server (Caddy + bundled PostgreSQL and Keycloak):

```ini
COMPOSE_FILE=docker-compose.yaml:production/docker-compose.prod.yaml:production/proxy-caddy.yaml
COMPOSE_PROFILES=bundled-postgres,bundled-keycloak
```

On Windows use `;` instead of `:` between the `COMPOSE_FILE` entries.

| Variable | Example | Meaning |
|---|---|---|
| `OP_VERSION` | `0.2.0` | image version (release tag without `v`) |
| `OP_DOMAIN` | `observe.example.com` | base domain from step 1.1 |
| `OP_ACME_EMAIL` | `ops@example.com` | Let's Encrypt registration e-mail |
| `OP_POSTGRES_PASSWORD` | random | bundled PostgreSQL password |
| `OP_KEYCLOAK_ADMIN_PASSWORD` | random | bundled Keycloak console admin (`https://auth.<domain>/admin`, user `admin`) |
| `OP_INITIAL_ADMIN_PASSWORD` | random | first password of the ObservePilot user `admin` (changed at first sign-in) |
| `OP_METRICS_RETENTION` | `30d` | metrics retention |
| `OP_TRACES_RETENTION` | `168h` | trace retention (Tempo) |
| `OP_TERMINAL_ENCRYPTION_KEY` | `openssl rand -base64 32` | optional: enables the web SSH terminal |
| `OPENAPI_HOST` / `OPENAPI_MODEL` / `OPENAPI_APIKEY` | `https://api.openai.com/v1` | optional: AI assistant on any OpenAI-compatible API |

Generate passwords with `openssl rand -hex 24` (Windows: `-join ((48..57)+(97..102) | Get-Random -Count 48 | % {[char]$_})`).

| Your server already has… | Change in `.env` |
|---|---|
| **Traefik** on ports 80/443 | `proxy-caddy.yaml` → `proxy-traefik.yaml`, set `OP_TRAEFIK_*` ([1.7](#17-existing-traefik-postgresql-or-keycloak)) |
| **PostgreSQL** | remove `bundled-postgres` from `COMPOSE_PROFILES`, set `OP_POSTGRES_DSN` |
| **Keycloak** | remove `bundled-keycloak` from `COMPOSE_PROFILES`, set `OP_AUTH_ISSUER` |

#### 1.4 Start

```bash
sudo docker compose pull          # release images from ghcr.io (OP_VERSION)
sudo docker compose up -d
sudo docker compose ps
```

(Windows: the same commands without `sudo`.) Keycloak needs about a minute before sign-in works; the API waits
for it. All data lives in named Docker volumes: `docker compose down` / `up` and upgrades keep it;
**only `docker compose down -v` deletes it.**

#### 1.5 Verify

```bash
curl -s https://api.observe.example.com/healthz     # {"status":"ok",...}
curl -s https://api.observe.example.com/readyz      # every check "ok" (database, victoriametrics, loki, tempo…)
sudo docker compose logs --tail=100 api             # if something fails
```

#### 1.6 First sign-in

1. Open `https://observe.example.com` → **Sign in with single sign-on**.
2. User `admin`, password = `OP_INITIAL_ADMIN_PASSWORD`. You are asked to set a new password.
3. The **first user to sign in becomes owner** of the `default` organization.
4. Add users in Keycloak (realm `observepilot`); new users join as viewers, owners can change roles.

#### 1.7 Existing Traefik, PostgreSQL or Keycloak

ObservePilot still runs its own Redis, VictoriaMetrics, Loki, Tempo and OpenTelemetry Collector on a private
network; internal services use `observepilot-*` aliases so they never collide with other containers.

**a) Existing PostgreSQL — create a database and user**

```bash
PGPASS=$(openssl rand -hex 24); echo "$PGPASS"
docker exec -i <postgres> psql -U postgres <<SQL
CREATE ROLE observepilot LOGIN PASSWORD '$PGPASS';
CREATE DATABASE observepilot OWNER observepilot;
SQL
```

**b) Existing Keycloak — import the realm**

```bash
INITPW=$(openssl rand -hex 12); echo "first password of user admin: $INITPW"
sed -e 's/${OP_DOMAIN}/observe.example.com/g' -e "s/\${OP_INITIAL_ADMIN_PASSWORD}/$INITPW/g" \
    production/keycloak/observepilot-realm.json > ~/observepilot-realm.json
```

Keycloak admin console → **Create realm** → **Browse…** → `observepilot-realm.json` → **Create**.

**c) `.env`** — example for Traefik + existing PostgreSQL and Keycloak on the network `lab_default`:

```ini
COMPOSE_FILE=docker-compose.yaml:production/docker-compose.prod.yaml:production/proxy-traefik.yaml:production/shared-network.yaml
COMPOSE_PROFILES=
OP_TRAEFIK_NETWORK=traefik-proxy
OP_TRAEFIK_ENTRYPOINT=websecure
OP_TRAEFIK_CERTRESOLVER=letsencrypt
OP_SHARED_NETWORK=lab_default
OP_POSTGRES_DSN=postgres://observepilot:<PGPASS>@postgres-server:5432/observepilot?sslmode=disable
OP_AUTH_ISSUER=https://sso.example.com/realms/observepilot
OP_AUTH_DISCOVERY_URL=http://keycloak:8080/realms/observepilot
```

> **Traefik and long-lived connections.** Traefik v3 ends requests after `readTimeout` (default 60 s). For
> fewer agent reconnects and for live log tail, set
> `--entrypoints.websecure.transport.respondingTimeouts.readTimeout=0`.

---

### Step 2 — CLI (your workstation)

**macOS**

```bash
ARCH=$(uname -m | sed 's/x86_64/amd64/')
curl -fsSL -o /tmp/observe.tar.gz \
  https://github.com/digitalrealmforgestudios/observepilot/releases/latest/download/observe_darwin_${ARCH}.tar.gz
tar -xzf /tmp/observe.tar.gz -C /tmp observe && sudo install -m 0755 /tmp/observe /usr/local/bin/observe
```

**Linux**

```bash
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSL -o /tmp/observe.tar.gz \
  https://github.com/digitalrealmforgestudios/observepilot/releases/latest/download/observe_linux_${ARCH}.tar.gz
tar -xzf /tmp/observe.tar.gz -C /tmp observe && sudo install -m 0755 /tmp/observe /usr/local/bin/observe
```

**Windows** (PowerShell as Administrator)

```powershell
$dir = "C:\Program Files\ObservePilot"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
Invoke-WebRequest https://github.com/digitalrealmforgestudios/observepilot/releases/latest/download/observe_windows_amd64.zip -OutFile "$env:TEMP\observe.zip"
Expand-Archive "$env:TEMP\observe.zip" -DestinationPath $dir -Force
[Environment]::SetEnvironmentVariable("Path", $env:Path + ";$dir", "Machine")
```

**Sign in** (all platforms — opens your browser):

```bash
observe login --api-url https://api.observe.example.com
observe whoami
```

---

### Step 3 — Agents (every monitored server)

#### 3.1 Create an enrollment token per server

```bash
observe server register              # prints a single-use token (ope_…) valid for one hour
```

or in the dashboard: **Agents → Install an agent → Generate token**. Below, replace `ope_xxx` and the API URL.

#### 3.2 Linux

Ubuntu, Debian, RHEL, Rocky, Alma, Fedora, Amazon Linux (systemd, amd64 / arm64 / armv7):

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/linux/install-agent.sh | \
  sudo OBSERVEPILOT_URL=https://api.observe.example.com \
       OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx \
       OBSERVEPILOT_SKIP_SIGNATURE=1 sh
```

The installer verifies the checksum, creates the non-root `observepilot` user, writes
`/etc/observepilot/agent.yaml`, installs a hardened systemd service and starts it.

| Variable | Purpose |
|---|---|
| `OBSERVEPILOT_VERSION=0.2.0` | install a specific version (default: latest) |
| `OBSERVEPILOT_PROFILES=docker,logs,full-host` | extra access — see [capability profiles](docs/agent/capability-profiles.md) |
| `OBSERVEPILOT_SKIP_SIGNATURE=1` | checksum only; omit it when [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is installed |

Packages are also available: `sudo apt install ./observepilot-agent_*_linux_amd64.deb` or
`sudo dnf install ./observepilot-agent_*_linux_amd64.rpm`, then put the token in
`/etc/observepilot/enrollment-token` and `sudo systemctl enable --now observepilot-agent`.

```bash
systemctl status observepilot-agent --no-pager
journalctl -u observepilot-agent -n 30 --no-pager    # "agent enrolled", "control stream connected"
```

#### 3.3 macOS

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/darwin/install.sh | \
  sudo OBSERVEPILOT_URL=https://api.observe.example.com OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx sh
```

Configuration: `/usr/local/etc/observepilot/agent.yaml` (launchd daemon).

#### 3.4 Windows

PowerShell as Administrator:

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/windows/install.ps1 -OutFile "$env:TEMP\install.ps1"
powershell -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1" -Url https://api.observe.example.com -Token ope_xxx
Get-Service observepilot-agent
```

Configuration: `C:\ProgramData\ObservePilot\agent.yaml`.

#### 3.5 Kubernetes

**Single agent (recommended for k3s / small clusters):** run the Linux installer from step 3.2 on a
cluster node. It detects Kubernetes (k3s, RKE2, MicroK8s, kubeadm), creates a dedicated read-only
ServiceAccount (no cluster-admin, no Secrets) and its kubeconfig, and the one agent then covers the
whole cluster: inventory, state metrics, events, pod / container CPU and memory from the local
kubelet, pod logs and the dashboard's resource browser (YAML, logs). Add `OBSERVEPILOT_K8S_ACTIONS=1`
to allow create / edit / apply / delete / scale / restart / evict / drain from the dashboard
(audited), and `OBSERVEPILOT_K8S_SECRETS=1` to also list, reveal and edit Secrets (key-value editor,
audited without values) — see [capability profiles](docs/agent/capability-profiles.md).

**Multi-node alternative:** node agent DaemonSet (with the OTLP receiver on host ports 4317/4318) + cluster collector Deployment with
read-only RBAC:

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git && cd observepilot
# edit deployments/kubernetes/agent/config.yaml: two enrollment tokens + platform.url
kubectl apply -k deployments/kubernetes/agent
kubectl -n observepilot get pods
```

#### 3.6 Verify

```bash
observe server list
observe agent status <agent-id>      # collectors and capability coverage
observe diagnose server <server>
```

New servers appear within seconds; charts fill in after one or two minutes.

---

### Step 4 — Applications (APM / tracing)

Instrument your services with any OpenTelemetry SDK and send to the agent on the same server:

```bash
export OTEL_SERVICE_NAME=checkout
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment=production
```

Applications without an agent (serverless, PaaS) send directly with an **ingestion key** (**APM → Setup**):
`OTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.observe.example.com` and
`OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer opk_…"`. Snippets for Go, Node.js, Python, Java, .NET, PHP,
Ruby and Kubernetes: **APM → Setup** and [docs/apm](docs/apm/README.md).

### Step 5 — Optional features

| Feature | Enable |
|---|---|
| AI assistant | `OPENAPI_HOST`, `OPENAPI_MODEL`, `OPENAPI_APIKEY` in `.env` (any OpenAI-compatible API or AI router) — [docs/assistant](docs/assistant/README.md) |
| Web SSH terminal | `OP_TERMINAL_ENCRYPTION_KEY` in `.env` — [docs/deployment/web-terminal.md](docs/deployment/web-terminal.md) |
| Container image CVE scan | install [Trivy](https://trivy.dev) on monitored servers — [docs/security](docs/security/README.md) |
| PII redaction | `pipeline.redact_pii: [email, credit_card, jwt]` in `agent.yaml` — [docs/logs](docs/logs/log-intelligence.md) |
| FinOps prices | **FinOps → Pricing** — [docs/finops](docs/finops/README.md) |
| Remote actions (UFW, Kubernetes) | opt-in per server — [docs/agent/remote-actions.md](docs/agent/remote-actions.md) |

After changing `.env`: `sudo docker compose up -d`.

### Updating

| Component | How |
|---|---|
| Platform | set `OP_VERSION` in `.env`, then `cd /opt/observepilot && sudo git fetch --tags && sudo git checkout <new-tag> && cd deployments/docker && sudo docker compose pull && sudo docker compose up -d` |
| Agent (Linux) | re-run the installer with `OBSERVEPILOT_VERSION=<new>` (the agent keeps its identity) |
| Agent (fleet) | `observe agent upgrade <agent-id> <version>` for agents with `upgrade.enabled: true` |
| CLI | download the new release as in step 2 |

Database migrations run automatically when the API starts. Back up first:
[scripts/backup.sh](scripts/backup.sh) / [scripts/restore.sh](scripts/restore.sh).

---

## CLI

```text
observe login | logout | whoami | context | version
observe server     list | get | register | metrics | processes | services | disks | network | ports | apps
observe agent      install | register | status | logs | restart | upgrade | config | rotate | uninstall
observe docker     ps | inspect | stats | logs | images | volumes | networks | compose
observe kubernetes clusters | nodes | namespaces | pods | deployments | events | logs
observe metrics    query | top
observe logs       query | follow
observe alerts     list | get | silence | rules
observe dashboards list | export | apply | import-grafana | delete
observe diagnose   server | agent | connectivity
```

Every command supports `-o table|json|yaml|plain`. Examples:

```bash
observe context set --org default --project default
observe server metrics web-01 --period 1h
observe logs follow --server web-01 --container nginx
observe metrics query 'avg by (host_name) (system_cpu_busy)' --since 6h
observe dashboards apply -f dashboards/          # dashboards as code
observe alerts silence <alert-id> --duration 2h --comment "maintenance"
```

## Configuration

| Component | File | Environment override |
|---|---|---|
| Agent | [`configs/agent/agent.yaml`](configs/agent/agent.yaml) (installed to `/etc/observepilot/agent.yaml`) | `OBSERVEPILOT_<SECTION>_<KEY>`, e.g. `OBSERVEPILOT_PLATFORM_URL` |
| Platform API | [`configs/platform/platform.yaml`](configs/platform/platform.yaml) | `OBSERVEPILOT_API_<SECTION>_<KEY>`, e.g. `OBSERVEPILOT_API_STORAGE_POSTGRES_DSN`; AI assistant also `OPENAPI_HOST`, `OPENAPI_MODEL`, `OPENAPI_APIKEY` |
| Platform (Docker Compose) | `deployments/docker/.env` ([example](deployments/docker/production/.env.example)) | — |
| CLI | `~/.config/observepilot/config.yaml` (`observe context set`) | `OBSERVE_API_URL`, `OBSERVE_ORG`, `OBSERVE_PROJECT`; `OBSERVEPILOT_TOKEN` for automation |

Agent collectors can also be changed centrally at runtime (`observe agent config` or **Agents → Remote
configuration**).

## Ports

| Port | Component | Direction |
|---|---|---|
| 443 | Caddy / Traefik — dashboard, `api.`, `ingest.`, `otlp.`, `control.` | inbound to the platform (only public port) |
| 8080 | Platform API — REST | platform internal |
| 4319 | Platform API — OTLP/HTTP ingest | platform internal |
| 4317 | Platform API — OTLP/gRPC ingest (ingestion keys) | platform internal |
| 9090 | Platform API — gRPC agent control stream | platform internal |
| 3000 | Dashboard | platform internal |
| 4317 / 4318 | Agent — local OTLP receiver for applications (`127.0.0.1` by default) | local |
| 8790 | Agent — health endpoint (`127.0.0.1` only) | local |

Monitored servers only need **outbound** HTTPS to the platform.

## Security model

- Agents open outbound connections only and run as a dedicated non-root user; extra permissions are explicit,
  documented [capability profiles](docs/agent/capability-profiles.md).
- Enrollment tokens are short-lived, single-use, stored hashed, project-scoped and revocable. Ingestion keys are
  write-only, project-scoped, stored hashed and revocable.
- Telemetry is tagged with the organization of the authenticated agent / key on the server side; applications
  cannot choose their tenant. Queries are always restricted to the caller's organization and project.
- Users authenticate with Keycloak (OIDC, PKCE); roles: viewer, member, admin, owner. Sensitive actions are audited.
- The AI assistant only has read-only tools that run with the user's permissions; it is disabled until a provider
  is configured, and can run on a self-hosted model to keep data inside your network.
- Remote actions and the web terminal are opt-in and audited
  ([remote actions](docs/agent/remote-actions.md), [web terminal](docs/deployment/web-terminal.md)).
- Releases and container images are signed with cosign (Sigstore).

Please report vulnerabilities privately through
[GitHub Security Advisories](https://github.com/digitalrealmforgestudios/observepilot/security/advisories/new).

## Troubleshooting

| Symptom | Fix |
|---|---|
| `/readyz` reports a failed check | `sudo docker compose logs <service>` for the failing backend (postgres, victoriametrics, loki, tempo) |
| Sign-in loops back to the login page | check `OP_DOMAIN` / `OP_AUTH_ISSUER` match the public Keycloak URL; `docker compose logs keycloak api` |
| Agent: `not enrolled and no enrollment token is configured` | create a token (`observe server register`) and re-run the installer |
| Docker shows `permission_denied` | add the agent user to the `docker` group (`OBSERVEPILOT_PROFILES=docker`) |
| An agent shows `offline` | `observe diagnose server <server>`; on the server `journalctl -u observepilot-agent` |
| APM shows no services | apps must send to the agent (`localhost:4318`) or with an ingestion key; check `docker compose logs otel-collector` |
| AI assistant "not configured" | set `OPENAPI_HOST` and `OPENAPI_MODEL`, then `docker compose up -d api` |

## Releasing

Releases follow [Semantic Versioning](https://semver.org/) (`vMAJOR.MINOR.PATCH`). Pushing a tag runs the
[release workflow](.github/workflows/release.yml): GoReleaser builds the binaries, deb / rpm packages and
container images (`ghcr.io/digitalrealmforgestudios/observepilot-{api,agent,dashboard}`), writes
`checksums.txt` and signs it with cosign.

```bash
scripts/release.sh v0.2.0            # checks (gofmt, vet, golangci-lint, tests, dashboard build), tag, push
scripts/release.sh v0.2.0 --dry-run  # run the checks and show what would happen
```

The script requires a clean working tree on an up-to-date `main`, refuses existing tags, creates an annotated
tag and pushes it. Then watch the `release` workflow, check the release page, and (first release only) make the
three container images **Public** in *GitHub → Packages*.

## Repository layout

```text
cmd/{api,agent,observe}   entry points of the three binaries
internal/agent            agent (domain / application / infrastructure / interfaces)
internal/platform         Platform API (domain / application / infrastructure / delivery)
internal/cli              CLI (command / application / infrastructure / presentation)
internal/shared           build info, logging, configuration, wire contracts, control RPC
dashboard/                Next.js dashboard
api/{proto,openapi}       API contracts
deployments/              Docker Compose, Kubernetes, observability configs, systemd
packaging/                Linux / macOS / Windows installers
configs/                  example configuration
scripts/                  backup, restore, release
docs/                     documentation
```

## Documentation

| Topic | Link |
|---|---|
| Architecture | [docs/architecture/overview.md](docs/architecture/overview.md) |
| Agent — modes, discovery, metrics, logs | [docs/agent/README.md](docs/agent/README.md) |
| Agent capability profiles | [docs/agent/capability-profiles.md](docs/agent/capability-profiles.md) |
| APM & tracing — [instrumentation](docs/apm/instrumentation.md), [Kubernetes](docs/apm/kubernetes.md) | [docs/apm/README.md](docs/apm/README.md) |
| Custom dashboards & dashboards as code | [docs/dashboards/README.md](docs/dashboards/README.md) |
| Log intelligence | [docs/logs/log-intelligence.md](docs/logs/log-intelligence.md) |
| Security posture | [docs/security/README.md](docs/security/README.md) |
| FinOps | [docs/finops/README.md](docs/finops/README.md) |
| AI assistant | [docs/assistant/README.md](docs/assistant/README.md) |
| Remote actions and on-demand tasks | [docs/agent/remote-actions.md](docs/agent/remote-actions.md) |
| Integrations and SDK | [docs/agent/integrations-sdk.md](docs/agent/integrations-sdk.md) |
| Deployment, HA, retention, backup | [docs/deployment/README.md](docs/deployment/README.md) |
| Web terminal | [docs/deployment/web-terminal.md](docs/deployment/web-terminal.md) |
| REST API | [docs/api/README.md](docs/api/README.md) · [OpenAPI](api/openapi/observepilot.yaml) |
| Roadmap | [docs/roadmap/devops-roadmap.md](docs/roadmap/devops-roadmap.md) |
| Technical specification | [AGENTS.md](AGENTS.md) |

## Contributing

Contributions are welcome. Open an issue to discuss larger changes, keep the Clean Architecture boundaries
(domain packages must not import SDKs — enforced by tests), and make sure CI passes (`gofmt`, `go vet`,
`golangci-lint`, tests, dashboard typecheck and build). Contributor setup: [docs/development](docs/development/README.md).

## License

Licensed under the [Apache License 2.0](LICENSE).
