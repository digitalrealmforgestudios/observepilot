<div align="center">

# ObservePilot

**Install one agent. Discover and monitor everything on the server.**

Self-hosted infrastructure observability for servers, Docker, Kubernetes and the services running on them —
built on OpenTelemetry, VictoriaMetrics and Loki.

[Features](#features) · [Quick start](#quick-start) · [Install agents](#installing-agents-on-your-servers) · [CLI](#cli) · [Architecture](#architecture) · [Docs](#documentation)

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
- [Running the full stack (Docker Compose)](#running-the-full-stack-docker-compose)
- [Installing agents on your servers](#installing-agents-on-your-servers)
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
fastest way to see ObservePilot working. For a production-like setup see
[Running the full stack](#running-the-full-stack-docker-compose).

> [!NOTE]
> In quick-start mode, inventory, agent management and alerts work fully. Metric charts and log search
> need VictoriaMetrics and Loki — start the [full stack](#running-the-full-stack-docker-compose) for those.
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

## Running the full stack (Docker Compose)

The Compose file starts the complete platform: PostgreSQL, Redis, VictoriaMetrics, Loki, the OpenTelemetry
Collector, Keycloak (single sign-on), the Platform API and the dashboard. It works the same on macOS,
Linux and Windows (Docker Desktop).

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git
cd observepilot
docker compose -f deployments/docker/docker-compose.yaml up -d --build
```

| URL | What |
|---|---|
| <http://localhost:3000> | Dashboard |
| <http://localhost:8080> | Platform API (point agents and the CLI here) |
| <http://localhost:8081> | Keycloak — first login `admin` / `change-me-now` (you will be asked to change it) |

Sign in to the dashboard or run `observe login --api-url http://localhost:8080` (opens your browser).
The first user becomes owner of the `default` organization.

Ports already in use? Override them, e.g. `OP_API_PORT=18080 OP_DASHBOARD_PORT=13000 docker compose … up -d`.
Optional profiles: `--profile traces` (Tempo), `--profile archive` (MinIO), `--profile grafana`.

Stop with `docker compose -f deployments/docker/docker-compose.yaml down` (add `-v` to delete data).

---

## Installing agents on your servers

1. Create a one-time enrollment token (valid for one hour, single use):

   ```bash
   observe server register
   ```

   or use **Agents → Install an agent** in the dashboard.

2. Run the installer for the server's operating system. Replace `PLATFORM_URL` with the address of your
   Platform API (for example `https://observe.mycompany.com` or `http://10.0.0.5:8080`) and `ope_xxx` with
   the token.

**Linux** (systemd — Ubuntu, Debian, RHEL, Rocky, Fedora, Amazon Linux, …):

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/linux/install-agent.sh | \
  sudo OBSERVEPILOT_URL=PLATFORM_URL OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx sh
```

The installer detects the architecture, downloads the agent from
[GitHub Releases](https://github.com/digitalrealmforgestudios/observepilot/releases), verifies the SHA-256 checksum and
the cosign signature, creates a dedicated non-root `observepilot` user, installs a hardened systemd service
and starts it. Useful options (environment variables):

| Variable | Purpose |
|---|---|
| `OBSERVEPILOT_VERSION=1.2.0` | install a specific version (default: latest release) |
| `OBSERVEPILOT_PROFILES=docker,logs,full-host` | grant extra access — see [capability profiles](docs/agent/capability-profiles.md) |
| `OBSERVEPILOT_SKIP_SIGNATURE=1` | rely on the checksum only when `cosign` is not installed |

**macOS** (launchd):

```bash
curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/darwin/install.sh | \
  sudo OBSERVEPILOT_URL=PLATFORM_URL OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx sh
```

**Windows** (Windows Service — run PowerShell **as Administrator**):

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/windows/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Url PLATFORM_URL -Token ope_xxx
```

**Kubernetes** (node agent DaemonSet + cluster collector Deployment, read-only RBAC):

```bash
git clone https://github.com/digitalrealmforgestudios/observepilot.git && cd observepilot
# edit deployments/kubernetes/agent/config.yaml: two enrollment tokens + your PLATFORM_URL
kubectl apply -k deployments/kubernetes/agent
```

After a few seconds the server appears in `observe server list` and in the dashboard. Check an agent with:

```bash
observe agent status                 # all agents
observe agent status <agent-id>      # collectors and capability coverage
observe diagnose server <server>     # heartbeat, collector errors, permissions, buffer
```

> [!IMPORTANT]
> The installers download binaries from GitHub Releases, so they require at least one published release
> (created by pushing a `v*` tag — see [Releasing](#releasing)).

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

Monitored servers only need **outbound** access to 8080, 4319 and 9090 (or your TLS load balancer).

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

Pushing a tag such as `v1.0.0` runs the [release workflow](.github/workflows/release.yml): GoReleaser builds
the binaries for all platforms, deb / rpm packages and container images, writes `checksums.txt` and signs
everything with cosign. The installers above download from these releases.

## Documentation

| Topic | Link |
|---|---|
| Architecture | [docs/architecture/overview.md](docs/architecture/overview.md) |
| Agent — modes, discovery, metrics, logs | [docs/agent/README.md](docs/agent/README.md) |
| Agent capability profiles | [docs/agent/capability-profiles.md](docs/agent/capability-profiles.md) |
| Integrations and SDK | [docs/agent/integrations-sdk.md](docs/agent/integrations-sdk.md) |
| Deployment, HA, retention, backup | [docs/deployment/README.md](docs/deployment/README.md) |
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
