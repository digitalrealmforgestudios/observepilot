# ObservePilot — Checklist Pengerjaan

Dokumen ini melacak progres implementasi spesifikasi di [AGENTS.md](AGENTS.md).
Setiap item di-*check* (`[x]`) segera setelah selesai dikerjakan **dan** diverifikasi (build/test).

Legenda:

- `[x]` selesai & terverifikasi (compile / test / dijalankan)
- `[ ]` belum dikerjakan
- Catatan *(verifikasi terbatas)* = kode sudah ada & ter-compile, tetapi tidak bisa diuji end-to-end di mesin development (mis. butuh Linux/systemd, cluster Kubernetes, Windows).

---

## Phase 0 — Pemahaman Spesifikasi & Perencanaan

- [x] Membaca dan memahami seluruh AGENTS.md
- [x] Menentukan module path, layout monorepo, dan pemetaan section spesifikasi → package
- [x] Menyusun checklist pengerjaan ini

## Phase 1 — Project Foundation

- [x] `go.mod` + struktur monorepo (`cmd/`, `internal/`, `api/`, `deployments/`, `packaging/`, `configs/`, `docs/`, `scripts/`)
- [x] `internal/shared/buildinfo` (version, commit, date via ldflags)
- [x] `internal/shared/logger` (zap structured logging)
- [x] `internal/shared/contract` (DTO bersama agent ↔ platform ↔ CLI)
- [x] Configuration management (Viper) untuk agent, platform, CLI + contoh `configs/agent/agent.yaml`, `configs/platform/platform.yaml`
- [x] Binary `cmd/api` (Platform API) build independen
- [x] Binary `cmd/agent` (Agent) build independen
- [x] Binary `cmd/observe` (CLI) build independen
- [x] Health endpoint Platform API (`/healthz`, `/readyz`)
- [x] Health endpoint Agent lokal (127.0.0.1) `/healthz`, `/status`, `/metrics`
- [x] CLI dapat berkomunikasi dengan Platform API
- [x] `Makefile` (build, test, lint, proto, dashboard, docker)
- [x] CI GitHub Actions (`.github/workflows/ci.yml`)
- [x] Release pipeline (`.goreleaser.yaml` + `.github/workflows/release.yml`)
- [x] Dashboard foundation (Next.js + TS + Tailwind)
- [x] Unit test lulus (`go test ./...`)

## Phase 2 — Agent Core

### Domain layer
- [x] `domain/resource` — model resource terpadu (host, process, service, port, disk, netif, docker engine/container/image/network/volume, compose, k8s cluster/node/namespace/workload/pod/container)
- [x] Stable resource ID (deterministik, tidak bergantung nama saja)
- [x] `domain/collector` — interface `Collector`, `Discovery`, `MetricCollector`, `LogCollector`
- [x] `domain/telemetry` — model metric, log, trace
- [x] `domain/event` — resource event (added/updated/removed)
- [x] Domain tidak meng-import Docker SDK / client-go / OTel / DB (dicek via test arsitektur)

### Application layer
- [x] Collector registry
- [x] Collection scheduler (interval per collector, panic recovery, isolasi kegagalan)
- [x] Discovery manager (startup + periodic reconciliation + event-driven, deteksi added/removed)
- [x] Inventory store + publish ke platform
- [x] Telemetry pipeline: resource enrichment
- [x] Telemetry pipeline: processors (filter, attribute normalization, redaction, cardinality guard)
- [x] Telemetry pipeline: batching
- [x] Telemetry pipeline: sender dengan exponential backoff + retry
- [x] Agent lifecycle manager / runtime (start, graceful shutdown, context cancellation)
- [x] Config reload (SIGHUP + remote config)
- [x] Agent self-monitoring (CPU, memory, goroutine, collector health, last collection/export, queue size, dropped, retry, last heartbeat)

### Infrastructure layer
- [x] Persistent bounded queue (bbolt) — max size, retention, perilaku saat penuh, queue metrics
- [x] OTLP converter (domain telemetry → OTLP protobuf)
- [x] OTLP HTTP exporter (protobuf, gzip, auth header, timeout)

### Acceptance
- [x] Test: collector bisa start/stop independen
- [x] Test: error/panic collector tidak menghentikan agent
- [x] Test: telemetry bertahan saat network gagal sementara (dalam batas buffer)

## Phase 3 — Host Observability

- [x] Host discovery (hostname, OS, versi, kernel, arch, uptime, boot time, virtualization, host ID)
- [x] CPU discovery (model, cores, topology)
- [x] Memory discovery (RAM & swap)
- [x] Hardware discovery
- [x] CPU metrics (total, per-core, user, system, idle, iowait, steal, load average, frekuensi)
- [x] Memory metrics (total, used, available, cached, buffers, swap total/used/utilization)
- [x] Disk metrics (capacity, used, free, utilization, mount, fstype, inode, read/write bytes & ops, I/O time)
- [x] Filesystem discovery (mount & partisi)
- [x] Network metrics (RX/TX bytes, packets, errors, drops, koneksi, TCP state)
- [x] Network discovery (interface, alamat)
- [x] Process discovery + metrics (PID, nama, exe, CPU, mem, FD, state, start time, parent) dengan filter & top-N
- [x] System service discovery — interface extensible
- [x] Systemd adapter (D-Bus, Linux) *(verifikasi terbatas)*
- [x] Launchd adapter (macOS)
- [x] Port discovery (protokol, alamat, port, PID, nama proses, connection states)
- [x] Known service detection (nginx, postgres, redis, rabbitmq, mysql, minio, dst. dari proses/port)
- [x] Runtime discovery (Docker, containerd, CRI-O, kubelet, Kubernetes)

## Phase 4 — Agent Management (Control Plane)

- [x] Platform domain: organization, project, server, agent, resource, alert, user
- [x] PostgreSQL schema + migrasi ter-embed *(verifikasi terbatas: compile OK, belum dijalankan ke PostgreSQL karena tidak tersedia di mesin dev)*
- [x] Repository Postgres (sqlx + pgx) *(verifikasi terbatas: compile OK; E2E diverifikasi dengan store in-memory yang mengimplementasikan port yang sama)*
- [x] Enrollment token: short-lived, single-use, hashed, scoped org/project, revocable
- [x] Agent enrollment endpoint → agent identity + credential
- [x] Agent credential storage di agent (file permission 0600)
- [x] Agent authentication middleware (token hashed, validasi tenant dari identitas agent)
- [x] Heartbeat endpoint + Redis presence *(Redis adapter compile OK; E2E memakai fallback in-process)*
- [x] Stale heartbeat detection (online/offline)
- [x] Agent inventory publish endpoint (resource upsert, first/last seen, lifecycle state)
- [x] Collector health & capability coverage report
- [x] Remote configuration (versioned) — REST
- [x] gRPC control stream (push config) — proto + server + client *(codec JSON, tanpa protoc — lihat catatan)*
- [x] Agent version reporting
- [x] Agent heartbeat loop + enrollment flow di agent
- [x] Data plane: OTLP ingest gateway (auth agent, override atribut tenant, forward ke OTel Collector) — terpisah dari control plane

## Phase 5 — Docker Observability

- [x] Docker detection (socket default + endpoint configurable)
- [x] Docker discovery: engine version, containers, images, networks, volumes, labels, restart policy, health status *(diverifikasi terhadap Docker Engine nyata via Colima + fake Engine API test)*
- [x] Compose project discovery (label: project, service, working dir, config files)
- [x] Docker events → update inventory segera
- [x] Periodic reconciliation Docker
- [x] Container metrics (CPU, mem, limit, mem %, net RX/TX, block I/O, PIDs, uptime, restart count, state)
- [x] Label metric terbatas (high-cardinality → inventory/log attributes)
- [x] Container logs (stdout/stderr, timestamp, metadata, follow)
- [x] Deteksi logging driver tidak didukung + strategi alternatif (journald / file) + laporan eksplisit
- [x] Host monitoring tetap jalan saat Docker tidak tersedia (test)

## Phase 6 — Kubernetes Observability

- [x] Kubernetes detection (kubelet, kubeconfig, in-cluster, control plane components)
- [x] Mode agent: `host`, `node` (DaemonSet), `cluster` (Deployment)
- [x] Cluster collector: discovery via Watch API (namespaces, nodes, pods, deployments, statefulsets, daemonsets, jobs)
- [x] Kubernetes events
- [x] Cluster metrics (version, node count, ready nodes, namespaces, pods, deployments)
- [x] Node metrics (capacity, allocatable, conditions, readiness, pressure)
- [x] Pod metrics (phase, readiness, restarts, scheduling, container state, requests, limits)
- [x] Workload metrics (desired/available/ready/updated replicas, failed jobs, rollout status)
- [x] Node agent: kubelet stats summary (CPU/mem pod & container)
- [x] Kubernetes logs dari file node (`/var/log/pods`) dengan metadata k8s
- [x] Containerd discovery (namespaces & containers) *(verifikasi terbatas)*
- [x] Manifests: DaemonSet, Deployment, RBAC minimal (node vs cluster read), ServiceAccount, ConfigMap, Secret, NetworkPolicy
- [x] Kegagalan Cluster API tidak menghentikan node monitoring

## Phase 7 — Platform Query & Dashboard

### Platform API (query & management)
- [x] Keycloak OIDC auth (JWT verify) + mode dev
- [x] Organization & project management API
- [x] Server inventory API (list, get, processes, services, disks, network, ports, runtimes)
- [x] Docker API (containers, images, volumes, networks, compose projects)
- [x] Kubernetes API (clusters, nodes, namespaces, pods, deployments, events)
- [x] Metrics query API (VictoriaMetrics, tenant-scoped)
- [x] Logs query API (Loki, tenant-scoped) + follow (SSE)
- [x] Overview summary API
- [x] Agent management API
- [x] OpenAPI spec (`api/openapi/observepilot.yaml`)

### CLI
- [x] login (Auth Code + PKCE + system browser), logout, whoami *(mode dev diverifikasi E2E; alur PKCE Keycloak verifikasi terbatas — butuh Keycloak berjalan)*
- [x] Secure credential storage (OS keyring + fallback file) *(tidak dijalankan agar tidak menulis ke Keychain mesin ini; E2E memakai OBSERVEPILOT_TOKEN)*
- [x] Output: table, json, yaml, plain
- [x] `server` list/get/register/metrics/processes/services/disks/network/ports
- [x] `agent` install/register/status/logs/restart/upgrade/config/uninstall
- [x] `docker` ps/inspect/stats/logs/images/volumes/networks
- [x] `kubernetes` clusters/nodes/namespaces/pods/deployments/events/logs *(verifikasi terbatas: tidak ada cluster; discovery/metrics K8s diuji dengan fake clientset)*
- [x] `metrics` query/top
- [x] `logs` query/follow
- [x] `alerts` list/get/silence
- [x] `diagnose` server/agent/connectivity

### Dashboard
- [x] Layout, navigasi, tema, komponen UI (gaya shadcn/ui) *(build + HTTP 200 semua halaman; belum diuji visual di browser)*
- [x] Auth (Keycloak OIDC PKCE) + mode dev *(mode dev diverifikasi; alur OIDC verifikasi terbatas — butuh Keycloak)*
- [x] API client + TanStack Query
- [x] Overview page
- [x] Infrastructure list + server detail
- [x] Docker page (containers, compose projects, images, volumes, networks)
- [x] Kubernetes page
- [x] Metrics explorer (ECharts, time range, query history)
- [x] Logs explorer (filter, search, live tail)
- [x] Alerts page
- [x] Agent management page (+ instruksi instalasi)
- [x] `npm run build` sukses

## Phase 8 — Advanced Integrations

- [x] Integration framework (modul independen, auto-detect dari service discovery)
- [x] Prometheus exporter scraper (generic, untuk postgres_exporter, redis_exporter, mysqld_exporter, RabbitMQ, MinIO, nginx exporter)
- [x] Nginx stub_status native
- [x] Redis native (INFO)
- [x] PostgreSQL integration (via exporter / native stats)
- [x] MySQL, RabbitMQ, MinIO integration (via endpoint native/exporter)
- [x] HTTP probe (availability, latency, status)
- [x] TCP probe
- [x] TLS certificate monitoring (expiry, validity)
- [x] DNS probe (resolution, latency)
- [x] Capability coverage: service terdeteksi tanpa integrasi dilaporkan transparan
- [x] Custom integration SDK (doc + interface)

## Phase 9 — Production Hardening

- [x] Multi-tenant RBAC (role per organization: owner/admin/member/viewer)
- [x] Agent credential rotation (endpoint + rotasi otomatis agent)
- [x] Signed releases (cosign di goreleaser) + checksum
- [x] Agent auto-upgrade (opt-in, verifikasi checksum)
- [x] Retention policies (VictoriaMetrics, Loki, Postgres resources)
- [x] Quotas (per-org: jumlah server/agent, ingest rate limit)
- [x] Audit logs
- [x] Alert manager: rules, evaluator, state, silences, incident history
- [x] Alert routing & notifications (webhook, berdasarkan severity/label)
- [x] High availability (API stateless, leader lock Redis untuk job background)
- [x] Backup & restore (scripts Postgres, VictoriaMetrics, Loki)

## Deployment & Packaging

- [x] Dockerfile API, agent, dashboard
- [x] `deployments/docker/docker-compose.yaml` (Postgres, Redis, VictoriaMetrics, Loki, Tempo, OTel Collector, Keycloak, MinIO, API, dashboard) *(docker compose config valid; stack belum dijalankan)*
- [x] OTel Collector config (OTLP → VictoriaMetrics / Loki / Tempo)
- [x] Keycloak realm import (realm, clients CLI & dashboard)
- [x] systemd unit (`deployments/systemd`)
- [x] Linux install script (detect OS/arch, download, verify checksum & signature, service user, config dir, systemd, start, instruksi enrollment) *(sh -n OK; belum dijalankan di host Linux)*
- [x] macOS launchd plist + install
- [x] Windows Service install (PowerShell) *(verifikasi terbatas: tidak ada mesin Windows; binary agent cross-compile windows OK)*
- [x] Agent `service install/uninstall` (systemd/launchd/Windows Service via kardianos/service)
- [x] Capability profiles & dokumentasi implikasi keamanan

## Documentation

- [x] README.md (quickstart)
- [x] docs/architecture
- [x] docs/development
- [x] docs/agent (konfigurasi, capability profiles, collectors)
- [x] docs/deployment
- [x] docs/api

## MVP Verification (Section 22)

- [x] Agent installation *(binary + `service install` + installer Linux/macOS/Windows tersedia; agent dijalankan sebagai binary di macOS. Installer Linux belum dieksekusi di host Linux nyata)*
- [x] Agent enrollment
- [x] Agent heartbeat
- [x] Host CPU monitoring
- [x] Host memory monitoring
- [x] Disk monitoring
- [x] Network monitoring
- [x] Process discovery
- [x] Systemd service discovery *(adapter systemd D-Bus ter-compile untuk Linux; diverifikasi runtime via adapter launchd di macOS)*
- [x] Listening port discovery
- [x] Docker detection
- [x] Docker container discovery *(diverifikasi terhadap Docker Engine nyata via Colima)*
- [x] Docker container metrics *(diverifikasi terhadap Docker Engine nyata via Colima)*
- [x] Docker container logs *(diverifikasi terhadap Docker Engine nyata via Colima)*
- [x] Compose project discovery
- [x] OTLP ingestion *(E2E: agent → ingest gateway HTTP 200, tenant di-rewrite; forwarding ke OTel Collector nyata belum dijalankan)*
- [x] Metrics storage *(verifikasi terbatas: konfigurasi Collector → VictoriaMetrics + query path diuji dengan fake VictoriaMetrics; stack nyata belum dijalankan)*
- [x] Log storage *(verifikasi terbatas: konfigurasi Collector → Loki multi-tenant + query/SSE diuji dengan fake Loki; stack nyata belum dijalankan)*
- [x] Server inventory
- [x] Server dashboard
- [x] Docker dashboard
- [x] Metrics query from CLI *(diverifikasi dengan fake VictoriaMetrics/Loki; tenant extra_label / X-Scope-OrgID terkonfirmasi)*
- [x] Logs query from CLI *(diverifikasi dengan fake VictoriaMetrics/Loki; tenant extra_label / X-Scope-OrgID terkonfirmasi)*

---

## Catatan Verifikasi (penting)

Yang sudah diverifikasi nyata di mesin development (macOS):

- `go build` 3 binary independen + cross-compile linux/darwin/windows (amd64/arm64), `go vet`, `go test -race ./...` lulus.
- E2E dev mode: API (store in-memory, auth dev) ↔ agent (enroll, heartbeat, inventory, gRPC control stream + push config, OTLP ke ingest gateway HTTP 200) ↔ CLI (semua perintah utama) ↔ dashboard (`next build`, semua halaman HTTP 200, proxy REST + SSE).
- Docker discovery/metrics/logs terhadap Docker Engine nyata (Colima) — read-only.
- Query metrics/logs melalui API dengan fake VictoriaMetrics/Loki: tenant `extra_label` dan `X-Scope-OrgID` terkonfirmasi.

Belum bisa diverifikasi end-to-end karena layanan tidak tersedia di mesin ini:

- PostgreSQL nyata → jalankan `OBSERVEPILOT_TEST_POSTGRES_DSN=… go test -tags integration ./internal/platform/infrastructure/persistence/postgres/...`.
- Stack observability nyata (OTel Collector → VictoriaMetrics/Loki/Tempo), Redis, Keycloak OIDC → `make compose-up`.
- systemd D-Bus, installer Linux, Windows Service, cluster Kubernetes nyata.
- Metrics container containerd non-Kubernetes (nerdctl/ctr) belum didukung; container containerd di Kubernetes tercakup lewat kubelet stats, dan discovery containerd sudah ada.
- gRPC control stream memakai codec JSON (protoc lokal rusak & unduhan binary protoc/buf ditolak); kontrak `.proto` tetap tersedia, `make proto` untuk generate stub bila toolchain tersedia.

## Log Progres

| Tanggal | Catatan |
|---|---|
| 2026-12-04 | Checklist dibuat. |
| 2026-12-04 | Phase 1–3: monorepo, shared packages, agent core (scheduler, supervisor, discovery manager, pipeline + bbolt queue, OTLP exporter), host observability. Test acceptance Phase 2 lulus. |
| 2026-12-04 | Phase 5–6: Docker (diverifikasi ke Docker Engine nyata via Colima + fake Engine API), Kubernetes (fake clientset), containerd. |
| 2026-12-04 | Phase 4 & 7: Platform API (control plane REST + gRPC stream, data plane ingest), memory + PostgreSQL store, CLI, dashboard Next.js. E2E API ↔ agent ↔ CLI di dev mode lulus. |
| 2026-12-04 | Phase 8–9: integrations + probes + SDK, RBAC, rotasi kredensial, quota, audit, alerting, HA, retention, backup/restore, release bertanda tangan, deployment & docs. `go test -race ./...` lulus. |
