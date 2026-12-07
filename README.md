<div align="center">

# ObservePilot

**Install one agent. Discover and monitor everything on the server.**

Self-hosted infrastructure observability for servers, Docker, Kubernetes and the services running on them —
built on OpenTelemetry, VictoriaMetrics and Loki.

[Features](#features) · [Quick start](#quick-start) · [Production](#production-installation) · [CLI](#cli) · [Architecture](#architecture) · [Docs](#documentation)

</div>

---

## Table of contents

- [What is ObservePilot?](#what-is-observepilot)
- [Features](#features)
- [Architecture](#architecture)
- [Quick start](#quick-start)
  - [Prerequisites](#prerequisites)
  - [macOS](#macos)
  - [Linux](#linux)
  - [Windows](#windows)
  - [Open the dashboard](#open-the-dashboard)
- [Production installation](#production-installation)
  - [1. Platform (monitoring server)](#1-platform-monitoring-server)
    - [Existing Traefik, PostgreSQL or Keycloak](#17-existing-traefik-postgresql-or-keycloak)
  - [2. CLI (your workstation)](#2-cli-your-workstation)
  - [3. Agents (every monitored server)](#3-agents-every-monitored-server)
  - [Updating](#updating)
  - [Agent-only mode](#agent-only-mode-no-platform-yet)
  - [Evaluating locally with Docker Compose](#evaluating-locally-with-docker-compose)
- [CLI](#cli)
- [Configuration](#configuration)
- [Ports](#ports)
- [Security model](#security-model)
- [Troubleshooting](#troubleshooting)
- [Repository layout](#repository-layout)
- [Development](#development)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [License](#license)

## What is ObservePilot?

ObservePilot has three parts:

| Component | Binary / app | What it does |
|---|---|---|
| **Agent** | `observe-agent` | Runs on every monitored server. Discovers resources automatically, collects metrics and logs, buffers them on disk and ships them over OTLP. |
| **Platform API** | `observepilot-api` | The central backend: agent enrollment and management, inventory, metric/log queries, alerting, multi-tenancy. |
| **CLI** | `observe` | Operator interface for your terminal. |
| **Dashboard** | `dashboard/` (Next.js) | Web UI for infrastructure, Docker, Kubernetes, metrics, logs, alerts and agents. |

You do **not** register services, containers or pods by hand. When the agent starts on a server
that runs, for example, Docker Compose, nginx, PostgreSQL, Redis and systemd services, all of them
appear in the inventory on their own.

## Features

- **Automatic discovery** — host (OS, kernel, CPU, memory, hardware), filesystems, network interfaces,
  processes, systemd / launchd / Windows services, listening ports, container runtimes,
  Docker containers / images / networks / volumes, Compose projects, containerd, Kubernetes clusters /
  nodes / namespaces / workloads / pods, and well-known applications (nginx, PostgreSQL, MySQL, Redis,
  RabbitMQ, MinIO, Elasticsearch, Kafka, MongoDB, …).
- **Host metrics** — CPU (total, per core, iowait, steal, load), memory, swap, disk usage / inodes / I/O,
  network I/O / errors / TCP states, top-N processes, service state and restarts.
- **Docker** — container CPU, memory, network, block I/O, PIDs, health, restarts; container logs with
  explicit reporting of unsupported log drivers; live updates from Docker events.
- **Kubernetes** — node DaemonSet + cluster collector, kubelet stats, object state (pods, deployments,
  statefulsets, daemonsets, jobs), Kubernetes events and pod logs with full metadata.
- **Integrations & probes** — Prometheus exporters, nginx `stub_status`, Redis `INFO`, RabbitMQ and MinIO
  native endpoints, HTTP / TCP / TLS certificate / DNS probes, plus an SDK for new integrations.
- **Reliable pipeline** — persistent, size-bounded disk queue; telemetry survives platform outages and is
  delivered when connectivity returns.
- **Alerting** — threshold rules, silences, routing to webhook / Slack, incident history, offline-agent detection.
- **Secure by default** — outbound-only agents, single-use hashed enrollment tokens, rotatable agent
  credentials, tenant isolation, RBAC, audit log, signed releases, non-root agent.
- **Transparent coverage** — every agent reports which technologies it can observe, which are missing,
  which lack permissions and which need an integration.

## Architecture

```mermaid
flowchart LR
  subgraph S["Your servers"]
    A1[observe-agent]
    A2[observe-agent]
  end
  subgraph P["ObservePilot Platform"]
    API["Platform API<br/>REST · gRPC · OTLP ingest"]
    COL[OpenTelemetry Collector]
  end
  A1 & A2 -- outbound only --> API
  API --> COL
  COL --> VM[(VictoriaMetrics<br/>metrics)]
  COL --> LK[(Loki<br/>logs)]
  API --> PG[(PostgreSQL<br/>inventory)]
  API --> RD[(Redis)]
  CLI[observe CLI] --> API
  UI[Dashboard] --> API
```

Agents never need inbound ports. The CLI and dashboard only talk to the Platform API — never directly to
the storage backends. Details: [docs/architecture/overview.md](docs/architecture/overview.md).

---

## Quick start

The quick start runs **everything on your own machine with no external services**: the Platform API uses
in-memory storage and a development token, and an agent monitors the machine you are working on. It is the
fastest way to see ObservePilot working. For real servers see
[Production installation](#production-installation).

> [!NOTE]
> In quick-start mode, inventory, agent management and alerts work fully. Metric charts and log search
> need VictoriaMetrics and Loki — see [Evaluating locally with Docker Compose](#evaluating-locally-with-docker-compose).
> Data is lost when the API stops.

### Prerequisites

| Tool | Version | Needed for |
|---|---|---|
| [Git](https://git-scm.com/downloads) | any | cloning the repository |
| [Go](https://go.dev/dl/) | **1.27+** (see `go.mod`) | building the agent, API and CLI |
| [Node.js](https://nodejs.org/) | **22+** | the dashboard (optional) |
| `make` | any | convenience targets on macOS / Linux (optional) |
| Docker | Docker Desktop, Colima, Docker Engine … | the full stack and Docker monitoring (optional) |

The quick start uses three terminals: one for the **API**, one for the **agent** and one for the **CLI**.

---

### macOS

**1. Install the tools** (with [Homebrew](https://brew.sh)):

```bash
brew install go node git
```

**2. Clone and build:**

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git
cd observepilot
make build          # → bin/observepilot-api, bin/observe-agent, bin/observe
```

**3. Terminal 1 — start the Platform API:**

```bash
make dev-api
# listens on 127.0.0.1:8080 (REST), :4319 (OTLP ingest), :9090 (agent control stream)
```

**4. Terminal 2 — create an enrollment token and start the agent:**

```bash
export OBSERVEPILOT_TOKEN=dev-token-change-me-please
export OBSERVE_API_URL=http://127.0.0.1:8080

TOKEN=$(./bin/observe agent register -o plain | cut -f2)
make dev-agent TOKEN=$TOKEN
```

To also monitor Docker, point the agent at your Docker socket before `make dev-agent`:

```bash
# Docker Desktop
export OBSERVEPILOT_COLLECTORS_DOCKER_ENDPOINT=unix://$HOME/.docker/run/docker.sock
# Colima
export OBSERVEPILOT_COLLECTORS_DOCKER_ENDPOINT=unix://$HOME/.colima/default/docker.sock
```

**5. Terminal 3 — explore with the CLI:**

```bash
export OBSERVEPILOT_TOKEN=dev-token-change-me-please
export OBSERVE_API_URL=http://127.0.0.1:8080

./bin/observe server list
./bin/observe server services "$(hostname)"
./bin/observe server ports "$(hostname)"
./bin/observe docker ps -a
./bin/observe agent status
```

Continue with [Open the dashboard](#open-the-dashboard).

---

### Linux

**1. Install the tools.**

Debian / Ubuntu:

```bash
sudo apt-get update && sudo apt-get install -y git make curl
# Go: distribution packages are often too old — install the official release
curl -fsSL https://go.dev/dl/go1.27.4.linux-amd64.tar.gz | sudo tar -C /usr/local -xz
echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.profile && source ~/.profile
# Node.js 22 (only needed for the dashboard)
curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash - && sudo apt-get install -y nodejs
```

Fedora / RHEL:

```bash
sudo dnf install -y git make golang nodejs
go version   # must be 1.27 or newer; otherwise install from https://go.dev/dl/
```

Use `linux-arm64` instead of `linux-amd64` in the Go download URL on ARM machines.

**2. Clone and build:**

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git
cd observepilot
make build
```

**3. Terminal 1 — start the Platform API:**

```bash
make dev-api
```

**4. Terminal 2 — create an enrollment token and start the agent:**

```bash
export OBSERVEPILOT_TOKEN=dev-token-change-me-please
export OBSERVE_API_URL=http://127.0.0.1:8080

TOKEN=$(./bin/observe agent register -o plain | cut -f2)
make dev-agent TOKEN=$TOKEN
```

On Linux the agent finds Docker at `/var/run/docker.sock` automatically. Your user needs access to the
socket (member of the `docker` group); otherwise the agent reports Docker as `permission_denied` and keeps
monitoring everything else. systemd services are discovered over D-Bus without extra setup.

**5. Terminal 3 — explore with the CLI:**

```bash
export OBSERVEPILOT_TOKEN=dev-token-change-me-please
export OBSERVE_API_URL=http://127.0.0.1:8080

./bin/observe server list
./bin/observe server services "$(hostname)"
./bin/observe server ports "$(hostname)"
./bin/observe docker ps -a
./bin/observe agent status
```

Continue with [Open the dashboard](#open-the-dashboard).

---

### Windows

The commands below use **PowerShell**. `make` is not required.

**1. Install the tools** (with [winget](https://learn.microsoft.com/windows/package-manager/winget/)):

```powershell
winget install --id Git.Git -e
winget install --id GoLang.Go -e
winget install --id OpenJS.NodeJS.LTS -e
```

Close and reopen PowerShell so the new `PATH` is picked up, then check `go version` (1.27+).

**2. Clone and build:**

```powershell
git clone https://github.com/digitalrealmforgestudios/observepilot.git
cd observepilot
go build -o bin\observepilot-api.exe .\cmd\api
go build -o bin\observe-agent.exe   .\cmd\agent
go build -o bin\observe.exe         .\cmd\observe
```

**3. PowerShell window 1 — start the Platform API:**

```powershell
.\bin\observepilot-api.exe --config configs\platform\platform.dev.yaml
```

**4. PowerShell window 2 — create an enrollment token and start the agent:**

```powershell
$env:OBSERVEPILOT_TOKEN = "dev-token-change-me-please"
$env:OBSERVE_API_URL    = "http://127.0.0.1:8080"

$token = (.\bin\observe.exe agent register -o json | ConvertFrom-Json).token

$env:OBSERVEPILOT_AGENT_DATA_DIR                  = "$PWD\.dev\agent"
$env:OBSERVEPILOT_PLATFORM_URL                    = "http://127.0.0.1:8080"
$env:OBSERVEPILOT_PLATFORM_ENROLLMENT_TOKEN       = $token
$env:OBSERVEPILOT_PLATFORM_TLS_GRPC_INSECURE      = "true"
$env:OBSERVEPILOT_LOG_FORMAT                      = "console"
.\bin\observe-agent.exe run --config=
```

To monitor Docker Desktop as well, set
`$env:OBSERVEPILOT_COLLECTORS_DOCKER_ENDPOINT = "npipe:////./pipe/docker_engine"` before starting the agent.
Windows services are discovered through the Service Control Manager.

**5. PowerShell window 3 — explore with the CLI:**

```powershell
$env:OBSERVEPILOT_TOKEN = "dev-token-change-me-please"
$env:OBSERVE_API_URL    = "http://127.0.0.1:8080"

.\bin\observe.exe server list
.\bin\observe.exe server services $env:COMPUTERNAME
.\bin\observe.exe server ports $env:COMPUTERNAME
.\bin\observe.exe agent status
```

---

### Open the dashboard

In a new terminal, from the repository root:

```bash
cd dashboard
npm install
OBSERVEPILOT_API_URL=http://127.0.0.1:8080 npm run dev     # macOS / Linux
```

```powershell
cd dashboard
npm install
$env:OBSERVEPILOT_API_URL = "http://127.0.0.1:8080"; npm run dev   # Windows
```

Open <http://localhost:3000> and sign in with the development token `dev-token-change-me-please`.

> [!WARNING]
> The development token and in-memory storage are for local evaluation only. Never expose
> `configs/platform/platform.dev.yaml` to a network.

---

## Production installation

A production deployment has three parts. Install them in this order:

| # | What | Where | How |
|---|---|---|---|
| 1 | **Platform** — Platform API, dashboard, Keycloak, PostgreSQL, Redis, VictoriaMetrics, Loki, OpenTelemetry Collector, Caddy (HTTPS) | one Linux server ("monitoring server") | Docker Compose |
| 2 | **CLI** (`observe`) | your workstation — macOS, Linux or Windows | download from GitHub Releases |
| 3 | **Agent** (`observe-agent`) | every server you want to monitor — Linux, macOS, Windows, Kubernetes | installer / package from GitHub Releases |

```text
 server-01 ─┐
 server-02 ─┤  observe-agent (outbound HTTPS only)    ┌───────────────────────────┐
 server-03 ─┼───────────────────────────────────────▶ │ Monitoring server         │ ◀── browser (dashboard)
   …        │                                         │ Docker Compose + Caddy    │ ◀── observe CLI
 server-N  ─┘                                         └───────────────────────────┘
```

All servers report to the same platform, so you watch every server from one dashboard. Monitored servers
need **no inbound ports**.

> [!IMPORTANT]
> The CLI and agent installers download binaries from
> [GitHub Releases](https://github.com/digitalrealmforgestudios/observepilot/releases). They need at least
> one published release (see [Releasing](#releasing)).

### 1. Platform (monitoring server)

#### 1.1 Requirements

- A Linux server (Ubuntu 22.04/24.04 or Debian 12 recommended) with a public IP.
  Sizing for up to ~25 monitored servers: **4 vCPU, 8 GB RAM, 50 GB SSD** (logs use most of the disk).
- A domain. Create five DNS **A** records pointing to the server — the examples use `observe.example.com`:

  | Record | Used for |
  |---|---|
  | `observe.example.com` | dashboard |
  | `api.observe.example.com` | Platform API (CLI, agents) |
  | `ingest.observe.example.com` | agent telemetry (OTLP) |
  | `control.observe.example.com` | agent control stream (gRPC) |
  | `auth.observe.example.com` | Keycloak sign-in (only with the bundled Keycloak) |

- Ports **80** and **443** open to the internet (Let's Encrypt certificates are issued automatically).

#### 1.2 Install Docker and download ObservePilot

```bash
# Docker Engine + Compose plugin
curl -fsSL https://get.docker.com | sudo sh
docker compose version        # must be v2.24.4 or newer

# Firewall: SSH, HTTP, HTTPS only
sudo ufw allow OpenSSH && sudo ufw allow 80,443/tcp && sudo ufw --force enable

# ObservePilot (use a release tag, e.g. v0.1.1, for reproducible installs)
sudo git clone --branch v0.1.1 https://github.com/digitalrealmforgestudios/observepilot.git /opt/observepilot
cd /opt/observepilot/deployments/docker
```

#### 1.3 Configure

```bash
sudo cp production/.env.example .env
sudo chmod 600 .env
sudo nano .env
```

`.env` selects **what runs** and configures it; every `docker compose` command in `deployments/docker` reads
it, so no `-f` flags are needed. The default is a self-contained server (Caddy + bundled PostgreSQL and
Keycloak):

```ini
COMPOSE_FILE=docker-compose.yaml:production/docker-compose.prod.yaml:production/proxy-caddy.yaml
COMPOSE_PROFILES=bundled-postgres,bundled-keycloak
```

| Your server already has… | Change in `.env` | Details |
|---|---|---|
| nothing (dedicated server) | keep the defaults | — |
| **Traefik** on ports 80/443 | `proxy-caddy.yaml` → `proxy-traefik.yaml`, set `OP_TRAEFIK_*` | [1.7](#17-existing-traefik-postgresql-or-keycloak) |
| **PostgreSQL** | remove `bundled-postgres` from `COMPOSE_PROFILES`, set `OP_POSTGRES_DSN` | [1.7](#17-existing-traefik-postgresql-or-keycloak) |
| **Keycloak** | remove `bundled-keycloak` from `COMPOSE_PROFILES`, set `OP_AUTH_ISSUER` | [1.7](#17-existing-traefik-postgresql-or-keycloak) |

Values for the default setup (generate passwords with `openssl rand -hex 24`):

| Variable | Example | Meaning |
|---|---|---|
| `OP_VERSION` | `0.1.1` | image version (release tag without `v`) |
| `OP_DOMAIN` | `observe.example.com` | base domain from step 1.1 |
| `OP_ACME_EMAIL` | `ops@example.com` | Let's Encrypt registration e-mail (Caddy) |
| `OP_POSTGRES_PASSWORD` | random | bundled PostgreSQL password |
| `OP_KEYCLOAK_ADMIN_PASSWORD` | random | bundled Keycloak console admin (`https://auth.<domain>/admin`, user `admin`) |
| `OP_INITIAL_ADMIN_PASSWORD` | random | first password of the ObservePilot user `admin` (changed at first sign-in) |
| `OP_METRICS_RETENTION` | `30d` | metrics retention |

#### 1.4 Start

```bash
sudo docker compose pull          # release images from ghcr.io (OP_VERSION)
sudo docker compose up -d
sudo docker compose ps
```

Keycloak needs about a minute before sign-in works; the API waits for it.

All data — PostgreSQL, Keycloak, Redis, VictoriaMetrics, Loki, Caddy certificates — lives in named Docker
volumes (`docker volume ls | grep observepilot`). `docker compose down` / `up` and image upgrades keep it;
**only `docker compose down -v` deletes it.**

#### 1.5 Verify

```bash
curl -s https://api.observe.example.com/healthz     # {"status":"ok",...}
curl -s https://api.observe.example.com/readyz      # every check "ok"
```

If something fails, read the logs:

```bash
sudo docker compose logs --tail=100 api
sudo docker compose logs --tail=100 caddy keycloak otel-collector   # whichever you run
```

#### 1.6 First sign-in

1. Open `https://observe.example.com` → **Sign in with Keycloak**.
2. User `admin`, password = `OP_INITIAL_ADMIN_PASSWORD` (or the one printed in [1.7](#17-existing-traefik-postgresql-or-keycloak) step c).
   You are asked to set a new password.
3. The **first user to sign in becomes owner** of the `default` organization.
4. Add more users in Keycloak (realm `observepilot`). New users join the `default` organization as viewers;
   owners can change roles.

> The platform can also run on macOS or Windows with Docker Desktop using the same commands, but a Linux
> server is recommended for production (public HTTPS, always on).

#### 1.7 Existing Traefik, PostgreSQL or Keycloak

Use what the server already runs for other applications; ObservePilot still runs its own Redis,
VictoriaMetrics, Loki and OpenTelemetry Collector on a private network and publishes no host port. Internal
services use `observepilot-*` network aliases, so they never collide with other containers (e.g. another
`redis`) on shared networks.

**a) Find the names**

```bash
docker ps --format '{{.Names}}\t{{.Ports}}'                                            # container names
docker inspect <traefik> --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}} {{end}}'
docker inspect <traefik> --format '{{join .Args "\n"}}' | grep -iE 'entrypoints|certificatesresolvers'
docker inspect <postgres> --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}} {{end}}'
```

If Traefik is configured by a file, read the entry point (e.g. `websecure`) and certificate resolver (e.g.
`letsencrypt`) from its `traefik.yml`.

**b) Existing PostgreSQL — create a database and user**

```bash
PGPASS=$(openssl rand -hex 24); echo "$PGPASS"     # goes into OP_POSTGRES_DSN
docker exec -i <postgres> psql -U postgres <<SQL
CREATE ROLE observepilot LOGIN PASSWORD '$PGPASS';
CREATE DATABASE observepilot OWNER observepilot;
SQL
```

`-U` is the superuser of that container (`POSTGRES_USER`, default `postgres`). Tables are created when the
API starts. No extensions are needed.

**c) Existing Keycloak — import the realm**

```bash
INITPW=$(openssl rand -hex 12); echo "first password of user admin: $INITPW"
sed -e 's/${OP_DOMAIN}/observe.example.com/g' -e "s/\${OP_INITIAL_ADMIN_PASSWORD}/$INITPW/g" \
    production/keycloak/observepilot-realm.json > ~/observepilot-realm.json
```

Keycloak admin console → realm dropdown → **Create realm** → **Browse…** → `observepilot-realm.json` →
**Create**. It adds a separate realm `observepilot` (clients `observepilot-dashboard`, `observepilot-cli`,
user `admin`); your other realms are untouched.

**d) `.env`** — example for Traefik + existing PostgreSQL and Keycloak on the network `lab_default`:

```ini
COMPOSE_FILE=docker-compose.yaml:production/docker-compose.prod.yaml:production/proxy-traefik.yaml:production/shared-network.yaml
COMPOSE_PROFILES=
OP_VERSION=0.1.1
OP_DOMAIN=observe.example.com
OP_TRAEFIK_NETWORK=traefik-proxy
OP_TRAEFIK_ENTRYPOINT=websecure
OP_TRAEFIK_CERTRESOLVER=letsencrypt
OP_SHARED_NETWORK=lab_default
OP_POSTGRES_DSN=postgres://observepilot:<PGPASS>@postgres-server:5432/observepilot?sslmode=disable
OP_AUTH_ISSUER=https://sso.example.com/realms/observepilot
OP_AUTH_DISCOVERY_URL=http://keycloak:8080/realms/observepilot
```

| Variable | Meaning |
|---|---|
| `production/shared-network.yaml` + `OP_SHARED_NETWORK` | joins the API to the network of your PostgreSQL / Keycloak so it can use their container names. Not needed if PostgreSQL is published on the host — then use `@host.docker.internal:5432` in the DSN |
| `OP_POSTGRES_DSN` | database from step b |
| `OP_AUTH_ISSUER` | **public** URL of the realm from step c — must match the `iss` of the tokens |
| `OP_AUTH_DISCOVERY_URL` | optional internal URL of the same realm (Keycloak with HTTP enabled, on the shared network); unreachable → the public issuer is used |

DNS: `observe.example.com`, `api.`, `ingest.`, `control.` → this server (no `auth.` record with an existing
Keycloak). Then [start](#14-start) as usual.

> **Traefik and long-lived connections.** Traefik v3 ends requests after `readTimeout` (default 60 s). The
> agent reconnects its control stream automatically; for fewer reconnects and for `observe logs follow`, set
> `--entrypoints.websecure.transport.respondingTimeouts.readTimeout=0` on your Traefik.

---

### 2. CLI (your workstation)

Replace `amd64` with `arm64` on ARM machines (Apple Silicon Macs are `arm64`).

**macOS**

```bash
ARCH=$(uname -m | sed 's/x86_64/amd64/')            # arm64 or amd64
curl -fsSL -o /tmp/observe.tar.gz \
  https://github.com/digitalrealmforgestudios/observepilot/releases/latest/download/observe_darwin_${ARCH}.tar.gz
tar -xzf /tmp/observe.tar.gz -C /tmp observe
sudo install -m 0755 /tmp/observe /usr/local/bin/observe
observe --version
```

**Linux**

```bash
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSL -o /tmp/observe.tar.gz \
  https://github.com/digitalrealmforgestudios/observepilot/releases/latest/download/observe_linux_${ARCH}.tar.gz
tar -xzf /tmp/observe.tar.gz -C /tmp observe
sudo install -m 0755 /tmp/observe /usr/local/bin/observe
observe --version
```

**Windows** (PowerShell **as Administrator**)

```powershell
$dir = "C:\Program Files\ObservePilot"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
Invoke-WebRequest https://github.com/digitalrealmforgestudios/observepilot/releases/latest/download/observe_windows_amd64.zip -OutFile "$env:TEMP\observe.zip"
Expand-Archive "$env:TEMP\observe.zip" -DestinationPath $dir -Force
[Environment]::SetEnvironmentVariable("Path", $env:Path + ";$dir", "Machine")
# open a new PowerShell window, then:
observe --version
```

**Sign in** (all platforms) — opens your browser for Keycloak:

```bash
observe login --api-url https://api.observe.example.com
observe context set --api-url https://api.observe.example.com
observe whoami
```

---

### 3. Agents (every monitored server)

#### 3.1 Create an enrollment token per server

Each server needs its own token. Tokens are single-use and valid for one hour.

```bash
observe server register              # prints the token (ope_…) and an install command
```

or in the dashboard: **Agents → Install an agent → Generate token**.

For many servers at once:

```bash
for i in $(seq 1 10); do observe server register --description "server-$i" -o plain | cut -f2; done > tokens.txt
```

In the commands below replace `ope_xxx` with the token and `https://api.observe.example.com` with your API URL.

#### 3.2 Linux

Supported: Ubuntu, Debian, RHEL, Rocky, Alma, Fedora, Amazon Linux (systemd, amd64 / arm64 / armv7).

**Option A — one-line installer (recommended):**

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/linux/install-agent.sh | \
  sudo OBSERVEPILOT_URL=https://api.observe.example.com \
       OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx \
       OBSERVEPILOT_SKIP_SIGNATURE=1 sh
```

The installer downloads the release for your architecture, verifies the SHA-256 checksum, creates the
non-root `observepilot` user, writes `/etc/observepilot/agent.yaml`, installs a hardened systemd service and
starts it. Options:

| Variable | Purpose |
|---|---|
| `OBSERVEPILOT_VERSION=0.1.0` | install a specific version (default: latest) |
| `OBSERVEPILOT_PROFILES=docker,logs,full-host` | extra access — see [capability profiles](docs/agent/capability-profiles.md); `docker` is enabled automatically when a `docker` group exists |
| `OBSERVEPILOT_SKIP_SIGNATURE=1` | verify the checksum only. Omit it if [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is installed to also verify the release signature |

**Option B — `.deb` / `.rpm` package:** download `observepilot-agent_*_linux_<arch>.deb` (or `.rpm`) from the
[release page](https://github.com/digitalrealmforgestudios/observepilot/releases/latest), then:

```bash
sudo apt install ./observepilot-agent_*_linux_amd64.deb      # Debian/Ubuntu
# sudo dnf install ./observepilot-agent_*_linux_amd64.rpm    # RHEL/Fedora

# point the packaged config at your platform
sudo sed -i 's#^  url: .*#  url: https://api.observe.example.com#' /etc/observepilot/agent.yaml
grep -A3 '^platform:' /etc/observepilot/agent.yaml        # url + enrollment_token_file

printf '%s' 'ope_xxx' | sudo tee /etc/observepilot/enrollment-token >/dev/null
sudo chown observepilot /etc/observepilot/enrollment-token && sudo chmod 0400 /etc/observepilot/enrollment-token
sudo systemctl daemon-reload && sudo systemctl enable --now observepilot-agent
```

**Check:**

```bash
systemctl status observepilot-agent --no-pager
journalctl -u observepilot-agent -n 30 --no-pager      # look for "agent enrolled" and "control stream connected"
sudo observe-agent status --config /etc/observepilot/agent.yaml
```

#### 3.3 macOS

Runs as a launchd daemon (Intel and Apple Silicon):

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/darwin/install.sh | \
  sudo OBSERVEPILOT_URL=https://api.observe.example.com OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx sh
```

Configuration: `/usr/local/etc/observepilot/agent.yaml`. Logs: `/usr/local/var/log/observepilot-agent.err.log`.

```bash
sudo observe-agent status --config /usr/local/etc/observepilot/agent.yaml
```

#### 3.4 Windows

Runs as the `observepilot-agent` Windows service. In PowerShell **as Administrator**:

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/windows/install.ps1 -OutFile "$env:TEMP\install.ps1"
powershell -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1" -Url https://api.observe.example.com -Token ope_xxx
Get-Service observepilot-agent
```

Configuration: `C:\ProgramData\ObservePilot\agent.yaml`. Logs: Windows Event Viewer → Application.

#### 3.5 Kubernetes

Node agent DaemonSet + cluster collector Deployment with read-only RBAC:

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git && cd observepilot
# edit deployments/kubernetes/agent/config.yaml: two enrollment tokens + platform.url
kubectl apply -k deployments/kubernetes/agent
kubectl -n observepilot get pods
```

#### 3.6 Verify from the platform

```bash
observe server list                  # every enrolled server, online / offline
observe agent status <agent-id>      # collectors and capability coverage
observe diagnose server <server>     # heartbeat, collector errors, permissions, buffer
```

New servers appear in the dashboard within seconds; metric charts fill in after one or two minutes.

---

### Updating

| Component | How |
|---|---|
| Platform | `cd /opt/observepilot && sudo git fetch --tags && sudo git checkout <new-tag> && cd deployments/docker && sudo docker compose pull && sudo docker compose up -d` (set `OP_VERSION` in `.env` first) |
| Agent (Linux) | re-run the installer with `OBSERVEPILOT_VERSION=<new>` (no token needed — the agent keeps its identity) |
| Agent (fleet) | `observe agent upgrade <agent-id> <version>` for agents with `upgrade.enabled: true` |
| CLI | download the new release as in step 2 |

### Agent-only mode (no platform yet)

The agent also runs without a platform: it discovers and collects locally, buffers telemetry on disk
(bounded by `buffer.max_bytes`) and sends it once a token is configured. Install it with the Linux package
(option B) or the installer (option A) but **without** an enrollment token — no network connection is made
until a token exists. Inspect it locally:

```bash
curl -s 127.0.0.1:8790/status | jq '.status.collectors[] | "\(.state) \(.name)"'
curl -s 127.0.0.1:8790/inventory | jq -r '.[].type' | sort | uniq -c
```

### Evaluating locally with Docker Compose

To try the full stack on a laptop (no domain, no HTTPS):

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git && cd observepilot
docker compose -f deployments/docker/docker-compose.yaml up -d --build
```

Dashboard <http://localhost:3000> · API <http://localhost:8080> · Keycloak <http://localhost:8081>
(user `admin` / `change-me-now`). Override busy ports with `OP_API_PORT`, `OP_DASHBOARD_PORT`,
`OP_KEYCLOAK_PORT`. Stop with `docker compose -f deployments/docker/docker-compose.yaml down`.

---

## CLI

```text
observe login | logout | whoami | context
observe server     list | get | register | metrics | processes | services | disks | network | ports | apps
observe agent      install | register | status | logs | restart | upgrade | config | rotate | uninstall
observe docker     ps | inspect | stats | logs | images | volumes | networks | compose
observe kubernetes clusters | nodes | namespaces | pods | deployments | events | logs
observe metrics    query | top
observe logs       query | follow
observe alerts     list | get | silence | rules
observe diagnose   server | agent | connectivity
```

Every command supports `-o table|json|yaml|plain`. Examples:

```bash
observe login --api-url https://observe.mycompany.com
observe context set --org default --project default        # save defaults
observe server metrics web-01 --period 1h
observe docker stats web-01
observe logs query --server web-01 --source docker --since 30m
observe logs follow --server web-01 --container nginx
observe metrics query 'avg by (host_name) (system_cpu_busy)' --since 6h
observe metrics top --kind container --metric memory
observe agent config --project default --set collectors.process.interval=60s
observe alerts silence <alert-id> --duration 2h --comment "maintenance"
```

## Configuration

| Component | File | Environment override |
|---|---|---|
| Agent | [`configs/agent/agent.yaml`](configs/agent/agent.yaml) (installed to `/etc/observepilot/agent.yaml`) | `OBSERVEPILOT_<SECTION>_<KEY>`, e.g. `OBSERVEPILOT_PLATFORM_URL` |
| Platform API | [`configs/platform/platform.yaml`](configs/platform/platform.yaml) | `OBSERVEPILOT_API_<SECTION>_<KEY>`, e.g. `OBSERVEPILOT_API_STORAGE_POSTGRES_DSN` |
| CLI | `~/.config/observepilot/config.yaml` (`observe context set`) | `OBSERVE_API_URL`, `OBSERVE_ORG`, `OBSERVE_PROJECT`; `OBSERVEPILOT_TOKEN` for automation |

Agent collectors and intervals can also be changed centrally at runtime (`observe agent config` or
**Agents → Remote configuration**); connected agents apply changes immediately.

## Ports

| Port | Component | Direction |
|---|---|---|
| 8080 | Platform API — REST (CLI, dashboard, agent enrollment / heartbeat) | inbound to the platform |
| 4319 | Platform API — OTLP ingest (agent telemetry) | inbound to the platform |
| 9090 | Platform API — gRPC agent control stream | inbound to the platform |
| 3000 | Dashboard | inbound to the platform |
| 8790 | Agent local health endpoint (`127.0.0.1` only) | local only |

In the [production setup](#production-installation) these sit behind Caddy and only **443** is public
(`api.`, `ingest.`, `control.` subdomains). Monitored servers only need **outbound** HTTPS to the platform.

## Security model

- Agents open outbound connections only and run as a dedicated non-root user; extra permissions are explicit,
  documented [capability profiles](docs/agent/capability-profiles.md).
- Enrollment tokens are short-lived, single-use, stored hashed, project-scoped and revocable.
- Each agent gets its own rotatable credential; human tokens are never reused by agents.
- Every piece of telemetry is tagged with the organization of the authenticated agent on the server side;
  queries are always restricted to the caller's organization.
- Users authenticate with Keycloak (OIDC, PKCE); roles: viewer, member, admin, owner. Sensitive actions are audited.
- Releases and container images are signed with cosign (Sigstore).

Please report vulnerabilities privately through
[GitHub Security Advisories](https://github.com/digitalrealmforgestudios/observepilot/security/advisories/new) rather than public issues.
- **Remote actions are opt-in.** The dashboard can inspect containers, list connections, firewall rules
  and Kubernetes YAML on demand (read-only). Changing UFW rules or evicting / applying Kubernetes objects is
  **disabled by default** and needs the server owner's opt-in in the local `agent.yaml`, the matching
  privileges (`firewall-admin` profile, `rbac-actions.yaml`) and the `infra:operate` permission (admin /
  owner). Every action is audited; Secrets are never read. See [docs/agent/remote-actions.md](docs/agent/remote-actions.md).
- **Web terminal is opt-in.** SSH from the dashboard is disabled until `terminal.encryption_key` is set; it is
  limited to admins / owners, SSH logins are encrypted at rest, host keys are pinned, and every session is
  audited and recorded. See [docs/deployment/web-terminal.md](docs/deployment/web-terminal.md).


## Troubleshooting

| Symptom | Fix |
|---|---|
| `address already in use` when starting the API | another program uses 8080 / 4319 / 9090 — change `http.listen`, `ingest.listen`, `grpc.listen` in the config |
| CLI: `not logged in` | run `observe login`, or set `OBSERVEPILOT_TOKEN` |
| Agent: `not enrolled and no enrollment token is configured` | create a token (`observe server register`) and set `OBSERVEPILOT_ENROLLMENT_TOKEN` or run `observe-agent enroll --token …` |
| Docker shows `permission_denied` | add the agent user to the `docker` group (`OBSERVEPILOT_PROFILES=docker`) |
| Docker shows `unavailable` | Docker is not running or the socket path differs — set `collectors.docker.endpoint` |
| Metric or log queries return HTTP 503 | VictoriaMetrics / Loki are not reachable — use the full stack or check `GET /readyz` |
| An agent shows `offline` | `observe diagnose server <server>`; on the server: `journalctl -u observepilot-agent` and `observe-agent status` |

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
docs/                     documentation
```

## Development

```bash
make build      # build the three binaries
make test       # unit tests            (make race — with the race detector)
make lint       # go vet / golangci-lint
make cross      # cross-compile agent and CLI for Linux, macOS, Windows
make help       # all targets
```

PostgreSQL repository tests run against a real database:

```bash
OBSERVEPILOT_TEST_POSTGRES_DSN=postgres://observepilot:observepilot@localhost:5432/observepilot?sslmode=disable \
  go test -tags integration ./internal/platform/infrastructure/persistence/postgres/...
```

More in [docs/development](docs/development/README.md).

### Releasing

Releases follow [Semantic Versioning](https://semver.org/) (`vMAJOR.MINOR.PATCH`). Pushing a tag runs the
[release workflow](.github/workflows/release.yml): GoReleaser builds the binaries for every platform, the
deb / rpm packages and the container images (`ghcr.io/digitalrealmforgestudios/observepilot-{api,agent,dashboard}`),
writes `checksums.txt` and signs it with cosign (keyless). The installers download from these releases.

1. **Make sure `main` is green.** The [CI workflow](.github/workflows/ci.yml) must pass, including
   `golangci-lint` and `release-dry-run` (a GoReleaser snapshot build that checks every installer asset exists).
   Locally: `make lint test`.
2. **Tag and push** (annotated tag, from an up-to-date `main`):

   ```bash
   git switch main && git pull --ff-only
   git tag -a v0.1.1 -m "v0.1.1"
   git push origin v0.1.1
   ```

3. **Wait for the `release` workflow** (Actions tab, ~10–15 min). If it fails, fix the cause on `main`, then
   delete the release (if one was created) and the tag, and tag again:

   ```bash
   git push --delete origin v0.1.1 && git tag -d v0.1.1
   ```

4. **Check the release page**: `checksums.txt`, `checksums.txt.sig/.pem`, `observe-agent_<os>_<arch>`,
   `observe_<os>_<arch>`, `observepilot-agent_<version>_linux_<arch>.deb/.rpm`.
5. **First release only:** in *GitHub → Packages*, set the three container images to **Public** so servers can
   pull them without logging in to ghcr.io.
6. **Smoke test** on a fresh Linux server with the [one-line installer](#32-linux).

## Documentation

| Topic | Link |
|---|---|
| Architecture | [docs/architecture/overview.md](docs/architecture/overview.md) |
| Agent — modes, discovery, metrics, logs | [docs/agent/README.md](docs/agent/README.md) |
| Agent capability profiles | [docs/agent/capability-profiles.md](docs/agent/capability-profiles.md) |
| Remote actions (firewall, Kubernetes) and on-demand tasks | [docs/agent/remote-actions.md](docs/agent/remote-actions.md) |
| Integrations and SDK | [docs/agent/integrations-sdk.md](docs/agent/integrations-sdk.md) |
| Deployment, HA, retention, backup | [docs/deployment/README.md](docs/deployment/README.md) |
| Web terminal (SSH from the dashboard) | [docs/deployment/web-terminal.md](docs/deployment/web-terminal.md) |
| REST API | [docs/api/README.md](docs/api/README.md) · [OpenAPI](api/openapi/observepilot.yaml) |
| Technical specification | [AGENTS.md](AGENTS.md) |
| Implementation progress | [CHECKLIST.md](CHECKLIST.md) |

## Contributing

Contributions are welcome. Before opening a pull request:

1. Open an issue to discuss larger changes.
2. Keep the Clean Architecture boundaries (domain packages must not import SDKs — enforced by tests).
3. Run `make fmt lint test` and, for dashboard changes, `cd dashboard && npm run typecheck && npm run build`.

## License

Licensed under the [Apache License 2.0](LICENSE).
