# ObservePilot
## Technical Architecture & Development Specification

**Project:** ObservePilot – Infrastructure Observability Platform  
**Architecture:** Distributed Agent-Based, Modular Clean Architecture  
**Primary Language:** Go  
**Interfaces:** CLI + Web Dashboard + Server Agent  
**Telemetry Standard:** OpenTelemetry (OTLP)  
**Deployment Model:** Self-hosted / Cloud / Hybrid  
**Document Status:** Technical Design Specification

---

# 1. Product Overview

## 1.1. Objective

ObservePilot adalah infrastructure observability platform yang bertujuan memberikan kemampuan monitoring secara menyeluruh terhadap server dan seluruh resource yang berjalan di dalamnya.

ObservePilot harus mampu melakukan automatic discovery terhadap resource yang tersedia pada sebuah server, tanpa mengharuskan pengguna mendaftarkan setiap service, container, atau workload secara manual.

Contoh:

Ketika pengguna menginstall ObservePilot Agent pada sebuah Linux server, kemudian server tersebut memiliki:

- Docker Engine
- Docker Compose
- Nginx
- PostgreSQL
- Redis
- RabbitMQ
- MinIO
- Multiple application containers
- Kubernetes
- Multiple Kubernetes namespaces
- Multiple Kubernetes pods
- Systemd services
- Background processes

ObservePilot harus mampu mendeteksi resource-resource tersebut dan mengumpulkan telemetry yang relevan secara otomatis.

Prinsip utama:

> Install ObservePilot Agent once. Discover and monitor everything available on the server.

ObservePilot tidak boleh bergantung pada asumsi bahwa server hanya menggunakan Docker atau Kubernetes.

Agent harus mempunyai mekanisme discovery yang modular agar teknologi baru bisa ditambahkan tanpa mengubah core agent.

## 1.2. Product Components

ObservePilot terdiri dari tiga komponen utama.

| Component | Responsibility | Runtime |
|---|---|---|
| ObservePilot CLI | User interaction, agent installation, infrastructure management, query, troubleshooting | Local machine |
| ObservePilot Agent | Automatic discovery, telemetry collection, monitoring, log collection | Every monitored server |
| ObservePilot Dashboard | Infrastructure visualization, metrics, logs, alerts, inventory management | Web application |

Central platform merupakan komponen backend yang menghubungkan ketiganya.

## 1.3. Core Principles

1. Automatic resource discovery.
2. Infrastructure-wide observability.
3. Agent-based monitoring.
4. Plugin-based collectors.
5. Modular Clean Architecture.
6. OpenTelemetry-compatible telemetry pipeline.
7. Multi-server and multi-tenant support.
8. Low-overhead monitoring.
9. Secure outbound communication.
10. No dependency on a single container runtime or orchestrator.

---

# 2. System Architecture

## 2.1. High-Level Architecture

```mermaid
flowchart TB
    USER[User / DevOps Engineer]

    subgraph CLIENT["Client Layer"]
        CLI[ObservePilot CLI]
        DASH[ObservePilot Dashboard]
    end

    subgraph PLATFORM["ObservePilot Platform"]
        API[Platform API]
        AUTH[Authentication / Authorization]
        CONTROL[Agent Control Plane]
        INGEST[Telemetry Ingestion]
        QUERY[Query Service]
        ALERT[Alert Manager]
        INVENTORY[Infrastructure Inventory]
    end

    subgraph STORAGE["Observability Storage"]
        PG[(PostgreSQL)]
        REDIS[(Redis)]
        VM[(VictoriaMetrics)]
        LOKI[(Loki)]
        TEMPO[(Tempo - Optional)]
        S3[(S3 / Object Storage)]
    end

    subgraph SERVER1["Monitored Server A"]
        AGENT1[ObservePilot Agent]
        HOST1[Host Collector]
        DOCKER1[Docker Collector]
        PROC1[Process Collector]
        LOG1[Log Collector]
        SERVICE1[Service Discovery]
    end

    subgraph SERVER2["Monitored Server B"]
        AGENT2[ObservePilot Agent]
        KUBE2[Kubernetes Collector]
        HOST2[Host Collector]
        CONTAINER2[Container Collector]
        LOG2[Log Collector]
    end

    USER --> CLI
    USER --> DASH

    CLI --> API
    DASH --> API

    API --> AUTH
    API --> INVENTORY
    API --> CONTROL
    API --> QUERY

    CONTROL <--> AGENT1
    CONTROL <--> AGENT2

    AGENT1 --> HOST1
    AGENT1 --> DOCKER1
    AGENT1 --> PROC1
    AGENT1 --> LOG1
    AGENT1 --> SERVICE1

    AGENT2 --> HOST2
    AGENT2 --> KUBE2
    AGENT2 --> CONTAINER2
    AGENT2 --> LOG2

    AGENT1 --> INGEST
    AGENT2 --> INGEST

    INGEST --> VM
    INGEST --> LOKI
    INGEST --> TEMPO

    INVENTORY --> PG
    API --> REDIS
    ALERT --> VM
    ALERT --> LOKI
    S3 -.-> STORAGE
```

## 2.2. Architecture Layers

### A. Client Layer

Consists of:

- CLI
- Dashboard

Both clients communicate with the Platform API.

The CLI must not directly access the observability database.

The Dashboard must not directly access agent internal APIs.

### B. Control Plane

Responsible for managing the infrastructure and agent lifecycle.

Responsibilities:

- Agent enrollment.
- Agent authentication.
- Agent heartbeat.
- Agent status.
- Agent configuration.
- Collector configuration.
- Remote configuration delivery.
- Agent version management.
- Server inventory.
- Organization and project management.

### C. Data Plane

Responsible for collecting, processing, and storing telemetry.

Responsibilities:

- Metrics ingestion.
- Log ingestion.
- Trace ingestion.
- Telemetry enrichment.
- Batching.
- Retry.
- Buffering.
- Storage routing.

Control Plane and Data Plane must be logically separated.

### D. Storage Layer

Use specialized storage for different telemetry types.

| Data | Storage |
|---|---|
| Infrastructure inventory | PostgreSQL |
| User and organization metadata | PostgreSQL |
| Agent registration | PostgreSQL |
| Agent configuration | PostgreSQL |
| Short-lived state | Redis |
| Metrics | VictoriaMetrics |
| Logs | Grafana Loki |
| Traces | Grafana Tempo |
| Large archived data | S3-compatible storage |

Do not store raw metrics and logs in PostgreSQL.

---

# 3. Infrastructure Discovery Architecture

## 3.1. Discovery Philosophy

ObservePilot must use a capability-based discovery mechanism.

The agent must not assume that a server only has one infrastructure technology.

For example, one server may contain:

- Docker Engine
- Docker Compose
- Kubernetes worker components
- Containerd
- Nginx installed directly on the host
- PostgreSQL installed directly on the host
- Redis installed directly on the host
- Multiple systemd services

All discovered resources must be represented in a unified inventory model.

## 3.2. Discovery Modules

The agent should have independent discovery modules.

| Discovery Module | What It Discovers |
|---|---|
| Host Discovery | OS, kernel, hostname, architecture, hardware |
| CPU Discovery | CPU model, cores, topology |
| Memory Discovery | RAM and swap |
| Disk Discovery | Physical disks, partitions, mounts |
| Network Discovery | Interfaces, addresses, routes |
| Process Discovery | Running processes |
| Systemd Discovery | System services and units |
| Docker Discovery | Containers, images, networks, volumes |
| Compose Discovery | Compose projects and services |
| Kubernetes Discovery | Clusters, nodes, namespaces, workloads |
| Containerd Discovery | Containerd containers and namespaces |
| Runtime Discovery | Available container runtimes |
| Port Discovery | Listening TCP/UDP ports |
| Service Discovery | Known services and application runtimes |
| Filesystem Discovery | Filesystem and mount usage |
| Hardware Discovery | Available hardware information |

Discovery modules must be independently enabled, disabled, and configured.

## 3.3. Discovery Lifecycle

```mermaid
flowchart TD
    START[Agent Started]
    INIT[Initialize Discovery Manager]
    HOST[Host Discovery]
    RUNTIME[Runtime Discovery]
    DOCKER[Docker Discovery]
    KUBE[Kubernetes Discovery]
    PROCESS[Process Discovery]
    SERVICE[Service Discovery]
    INVENTORY[Build Resource Inventory]
    PUBLISH[Publish Inventory]
    WATCH[Start Continuous Discovery]
    CHANGE[Detect Resource Changes]
    UPDATE[Update Inventory]

    START --> INIT
    INIT --> HOST
    HOST --> RUNTIME
    RUNTIME --> DOCKER
    RUNTIME --> KUBE
    RUNTIME --> PROCESS
    PROCESS --> SERVICE
    DOCKER --> INVENTORY
    KUBE --> INVENTORY
    SERVICE --> INVENTORY
    INVENTORY --> PUBLISH
    PUBLISH --> WATCH
    WATCH --> CHANGE
    CHANGE --> UPDATE
    UPDATE --> WATCH
```

Discovery must run at startup and continuously afterward.

Use event-based discovery where available and periodic reconciliation as a fallback.

Examples:

- Docker events.
- Kubernetes Watch API.
- Systemd D-Bus notifications where available.
- Periodic process and service discovery.
- Periodic host inventory refresh.

The agent must detect newly created resources and resources that have disappeared.

---

# 4. Full Server Monitoring

## 4.1. Host Monitoring

Host monitoring is mandatory.

The agent must collect:

### CPU

- Total CPU usage.
- Per-core CPU usage.
- User time.
- System time.
- Idle time.
- I/O wait.
- Steal time where available.
- Load average.
- CPU frequency where supported.

### Memory

- Total memory.
- Used memory.
- Available memory.
- Cached memory.
- Buffers.
- Swap total.
- Swap used.
- Swap utilization.

### Disk

- Total capacity.
- Used capacity.
- Available capacity.
- Utilization percentage.
- Mount points.
- Filesystem type.
- Inode usage.
- Disk read/write bytes.
- Disk read/write operations.
- I/O latency where available.

### Network

- Interface name.
- IP addresses.
- RX bytes.
- TX bytes.
- RX packets.
- TX packets.
- RX errors.
- TX errors.
- Dropped packets.
- Connection statistics.
- TCP state statistics where supported.

### System

- Hostname.
- Operating system.
- OS version.
- Kernel version.
- Architecture.
- Uptime.
- Boot time.
- Virtualization information.
- Hardware information where available.

### Process

- PID.
- Process name.
- Executable.
- CPU utilization.
- Memory utilization.
- Open file descriptors where available.
- Process state.
- Start time.
- Parent process.

Process monitoring should support configurable filtering and top-N reporting to avoid excessive cardinality.

## 4.2. System Service Monitoring

ObservePilot must monitor services running directly on the host.

Examples:

- Nginx.
- Apache.
- PostgreSQL.
- MySQL.
- Redis.
- RabbitMQ.
- SSH.
- Cron.
- Custom systemd services.

Collect:

- Service name.
- Service state.
- Enabled/disabled.
- Active/inactive.
- Failed state.
- Restart count where available.
- Process PID.
- Resource usage.
- Start time.

Linux implementation should use systemd D-Bus or systemd interfaces where available.

Support non-systemd environments through an extensible service discovery interface.

## 4.3. Port and Network Monitoring

The agent should discover listening ports.

Collect:

- Protocol.
- Local address.
- Port.
- PID.
- Process name.
- Connection states.

Optional active probes:

- TCP connectivity.
- HTTP health checks.
- HTTPS/TLS certificate information.
- DNS resolution.
- ICMP checks where permitted.

Do not assume that an open port means the service is healthy.

Service health checks must be configurable.

---

# 5. Docker Observability

## 5.1. Docker Discovery

The agent must automatically detect Docker Engine.

Default Linux socket:

`/var/run/docker.sock`

Support configurable Docker endpoints.

Discover:

- Docker Engine version.
- Containers.
- Images.
- Networks.
- Volumes.
- Compose projects.
- Container labels.
- Container restart policies.
- Container health status.

## 5.2. Container Metrics

For every discovered container, collect:

- CPU usage.
- Memory usage.
- Memory limit.
- Memory percentage.
- Network RX/TX.
- Block I/O.
- Process count.
- Container uptime.
- Restart count.
- Container state.

Container metrics must be associated with:

- Host ID.
- Container ID.
- Container name.
- Image.
- Compose project.
- Compose service.
- Docker labels.

Do not use arbitrary labels as unlimited metric labels. High-cardinality metadata belongs in inventory or log attributes.

## 5.3. Container Logs

ObservePilot must support:

- stdout.
- stderr.
- Timestamp.
- Container ID.
- Container name.
- Image.
- Compose project.
- Log source.
- Follow mode.
- Historical log query.
- Search and filtering.

Docker log collection must support the configured logging driver where possible.

Important:

Docker Engine API log retrieval is not universally available for every logging driver.

For unsupported logging drivers, provide alternative collection strategies:

- Read local logging files when safe and supported.
- Collect from journald.
- Collect from the configured external logging destination.
- Clearly report unsupported configurations.

Never silently report successful log monitoring when the driver does not support retrieval.

## 5.4. Docker Events

Subscribe to Docker events.

Monitor:

- Container create.
- Container start.
- Container stop.
- Container die.
- Container restart.
- Container destroy.
- Image pull.
- Network create.
- Volume create.

Events should update the inventory immediately.

Periodic reconciliation must still exist in case an event is missed.

## 5.5. Docker Compose

Discover Compose projects from Docker labels.

Associate containers with:

- Project name.
- Service name.
- Working directory when available.
- Compose configuration metadata where available.

The dashboard should provide a Compose project view that groups related containers.

---

# 6. Kubernetes Observability

## 6.1. Kubernetes Detection

The agent should detect Kubernetes-related components without requiring Kubernetes to be installed.

Support:

- Kubernetes control plane.
- Kubernetes worker nodes.
- kubelet.
- Containerd.
- CRI-O where feasible.
- Kubernetes workloads.

A Kubernetes cluster is a separate logical resource from the physical or virtual host.

## 6.2. Kubernetes Deployment Architecture

Use two deployment modes.

### Node Agent

Deploy as a DaemonSet.

Responsibilities:

- Host metrics.
- Node metrics.
- Kubelet stats.
- Container metrics.
- Container logs.
- Node-level discovery.

### Cluster Collector

Deploy as a Deployment.

Responsibilities:

- Kubernetes API discovery.
- Namespace discovery.
- Pod discovery.
- Deployment discovery.
- StatefulSet discovery.
- DaemonSet discovery.
- Job discovery.
- Kubernetes events.
- Cluster metadata.
- Object status.

The cluster collector should use Kubernetes Watch APIs where appropriate.

## 6.3. Kubernetes Metrics

Collect:

### Cluster

- Kubernetes version.
- Node count.
- Ready node count.
- Namespace count.
- Pod count.
- Deployment count.

### Nodes

- CPU capacity.
- CPU allocatable.
- Memory capacity.
- Memory allocatable.
- Node conditions.
- Node readiness.
- Node pressure conditions.

### Pods

- Pod phase.
- Pod readiness.
- Restart count.
- Scheduling status.
- Container state.
- Resource requests.
- Resource limits.
- CPU usage.
- Memory usage.

### Workloads

- Desired replicas.
- Available replicas.
- Ready replicas.
- Updated replicas.
- Failed jobs.
- Deployment rollout status.

## 6.4. Kubernetes Logs

Collect logs for:

- All namespaces.
- All pods.
- All containers.
- Init containers.
- Previous container instances when supported.

Attach metadata:

- Cluster.
- Node.
- Namespace.
- Pod.
- Container.
- Container ID.
- Workload.
- Labels.

The node agent should normally collect local container log files.

Kubernetes API PodLogs can be used for targeted log retrieval and troubleshooting, but should not be the only continuous log collection mechanism.

## 6.5. Kubernetes Security

Use minimum RBAC permissions.

Separate:

- Node-level permissions.
- Cluster-level read permissions.
- Optional administrative operations.

Do not use cluster-admin for routine observability.

Host filesystem mounts must be restricted to the paths required for collection.

---

# 7. Additional Infrastructure Integrations

ObservePilot should be extensible beyond host, Docker, and Kubernetes.

The following integrations should be designed as independent modules.

| Integration | Monitoring |
|---|---|
| PostgreSQL | Connections, transactions, locks, replication, database size |
| MySQL | Connections, queries, InnoDB, replication |
| Redis | Memory, clients, commands, replication |
| RabbitMQ | Queues, consumers, connections, message rates |
| Nginx | Requests, connections, status |
| Apache | Requests and worker status |
| HAProxy | Frontend/backend health |
| MinIO | Storage, requests, bucket metrics |
| Elasticsearch | Cluster health, shards, indexing |
| Kafka | Brokers, topics, partitions, consumer lag |
| Prometheus | Scrape targets and query integration |
| Systemd | Service status |
| TLS | Certificate expiry and validity |
| HTTP | Endpoint availability and latency |
| DNS | Resolution and latency |

These integrations should use native APIs or existing exporters when possible.

ObservePilot should not implement a database query engine or message broker monitoring protocol from scratch if a reliable exporter already exists.

---

# 8. Agent Architecture

## 8.1. Agent Responsibilities

ObservePilot Agent is the most important component.

It must:

1. Discover the host.
2. Discover available runtimes.
3. Discover running services.
4. Collect host metrics.
5. Collect runtime metrics.
6. Collect logs.
7. Enrich telemetry with resource metadata.
8. Buffer telemetry locally.
9. Export telemetry.
10. Receive configuration updates.
11. Report heartbeat.
12. Report collector health.

## 8.2. Agent Internal Architecture

Use modular Clean Architecture.

```mermaid
flowchart TB
    subgraph ENTRY["Entry Points"]
        MAIN[Agent Main]
        SERVICE[System Service]
        CONFIG[Config Loader]
    end

    subgraph APPLICATION["Application Layer"]
        RUNTIME[Agent Runtime]
        DISCOVERY[Discovery Manager]
        SCHEDULER[Collection Scheduler]
        PIPELINE[Telemetry Pipeline]
        CONTROL[Control Client]
    end

    subgraph DOMAIN["Domain Layer"]
        RESOURCE[Resource Models]
        COLLECTOR[Collector Interfaces]
        EVENT[Resource Events]
        TELEMETRY[Telemetry Models]
    end

    subgraph INFRA["Infrastructure Layer"]
        HOST[Host Adapter]
        DOCKER[Docker Adapter]
        KUBE[Kubernetes Adapter]
        SYSTEMD[Systemd Adapter]
        LOG[Log Adapter]
        OTEL[OTel Pipeline]
        BUFFER[Persistent Buffer]
        EXPORTER[OTLP Exporter]
    end

    MAIN --> RUNTIME
    SERVICE --> RUNTIME
    CONFIG --> RUNTIME

    RUNTIME --> DISCOVERY
    RUNTIME --> SCHEDULER
    RUNTIME --> PIPELINE
    RUNTIME --> CONTROL

    DISCOVERY --> RESOURCE
    SCHEDULER --> COLLECTOR
    PIPELINE --> TELEMETRY

    COLLECTOR --> HOST
    COLLECTOR --> DOCKER
    COLLECTOR --> KUBE
    COLLECTOR --> SYSTEMD
    COLLECTOR --> LOG

    HOST --> PIPELINE
    DOCKER --> PIPELINE
    KUBE --> PIPELINE
    SYSTEMD --> PIPELINE
    LOG --> PIPELINE

    PIPELINE --> OTEL
    OTEL --> BUFFER
    BUFFER --> EXPORTER
```

## 8.3. Agent Folder Structure

```text
internal/agent/
├── domain/
│   ├── resource/
│   │   ├── resource.go
│   │   ├── host.go
│   │   ├── container.go
│   │   ├── kubernetes.go
│   │   └── service.go
│   │
│   ├── collector/
│   │   └── collector.go
│   │
│   ├── telemetry/
│   │   ├── metric.go
│   │   ├── log.go
│   │   └── trace.go
│   │
│   └── event/
│       └── resource_event.go
│
├── application/
│   ├── runtime/
│   ├── discovery/
│   ├── collection/
│   ├── pipeline/
│   ├── configuration/
│   ├── heartbeat/
│   └── control/
│
├── infrastructure/
│   ├── collector/
│   │   ├── host/
│   │   ├── docker/
│   │   ├── kubernetes/
│   │   ├── containerd/
│   │   ├── process/
│   │   ├── systemd/
│   │   ├── network/
│   │   ├── disk/
│   │   └── database/
│   │
│   ├── discovery/
│   │   ├── host/
│   │   ├── docker/
│   │   ├── kubernetes/
│   │   ├── runtime/
│   │   ├── process/
│   │   └── service/
│   │
│   ├── logging/
│   ├── otel/
│   ├── buffer/
│   ├── exporter/
│   └── system/
│
└── interfaces/
    ├── service/
    └── health/
```

Domain must not import Docker SDK, Kubernetes client-go, PostgreSQL, or OpenTelemetry implementation packages.

Application defines use cases and ports.

Infrastructure implements those ports.

---

# 9. Agent Collector Interface

All collectors must implement a common interface.

Example:

```go
package collector

import (
    "context"
)

type Collector interface {
    Name() string

    Start(ctx context.Context) error

    Stop(ctx context.Context) error

    Health(ctx context.Context) error
}
```

For resource discovery:

```go
type Discovery interface {
    Name() string

    Discover(ctx context.Context) ([]Resource, error)
}
```

For metric collection:

```go
type MetricCollector interface {
    Name() string

    Collect(ctx context.Context) error
}
```

For log collection:

```go
type LogCollector interface {
    Name() string

    Start(ctx context.Context) error

    Stop(ctx context.Context) error
}
```

Collectors must have independent lifecycle management.

One collector failure must not stop other collectors.

For example, if Docker is unavailable, host monitoring must continue.

---

# 10. Agent Telemetry Pipeline

The recommended pipeline:

```mermaid
flowchart LR
    SOURCE[Collectors]
    ENRICH[Resource Enrichment]
    PROCESS[Processors]
    BATCH[Batching]
    BUFFER[Persistent Queue]
    EXPORT[OTLP Exporter]
    INGEST[Central Ingestion]

    SOURCE --> ENRICH
    ENRICH --> PROCESS
    PROCESS --> BATCH
    BATCH --> BUFFER
    BUFFER --> EXPORT
    EXPORT --> INGEST
```

Responsibilities:

### Resource Enrichment

Attach:

- Organization ID.
- Project ID.
- Agent ID.
- Host ID.
- Hostname.
- Environment.
- Region.
- Resource type.
- Container metadata.
- Kubernetes metadata.

### Processing

Support:

- Filtering.
- Attribute normalization.
- Metric aggregation.
- Redaction.
- Resource transformation.
- Sampling where appropriate.

### Buffering

Use persistent local storage.

Requirements:

- Configurable maximum size.
- Configurable retention.
- Retry with exponential backoff.
- Bounded disk usage.
- Queue metrics.
- Backpressure handling.
- Clear behavior when disk capacity is exhausted.

Use a durable queue implementation or the OpenTelemetry Collector persistent queue.

Do not use an unbounded in-memory channel as the only telemetry buffer.

---

# 11. Agent Communication Protocol

## 11.1. Communication Model

Use outbound-only connections.

The monitored server does not need public inbound ports.

Agent communicates with:

- Enrollment API.
- Heartbeat API.
- Configuration API or control stream.
- OTLP ingestion endpoint.

Preferred protocol:

| Communication | Protocol |
|---|---|
| CLI to Platform | HTTPS REST |
| Dashboard to Platform | HTTPS REST |
| Agent enrollment | HTTPS REST |
| Agent heartbeat | HTTPS REST or gRPC |
| Agent control | gRPC streaming |
| Telemetry | OTLP gRPC / OTLP HTTP |
| Authentication | TLS + agent credentials |

## 11.2. Enrollment Flow

```mermaid
sequenceDiagram
    participant CLI
    participant API
    participant DB
    participant Agent

    CLI->>API: Create enrollment token
    API->>DB: Store hashed token and expiry
    API-->>CLI: Enrollment token

    CLI->>Agent: Install and configure
    Agent->>API: Enrollment request
    API->>DB: Validate enrollment token
    API->>DB: Register agent
    API-->>Agent: Agent identity and credential

    Agent->>API: Heartbeat
    Agent->>API: Request configuration
    API-->>Agent: Collector configuration

    Agent->>API: Telemetry
```

Enrollment tokens must:

- Have short expiration.
- Be single-use.
- Be stored hashed.
- Be scoped to a specific organization/project.
- Be revocable.

Agent credentials must be rotatable.

Use a dedicated agent identity rather than reusing the human user's Keycloak access token.

---

# 12. ObservePilot CLI Architecture

## 12.1. CLI Responsibilities

CLI is the primary terminal interface.

It should support:

- Authentication.
- Agent installation.
- Agent enrollment.
- Server management.
- Infrastructure inventory.
- Metrics query.
- Log query.
- Docker inspection.
- Kubernetes inspection.
- Alert management.
- Agent diagnostics.

## 12.2. CLI Command Structure

```text
observe
│
├── login
├── logout
├── whoami
│
├── server
│   ├── list
│   ├── get
│   ├── register
│   ├── metrics
│   ├── processes
│   ├── services
│   ├── disks
│   ├── network
│   └── ports
│
├── agent
│   ├── install
│   ├── register
│   ├── status
│   ├── logs
│   ├── restart
│   ├── upgrade
│   ├── config
│   └── uninstall
│
├── docker
│   ├── ps
│   ├── inspect
│   ├── stats
│   ├── logs
│   ├── images
│   ├── volumes
│   └── networks
│
├── kubernetes
│   ├── clusters
│   ├── nodes
│   ├── namespaces
│   ├── pods
│   ├── deployments
│   ├── events
│   └── logs
│
├── metrics
│   ├── query
│   └── top
│
├── logs
│   ├── query
│   └── follow
│
├── alerts
│   ├── list
│   ├── get
│   └── silence
│
└── diagnose
    ├── server
    ├── agent
    └── connectivity
```

## 12.3. CLI Folder Structure

```text
internal/cli/
├── command/
│   ├── root.go
│   ├── login.go
│   ├── logout.go
│   ├── server.go
│   ├── agent.go
│   ├── docker.go
│   ├── kubernetes.go
│   ├── metrics.go
│   ├── logs.go
│   ├── alerts.go
│   └── diagnose.go
│
├── application/
│   ├── auth/
│   ├── server/
│   ├── agent/
│   ├── metrics/
│   └── logs/
│
├── infrastructure/
│   ├── api/
│   ├── auth/
│   ├── credential/
│   └── config/
│
└── presentation/
    ├── table/
    ├── json/
    ├── yaml/
    └── terminal/
```

CLI should support:

```bash
observe server list --output json

observe server metrics server-01 \
  --period 1h

observe docker stats server-01

observe logs query \
  --server server-01 \
  --source docker \
  --since 30m

observe logs follow \
  --server server-01 \
  --container nginx
```

Output formats:

- Table.
- JSON.
- YAML.
- Plain text.

Use Cobra for command management and Viper for configuration.

---

# 13. ObservePilot Dashboard Architecture

## 13.1. Dashboard Technology

Recommended stack:

| Layer | Technology |
|---|---|
| Frontend | Next.js |
| Language | TypeScript |
| UI | Tailwind CSS |
| Component Library | shadcn/ui |
| Data Fetching | TanStack Query |
| Charts | Apache ECharts |
| Tables | TanStack Table |
| Authentication | Keycloak OIDC |
| API | ObservePilot Platform API |
| Realtime | WebSocket or Server-Sent Events |

The dashboard must communicate through the Platform API.

Do not expose VictoriaMetrics or Loki directly to the browser.

## 13.2. Dashboard Pages

### Overview

Global infrastructure summary:

- Total servers.
- Online servers.
- Offline servers.
- CPU utilization.
- Memory utilization.
- Disk utilization.
- Container count.
- Kubernetes cluster count.
- Active alerts.
- Recent incidents.

### Infrastructure

Display all monitored servers.

Each server detail page must contain:

- Server information.
- Host metrics.
- CPU.
- Memory.
- Disk.
- Network.
- Processes.
- System services.
- Listening ports.
- Installed runtime information.
- Docker resources.
- Kubernetes resources.
- Logs.
- Alerts.
- Agent status.

### Docker

Display:

- Docker hosts.
- Containers.
- Container states.
- Container metrics.
- Container logs.
- Images.
- Volumes.
- Networks.
- Compose projects.

### Kubernetes

Display:

- Clusters.
- Nodes.
- Namespaces.
- Pods.
- Deployments.
- StatefulSets.
- DaemonSets.
- Jobs.
- Events.
- Container logs.
- Resource usage.

### Logs Explorer

Support:

- Search.
- Full-text filtering.
- Time range.
- Server filter.
- Container filter.
- Kubernetes namespace filter.
- Pod filter.
- Severity filter.
- Live tail.

### Metrics Explorer

Support:

- Time-series chart.
- Metric selection.
- Label filters.
- Time range.
- Aggregation.
- Comparison.
- Query history.

### Alerts

Support:

- Alert rules.
- Alert state.
- Severity.
- Notifications.
- Silence.
- Incident history.

### Agent Management

Support:

- Agent inventory.
- Version.
- Health.
- Last heartbeat.
- Configuration.
- Collector status.
- Upgrade status.
- Installation instructions.

## 13.3. Dashboard Folder Structure

```text
dashboard/
├── src/
│   ├── app/
│   │   ├── (auth)/
│   │   ├── (dashboard)/
│   │   │   ├── overview/
│   │   │   ├── infrastructure/
│   │   │   ├── docker/
│   │   │   ├── kubernetes/
│   │   │   ├── metrics/
│   │   │   ├── logs/
│   │   │   ├── alerts/
│   │   │   └── agents/
│   │   └── api/
│   │
│   ├── components/
│   │   ├── charts/
│   │   ├── tables/
│   │   ├── layouts/
│   │   ├── filters/
│   │   └── infrastructure/
│   │
│   ├── features/
│   │   ├── overview/
│   │   ├── infrastructure/
│   │   ├── docker/
│   │   ├── kubernetes/
│   │   ├── metrics/
│   │   ├── logs/
│   │   ├── alerts/
│   │   └── agents/
│   │
│   ├── lib/
│   │   ├── api/
│   │   ├── auth/
│   │   └── utils/
│   │
│   ├── hooks/
│   ├── types/
│   └── styles/
│
└── package.json
```

Use feature-based organization. Do not put all business logic inside React components.

---

# 14. Platform API Architecture

## 14.1. Recommended Stack

- Go.
- Echo.
- PostgreSQL.
- Redis.
- Keycloak.
- OpenTelemetry SDK.
- OTLP.
- VictoriaMetrics.
- Loki.

## 14.2. API Responsibilities

Platform API is responsible for:

- Authentication integration.
- Organization management.
- Project management.
- Server inventory.
- Agent enrollment.
- Agent authentication.
- Agent configuration.
- Telemetry query orchestration.
- Alert management.
- User permissions.
- Audit logging.

## 14.3. Backend Folder Structure

```text
internal/platform/
├── domain/
│   ├── organization/
│   ├── project/
│   ├── server/
│   ├── agent/
│   ├── resource/
│   ├── alert/
│   └── user/
│
├── application/
│   ├── organization/
│   ├── project/
│   ├── server/
│   ├── agent/
│   ├── inventory/
│   ├── telemetry/
│   ├── alert/
│   └── audit/
│
├── infrastructure/
│   ├── persistence/
│   │   └── postgres/
│   ├── cache/
│   │   └── redis/
│   ├── auth/
│   │   └── keycloak/
│   ├── telemetry/
│   │   ├── victoriametrics/
│   │   ├── loki/
│   │   └── tempo/
│   ├── messaging/
│   └── configuration/
│
└── delivery/
    ├── http/
    │   ├── handler/
    │   ├── middleware/
    │   ├── request/
    │   └── response/
    │
    ├── grpc/
    └── websocket/
```

Domain must not depend on Echo, PostgreSQL, Redis, or external telemetry databases.

Application layer defines use cases and repository interfaces.

Infrastructure implements interfaces.

Delivery layer handles transport and request/response mapping.

---

# 15. Go Technology Stack

## 15.1. Core Libraries

| Purpose | Package |
|---|---|
| CLI | github.com/spf13/cobra |
| Configuration | github.com/spf13/viper |
| Host metrics | github.com/shirou/gopsutil/v4 |
| Docker | github.com/docker/docker/client |
| Kubernetes | k8s.io/client-go |
| Kubernetes API types | k8s.io/api |
| OpenTelemetry | go.opentelemetry.io/otel |
| OTLP | go.opentelemetry.io/proto/otlp |
| Prometheus instrumentation | github.com/prometheus/client_golang |
| HTTP API | github.com/labstack/echo/v4 |
| PostgreSQL | github.com/jackc/pgx/v5 |
| Database utilities | github.com/jmoiron/sqlx |
| Redis | github.com/redis/go-redis/v9 |
| Logging | go.uber.org/zap |
| OAuth | golang.org/x/oauth2 |
| OIDC | github.com/coreos/go-oidc/v3 |
| Secure credential storage | github.com/zalando/go-keyring |
| Scheduling | github.com/robfig/cron/v3 |
| YAML | gopkg.in/yaml.v3 |

## 15.2. Observability Infrastructure

| Purpose | Technology |
|---|---|
| Telemetry collection pipeline | OpenTelemetry Collector |
| Host metrics reference | Prometheus Node Exporter |
| Container metrics reference | cAdvisor |
| Kubernetes object metrics | kube-state-metrics |
| Metrics storage | VictoriaMetrics |
| Log storage | Grafana Loki |
| Trace storage | Grafana Tempo |
| Visualization | Grafana |
| Object storage | S3 / MinIO |

Use OpenTelemetry Collector Contrib or a custom distribution built with OCB.

Avoid implementing OTLP receivers, batching, retry, and exporters from scratch.

---

# 16. Monorepo Structure

Recommended repository:

```text
observapilot/
│
├── cmd/
│   ├── api/
│   │   └── main.go
│   ├── agent/
│   │   └── main.go
│   └── observe/
│       └── main.go
│
├── internal/
│   ├── agent/
│   ├── platform/
│   ├── cli/
│   └── shared/
│
├── dashboard/
│
├── api/
│   ├── proto/
│   └── openapi/
│
├── deployments/
│   ├── docker/
│   ├── kubernetes/
│   ├── observability/
│   └── systemd/
│
├── packaging/
│   ├── linux/
│   ├── darwin/
│   └── windows/
│
├── configs/
│   ├── agent/
│   └── platform/
│
├── docs/
│   ├── architecture/
│   ├── development/
│   ├── api/
│   ├── agent/
│   └── deployment/
│
├── scripts/
│
├── .github/
│   └── workflows/
│
├── Makefile
├── go.mod
├── go.sum
├── .goreleaser.yaml
└── README.md
```

The three Go binaries must have independent entry points and deployment lifecycles.

- `cmd/api`: Platform API.
- `cmd/agent`: Server Agent.
- `cmd/observe`: CLI.

The dashboard has its own frontend runtime.

---

# 17. Agent Installation and Distribution

## 17.1. Linux

The agent should run as a systemd service.

Example:

```bash
curl -fsSL https://observe.example.com/install-agent.sh | sh
```

Installation should:

1. Detect OS and architecture.
2. Download the correct release.
3. Verify checksum and signature.
4. Install binary.
5. Create a dedicated service user.
6. Create configuration directory.
7. Configure systemd.
8. Start the agent.
9. Display enrollment instructions.

Example service:

```ini
[Unit]
Description=ObservePilot Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=observepilot
ExecStart=/usr/local/bin/observe-agent \
  --config /etc/observepilot/agent.yaml

Restart=always
RestartSec=5

NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

Additional permissions or filesystem access must be explicitly configured for host, Docker, and log collection.

## 17.2. Windows

Support Windows Service installation.

## 17.3. macOS

Support launchd service installation.

## 17.4. Kubernetes

Provide Helm chart or Kubernetes manifests.

Install:

- ObservePilot Node Agent as DaemonSet.
- ObservePilot Cluster Collector as Deployment.
- RBAC resources.
- ServiceAccount.
- ConfigMap.
- Secrets.
- Network policies where appropriate.

---

# 18. Security Architecture

Security must be part of the initial implementation.

## 18.1. Authentication

Use Keycloak for human user authentication.

CLI:

- Authorization Code Flow.
- PKCE.
- System browser.
- Secure OS credential storage.

Dashboard:

- OIDC.
- Secure session handling.

Agent:

- Dedicated machine identity.
- Short-lived enrollment token.
- Rotatable agent credentials.
- TLS communication.

## 18.2. Agent Permissions

The agent needs different permissions depending on its enabled collectors.

Examples:

| Capability | Permission |
|---|---|
| Host metrics | OS-specific read access |
| Docker discovery | Docker Engine API access |
| Container logs | Docker log access or log filesystem access |
| Kubernetes discovery | Kubernetes read-only RBAC |
| Kubernetes logs | Node log access or PodLogs permission |
| Systemd monitoring | Appropriate D-Bus permissions |
| Network inspection | OS-specific permissions |

Avoid running the agent as root by default.

Some collectors may require elevated permissions. Provide explicit capability profiles and document their security implications.

## 18.3. Tenant Isolation

All inventory and telemetry must be scoped by organization and project.

Never trust organization IDs sent by the agent without validating them against the registered agent identity.

Apply authorization at the Platform API query layer.

---

# 19. Resource and Telemetry Data Model

## 19.1. Resource Hierarchy

Use a unified resource model.

```text
Organization
└── Project
    └── Infrastructure
        ├── Server
        │   ├── Host
        │   ├── Process
        │   ├── System Service
        │   ├── Network Interface
        │   ├── Disk
        │   ├── Docker Engine
        │   │   ├── Container
        │   │   ├── Image
        │   │   ├── Network
        │   │   └── Volume
        │   │
        │   └── Kubernetes Node
        │
        └── Kubernetes Cluster
            ├── Namespace
            ├── Node
            ├── Deployment
            ├── StatefulSet
            ├── DaemonSet
            ├── Pod
            └── Container
```

A server can contain Docker, Kubernetes node components, or other runtimes simultaneously.

Do not force all resources into a single mutually exclusive server type.

## 19.2. Resource Identity

Every resource should have:

- Stable internal resource ID.
- Organization ID.
- Project ID.
- Host ID where applicable.
- Resource type.
- Native resource identifier.
- Display name.
- Metadata.
- First seen timestamp.
- Last seen timestamp.
- Current lifecycle state.

Resource IDs should be stable across agent restarts.

Do not rely only on container names or pod names as unique identities.

## 19.3. Telemetry Resource Attributes

Use consistent resource attributes:

```text
service.name
service.namespace
deployment.environment
host.id
host.name
host.arch
os.type
os.version
observepilot.organization.id
observepilot.project.id
observepilot.agent.id
observepilot.resource.id
container.id
container.name
container.image.name
k8s.cluster.name
k8s.namespace.name
k8s.pod.name
k8s.container.name
```

Use OpenTelemetry semantic conventions wherever applicable.

Do not put high-cardinality identifiers into metric labels indiscriminately.

---

# 20. Reliability and Performance

The agent must be resilient.

Requirements:

- Independent collector lifecycle.
- Collector-level health reporting.
- Context cancellation.
- Graceful shutdown.
- Configurable collection intervals.
- Bounded worker pools.
- Persistent telemetry queue.
- Exponential retry.
- Network timeout.
- Backpressure.
- Memory limits.
- Disk limits.
- Config reload.
- Version compatibility.
- Agent self-monitoring.

A Docker collector failure must not stop host metrics.

A Kubernetes API outage must not stop local host metrics.

A platform outage must not stop local collection.

The agent must recover automatically after connectivity returns.

## 20.1. Collection Intervals

Initial defaults:

| Collector | Default Interval |
|---|---:|
| Host metrics | 15 seconds |
| Disk metrics | 30 seconds |
| Process discovery | 30 seconds |
| Docker discovery | 30 seconds |
| Docker metrics | 15 seconds |
| Kubernetes metrics | 15 seconds |
| Kubernetes inventory reconciliation | 60 seconds |
| System service discovery | 60 seconds |
| Heartbeat | 30 seconds |

Intervals must be configurable.

Event-driven discovery should supplement polling.

## 20.2. Self-Monitoring

The agent must expose its own telemetry:

- Agent CPU usage.
- Agent memory usage.
- Goroutine count.
- Collector health.
- Last successful collection.
- Last successful export.
- Queue size.
- Dropped telemetry.
- Export retry count.
- Last heartbeat.

---

# 21. Development Roadmap

Development must happen incrementally.

Do not implement every integration in the first iteration.

## Phase 1 — Project Foundation

Deliverables:

- Monorepo.
- Clean Architecture boundaries.
- Agent binary.
- CLI binary.
- Platform API binary.
- Dashboard foundation.
- Configuration management.
- Structured logging.
- CI.
- Release pipeline.

Acceptance criteria:

- All binaries build independently.
- Unit tests pass.
- Basic health endpoints work.
- CLI can communicate with Platform API.

## Phase 2 — Agent Core

Deliverables:

- Agent lifecycle manager.
- Collector registry.
- Discovery manager.
- Scheduler.
- Telemetry pipeline.
- Persistent queue.
- OTLP exporter.
- Agent self-monitoring.

Acceptance criteria:

- Collectors can start and stop independently.
- Collector errors do not terminate the agent.
- Telemetry survives temporary network failure within configured buffer limits.

## Phase 3 — Host Observability

Deliverables:

- CPU.
- Memory.
- Disk.
- Network.
- Process.
- System information.
- System services.
- Port discovery.

Acceptance criteria:

- Agent detects host automatically.
- Metrics appear in central storage.
- Dashboard displays host metrics.
- CLI can query host metrics.

## Phase 4 — Agent Management

Deliverables:

- Enrollment.
- Agent identity.
- Heartbeat.
- Agent inventory.
- Remote configuration.
- Agent version reporting.

Acceptance criteria:

- User can register a server.
- Agent appears online.
- Agent reports its collectors and health.
- Platform detects stale heartbeat.

## Phase 5 — Docker Observability

Deliverables:

- Docker auto-discovery.
- Container inventory.
- Container metrics.
- Container events.
- Container logs.
- Compose project discovery.

Acceptance criteria:

- Newly created containers appear automatically.
- Stopped and removed containers update inventory.
- Metrics and logs are associated with the correct container.
- Host monitoring continues when Docker is unavailable.

## Phase 6 — Kubernetes Observability

Deliverables:

- Kubernetes detection.
- Node Agent DaemonSet.
- Cluster Collector Deployment.
- Kubernetes API discovery.
- Node metrics.
- Pod metrics.
- Workload inventory.
- Kubernetes logs.
- Events.

Acceptance criteria:

- All authorized nodes are monitored.
- New pods are discovered.
- Pod logs include Kubernetes metadata.
- Cluster API failures do not terminate node monitoring.

## Phase 7 — Dashboard

Deliverables:

- Infrastructure overview.
- Server detail.
- Docker dashboard.
- Kubernetes dashboard.
- Metrics explorer.
- Logs explorer.
- Agent management.
- Alerts.

## Phase 8 — Advanced Integrations

Deliverables:

- PostgreSQL.
- Redis.
- RabbitMQ.
- Nginx.
- MySQL.
- MinIO.
- TLS monitoring.
- HTTP probes.
- DNS monitoring.
- Custom integration SDK.

## Phase 9 — Production Hardening

Deliverables:

- Multi-tenant RBAC.
- Agent credential rotation.
- Signed releases.
- Agent auto-upgrade.
- Retention policies.
- Quotas.
- Audit logs.
- Alert routing.
- High availability.
- Backup and restore.

---

# 22. MVP Definition

The first production MVP must focus on one Linux server and all major resources that can be observed on it.

MVP capabilities:

- [ ] Agent installation.
- [ ] Agent enrollment.
- [ ] Agent heartbeat.
- [ ] Host CPU monitoring.
- [ ] Host memory monitoring.
- [ ] Disk monitoring.
- [ ] Network monitoring.
- [ ] Process discovery.
- [ ] Systemd service discovery.
- [ ] Listening port discovery.
- [ ] Docker detection.
- [ ] Docker container discovery.
- [ ] Docker container metrics.
- [ ] Docker container logs.
- [ ] Compose project discovery.
- [ ] OTLP ingestion.
- [ ] Metrics storage.
- [ ] Log storage.
- [ ] Server inventory.
- [ ] Server dashboard.
- [ ] Docker dashboard.
- [ ] Metrics query from CLI.
- [ ] Logs query from CLI.

Kubernetes can be implemented in the next phase, but its interfaces and resource model must already be designed in the initial architecture.

---

# 23. Important Engineering Constraints

These constraints are mandatory.

1. Do not build a custom time-series database.
2. Do not build a custom log storage engine.
3. Do not couple the agent to Docker only.
4. Do not assume Kubernetes is always installed.
5. Do not make host monitoring dependent on Docker or Kubernetes.
6. Do not use PostgreSQL to store raw metrics and logs.
7. Do not expose Docker socket over the network.
8. Do not use cluster-admin for ordinary monitoring.
9. Do not create unbounded telemetry queues.
10. Do not use one global collector implementation for every resource.
11. Do not mix domain logic with SDK-specific implementation.
12. Do not make the Dashboard communicate directly with storage.
13. Do not require inbound public ports on monitored servers.
14. Do not silently ignore unsupported log drivers or unavailable permissions.
15. Do not implement remote destructive operations as part of the initial monitoring agent.

## Definition of Full Monitoring

"Full monitoring" means ObservePilot automatically discovers and monitors all supported and accessible infrastructure resources on a server.

It does not mean every application or protocol can be understood without an integration.

Some services require native exporters, APIs, credentials, or custom instrumentation. ObservePilot must report capability coverage and collection errors transparently.

---

# 24. Final Architectural Decision

The recommended architecture is:

| Component | Decision |
|---|---|
| Agent | Go |
| CLI | Go + Cobra |
| Platform API | Go + Echo |
| Dashboard | Next.js + TypeScript |
| Agent architecture | Modular Clean Architecture |
| Agent lifecycle | Independent collectors |
| Discovery | Automatic + event-driven + reconciliation |
| Telemetry protocol | OpenTelemetry OTLP |
| Telemetry gateway | OpenTelemetry Collector |
| Metrics storage | VictoriaMetrics |
| Log storage | Loki |
| Trace storage | Tempo |
| Metadata storage | PostgreSQL |
| Cache | Redis |
| Authentication | Keycloak |
| Container integration | Docker Engine API |
| Kubernetes integration | client-go + kubelet |
| Agent installation | systemd / launchd / Windows Service |
| Kubernetes deployment | DaemonSet + Deployment |
| Distribution | GoReleaser |

## Product Vision

ObservePilot should become a unified infrastructure observability platform where a user can install one agent on a server and automatically see:

- What hardware and operating system the server has.
- What processes and services are running.
- What ports are listening.
- What Docker containers are running.
- What Compose projects exist.
- What Kubernetes clusters, nodes, namespaces, and pods exist.
- How much resource each component consumes.
- What logs each component generates.
- Which services are unhealthy.
- Which resources are approaching capacity.
- Which infrastructure components have stopped reporting.

The core product differentiator should be automatic discovery, unified resource inventory, and a consistent monitoring experience across different infrastructure technologies.

**Build the agent as an extensible observability runtime, the CLI as the operator interface, and the dashboard as the centralized infrastructure visibility layer.**