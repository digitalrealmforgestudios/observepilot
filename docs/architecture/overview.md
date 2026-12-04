# Architecture

This document describes how the implementation maps to the technical
specification in `AGENTS.md`.

## Components and data flow

```mermaid
flowchart LR
  subgraph Server["Monitored server (outbound only)"]
    A[observe-agent]
  end
  subgraph Platform
    CP[Control plane<br/>REST :8080 + gRPC :9090]
    DP[Data plane<br/>OTLP ingest :4319]
    COL[OpenTelemetry Collector]
  end
  A -- enroll / heartbeat / config / inventory --> CP
  A <-- gRPC control stream --> CP
  A -- OTLP/HTTP protobuf --> DP
  DP -- X-Scope-OrgID --> COL
  COL --> VM[(VictoriaMetrics)]
  COL --> LOKI[(Loki, tenant=org)]
  COL --> TEMPO[(Tempo)]
  CP --> PG[(PostgreSQL)]
  CP --> R[(Redis)]
  CLI[observe CLI] --> CP
  UI[Dashboard] -- /api/v1 proxy --> CP
  CP -- PromQL + extra_label --> VM
  CP -- LogQL + X-Scope-OrgID --> LOKI
```

* **Control plane and data plane are separate listeners** in the same binary
  (`internal/platform/delivery/http/router.go`): the control plane serves the
  CLI, dashboard and agent management; the data plane only accepts OTLP from
  authenticated agents. They can be scaled / exposed independently.
* **The CLI and dashboard never access storage**: all queries go through the
  Platform API. The dashboard proxies `/api/v1/*` from its own origin
  (`dashboard/src/app/api/v1/[...path]/route.ts`).

## Clean Architecture

Each Go component follows `domain → application (use cases + ports) →
infrastructure (adapters) → delivery/interfaces`.

* `internal/agent/domain` and `internal/platform/domain` import no SDKs
  (Docker, client-go, OpenTelemetry, pgx, Echo, Redis). This is enforced by
  `internal/agent/architecture_test.go` and `internal/platform/architecture_test.go`.
* Application layers define ports (`internal/agent/application/pipeline/ports.go`,
  `internal/agent/application/control/ports.go`, `internal/platform/application/port/ports.go`).
* Composition roots: `internal/agent/bootstrap`, `internal/platform/bootstrap`.

## Agent

| Concern | Package |
|---|---|
| Unified resource model, stable IDs | `agent/domain/resource` |
| Collector / Discovery interfaces | `agent/domain/collector` |
| Lifecycle manager | `agent/application/runtime` |
| Discovery manager (startup, reconciliation, event-driven, ordering) | `agent/application/discovery` |
| Scheduler (isolated goroutines, panic recovery) and supervisor (health + restart with backoff) | `agent/application/collection` |
| Pipeline: enrichment → processors (normalize, filter, redaction, cardinality guard) → batching → persistent queue → exporter | `agent/application/pipeline` |
| Enrollment, identity, credential rotation, remote config, inventory publishing | `agent/application/control` |
| Persistent bounded queue (bbolt; max bytes, max age, drop_oldest / drop_newest) | `agent/infrastructure/buffer` |
| OTLP encoding / OTLP-HTTP exporter | `agent/infrastructure/otel`, `agent/infrastructure/exporter` |
| Discovery modules | `agent/infrastructure/discovery/{host,filesystem,network,process,service,port,runtime,docker,containerd,kubernetes}` |
| Collectors | `agent/infrastructure/collector/{host,disk,network,process,systemd,docker,kubernetes,integration}` |
| Logs (Docker API, file tailer incl. CRI pod logs, journald) | `agent/infrastructure/logging` |

Failure isolation: every collector runs in its own goroutine with a timeout and
panic recovery; technologies that are absent return `ErrUnavailable` and are
reported as capabilities instead of failures. The platform being unreachable
never stops collection — telemetry waits in the persistent queue and is
delivered after reconnection with exponential backoff and jitter.

## Platform

* **Enrollment**: single-use, short-lived, SHA-256-hashed, project-scoped,
  revocable tokens; atomic consumption (`UPDATE … WHERE used_at IS NULL`).
* **Agent identity**: dedicated credential (never a user token), hashed,
  90-day lifetime, rotation with a grace period for the previous credential.
* **Tenant isolation**: the ingest gateway rewrites
  `observepilot.organization.id / project.id / agent.id / server.id` on every
  OTLP resource from the authenticated identity (spoofed values are dropped).
  Metric queries are constrained with VictoriaMetrics `extra_label`; logs use
  Loki multi-tenancy (`X-Scope-OrgID` = organization) plus a project label
  injected into the LogQL stream selector. RBAC (`viewer < member < admin <
  owner`) is enforced in every use case.
* **Alerting**: threshold rules (MetricsQL), pending → firing → resolved state
  machine, silences, severity / label routing to webhook or Slack channels,
  incident history. Stale agents raise an `AgentOffline` incident.
* **High availability**: the API is stateless; with Redis configured, presence,
  rate limits, the control bus and leader locks for background jobs (alert
  evaluation, stale detection, retention) are shared across replicas.

## Agent control stream

`api/proto/observepilot/agent/v1/control.proto` defines the bidirectional
`AgentControl.Connect` stream. Because a protoc toolchain was not available in
the build environment, `internal/shared/controlrpc` implements the service with
a hand-written `grpc.ServiceDesc` and a registered JSON codec (gRPC content
subtype `json`). The wire semantics match the proto definition; `make proto`
can generate protobuf stubs later without changing the agent or server logic.
Agents fall back to polling `/api/v1/agent/config` every 5 minutes and on every
heartbeat response, so the stream is an optimisation, not a dependency.

## Telemetry naming

Agent metrics follow OpenTelemetry semantic conventions (`system.cpu.utilization`,
`container.memory.usage`, `k8s.pod.phase`, …). The collector's
`prometheusremotewrite` exporter converts names and resource attributes to
Prometheus form without unit suffixes (`system_cpu_busy{host_id="…"}`), which is
what the platform's predefined queries use.
