# APM and distributed tracing

ObservePilot APM turns OpenTelemetry traces from your applications into:

| Feature | Where | Source |
|---|---|---|
| **Services**: P50 / P90 / P99 latency, error rate, operations per second, Apdex | APM → Services | span metrics (VictoriaMetrics) |
| **Service detail**: latency / throughput / error / Apdex charts, key operations, database calls, external calls, exceptions | APM → Services → *service* | span metrics |
| **Operations** (endpoints) with their own charts and traces | service → Operations | span metrics + Tempo |
| **Dependencies**: databases, external HTTP/gRPC services, messaging destinations | service → Dependencies | span metrics |
| **Traces explorer**: filters (service, operation, status, kind, duration, HTTP method / status / route, environment, any span or resource attribute), raw **TraceQL**, duration scatter plot, trace and span list views | APM → Traces | Tempo |
| **Trace detail**: **flamegraph**, waterfall, critical path, span search, trace statistics (self time per service / operation), span attributes, resource, events, exception stack traces, links | APM → Traces → *trace* | Tempo |
| **Logs ↔ traces**: logs emitted during a trace / span | trace detail | Loki (`trace_id` / `span_id`) |
| **Service map**: services, databases and external systems; edge colour = error rate, width = call rate | APM → Service Map | service-graph metrics |
| **Exceptions** grouped by service, type and operation, with example traces | APM → Exceptions | span metrics (`exception` events) + Tempo |
| **Setup**: endpoints, ingestion keys, copy-paste snippets per language | APM → Setup | — |

Nothing in your applications is ObservePilot specific: any OpenTelemetry SDK,
auto-instrumentation agent or OpenTelemetry Collector works.

## Architecture

```mermaid
flowchart LR
    APP1[App on a monitored server] -- OTLP gRPC :4317 / HTTP :4318 --> AGENT[ObservePilot agent<br/>local OTLP receiver<br/>disk queue]
    APP2[App without agent<br/>serverless / PaaS] -- OTLP + ingestion key --> INGEST
    AGENT -- OTLP/HTTP + agent credential --> INGEST[Platform API data plane<br/>:4319 HTTP · :4317 gRPC<br/>tenant enforcement · quotas]
    INGEST --> COL[OpenTelemetry Collector]
    COL -- traces --> TEMPO[(Tempo<br/>tenant = organization)]
    COL -- spanmetrics + servicegraph connectors --> VM[(VictoriaMetrics)]
    COL -- logs --> LOKI[(Loki)]
    API[Platform API control plane] --> TEMPO
    API --> VM
    API --> LOKI
    DASH[Dashboard / CLI] --> API
```

- **Tenant isolation**: the ingest gateway always overwrites
  `observepilot.organization.id` / `observepilot.project.id` from the agent
  identity or the ingestion key; applications cannot choose their tenant.
  Organizations are Tempo and Loki tenants (`X-Scope-OrgID`); metrics are
  filtered server-side with VictoriaMetrics `extra_label`. TraceQL written by
  users is restricted to the selected project by the API.
- **RED metrics** are produced by the collector's `spanmetrics` connector
  from *every* span (no sampling bias in the charts), with a bounded set of
  dimensions to keep cardinality low.
- **Service map** comes from the `servicegraph` connector, which pairs client
  and server spans; uninstrumented databases and external hosts appear as
  virtual nodes (`db.system`, `db.name`, `server.address`, `peer.service`).
- No custom storage: Tempo stores traces, VictoriaMetrics stores metrics,
  Loki stores logs (AGENTS.md §23).

## Sending telemetry

### Through the agent (recommended)

The agent listens on `127.0.0.1:4317` (gRPC) and `127.0.0.1:4318` (HTTP)
by default:

```bash
export OTEL_SERVICE_NAME=checkout
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment=production,service.version=1.4.2
```

The agent adds `host.id`, `host.name`, `os.type`, `deployment.environment`
(when the app did not set them), buffers on disk during platform outages and
forwards with its own credential, so applications need no secret.

Agent configuration (`/etc/observepilot/agent.yaml`):

```yaml
receivers:
  otlp:
    enabled: true
    grpc_listen: 127.0.0.1:4317   # 0.0.0.0:4317 for containers / other hosts — firewall it
    http_listen: 127.0.0.1:4318
    auth_token: ""                # optional shared secret ("Authorization: Bearer <token>")
    max_request_bytes: 16777216
    cors_origins: []              # browser (OpenTelemetry web SDK) origins
```

If another collector already uses 4317/4318, the agent logs a warning and
keeps running without the receiver; change the ports.

**Docker containers** on the same host: set `http_listen: 0.0.0.0:4318` and
point the app at the bridge gateway, e.g.
`OTEL_EXPORTER_OTLP_ENDPOINT=http://172.17.0.1:4318` (or
`http://host.docker.internal:4318` with `extra_hosts: ["host.docker.internal:host-gateway"]`).

### Directly with an ingestion key

For applications that do not run next to an agent. Create a key in
**APM → Setup → Ingestion keys** (admin role), then:

```bash
export OTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.<domain>        # OTLP/HTTP (data plane, port 4319)
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Bearer opk_…"
# OTLP/gRPC: OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp.<domain> (port 4317)
```

Keys are write-only, scoped to one project, stored hashed, optionally
expiring and revocable (revocation applies within ~30 s). The header
`X-ObservePilot-Ingest-Key: opk_…` is accepted as an alternative. Both
OTLP/protobuf and OTLP/JSON are accepted over HTTP.

API:

```bash
observe login
curl -H "Authorization: Bearer $TOKEN" -X POST https://api.<domain>/api/v1/ingest-keys \
  -d '{"project_id":"default","name":"checkout prod","ttl":"90d"}'
```

See [instrumentation.md](instrumentation.md) for every language and
[kubernetes.md](kubernetes.md) for Kubernetes.

## Platform configuration

| Setting | Env | Default | Purpose |
|---|---|---|---|
| `telemetry.tempo_url` | `OBSERVEPILOT_API_TELEMETRY_TEMPO_URL` | empty (trace search disabled) | Tempo query API |
| `ingest.grpc_listen` | `OBSERVEPILOT_API_INGEST_GRPC_LISTEN` | `:4317` | OTLP/gRPC receiver of the data plane |
| `ingest.grpc_public_address` | `OBSERVEPILOT_API_INGEST_GRPC_PUBLIC_ADDRESS` | `localhost:4317` | shown in the Setup page |
| `ingest.cors_origins` | `OBSERVEPILOT_API_INGEST_CORS_ORIGINS` | none | browsers posting OTLP/HTTP with a key |
| Tempo retention | `OP_TRACES_RETENTION` (compose) | `168h` | `compactor.compaction.block_retention` |

Docker Compose starts Tempo by default. Production (`proxy-caddy.yaml` /
`proxy-traefik.yaml`) publishes `ingest.<domain>` (OTLP/HTTP) and
`otlp.<domain>` (OTLP/gRPC, h2c) — add the DNS record for `otlp.<domain>`.

### Collector pipeline

`deployments/observability/otel-collector/config.yaml`:

- `traces` pipeline → `otlp/tempo`, `spanmetrics`, `servicegraph`.
- `metrics/apm` pipeline (receivers: the two connectors) → `transform/apm`
  (keeps only tenant / environment resource attributes, maps service-graph
  tenant dimensions) → VictoriaMetrics.

Span metric names after the Prometheus conversion:

| Metric | Labels |
|---|---|
| `apm_calls` (counter) | `service_name`, `span_name`, `span_kind`, `status_code`, `deployment_environment`, `http_request_method`, `http_response_status_code`, `http_route`, `db_system`, `db_name`, `rpc_*`, `messaging_*`, `server_address`, `peer_service`, tenant labels |
| `apm_duration_bucket` / `_sum` / `_count` (seconds) | same |
| `apm_events` (counter) | same + `exception_type` |
| `traces_service_graph_request_total`, `…_failed_total` | `client`, `server`, `connection_type`, tenant labels |
| `traces_service_graph_request_server_seconds_bucket` | same |

They can be used in **Metrics**, dashboards and alert rules, e.g. an alert
on the P99 of one service:

```promql
histogram_quantile(0.99, sum by (le) (rate(apm_duration_bucket{service_name="checkout",span_kind="SPAN_KIND_SERVER"}[5m])))
```

Error-rate alert per service:

```promql
sum by (service_name) (rate(apm_calls{status_code="STATUS_CODE_ERROR",span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[5m]))
  / sum by (service_name) (rate(apm_calls{span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[5m]))
```

**Cardinality**: only the dimensions listed in the connector become labels.
Never add user IDs, request IDs or full URLs; use `http.route` (templated
path) rather than `url.full`.

## Concepts

- **Entry spans**: service metrics use `SERVER` and `CONSUMER` spans. Services
  that only have internal / client spans (workers, cron jobs) fall back to
  all spans — marked *(all spans)* in the list.
- **Apdex** = (satisfied + tolerating / 2) / total, satisfied ≤ T,
  tolerating ≤ 4T, failed requests count as frustrated. T defaults to 0.5 s
  and is configurable per service (service page → **Apdex**). Computed with
  VictoriaMetrics `histogram_share`.
- **Self time** of a span = duration not covered by its children. The trace
  statistics table and the service breakdown use self time, which shows
  where time is actually spent.
- **Critical path** follows, from the root, the child span that finishes last
  — the chain that determines the trace duration.
- **Exceptions** are span events named `exception` (OpenTelemetry semantic
  conventions); the stack trace is `exception.stacktrace`.

## Trace search (TraceQL)

The structured filters are converted into TraceQL by the API. In **TraceQL**
mode you can type any query; the API adds the project condition to the first
spanset. Examples:

```
{ resource.service.name = "checkout" && status = error }
{ span.http.response.status_code >= 500 && duration > 1s }
{ span.db.system = "postgresql" && duration > 100ms } | select(span.db.query.text)
{ kind = server } >> { status = error }          # errors downstream of a server span
{ resource.k8s.namespace.name = "prod" } | count() > 50
```

## API

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/apm/services?since=1h&env=` | services with RED metrics and Apdex |
| GET | `/api/v1/apm/services/{service}/series?operation=&entry=` | time series (latency, rate, errors, Apdex, by operation, DB, external, exceptions) |
| GET | `/api/v1/apm/services/{service}/operations` | operations |
| GET | `/api/v1/apm/services/{service}/dependencies` | databases, external services, messaging |
| GET | `/api/v1/apm/service-map` | nodes and edges |
| GET | `/api/v1/apm/exceptions?service=` | exceptions by service / type / operation |
| POST | `/api/v1/apm/traces/search` | structured search or `query` (TraceQL) |
| GET | `/api/v1/apm/traces/{traceId}` | full trace |
| GET | `/api/v1/apm/traces/{traceId}/logs` | correlated logs |
| GET | `/api/v1/apm/attributes?scope=span\|resource\|intrinsic` | attribute names |
| GET | `/api/v1/apm/attributes/values?attr=resource.service.name` | attribute values |
| GET / PUT | `/api/v1/apm/settings` | Apdex thresholds |
| GET / POST / DELETE | `/api/v1/ingest-keys` | ingestion keys |
| POST | `<ingest>/v1/traces`, `/v1/metrics`, `/v1/logs` | OTLP/HTTP (agent credential or ingestion key) |

All endpoints accept `org` / `project` scope parameters like the rest of the API.

## Troubleshooting

| Symptom | Check |
|---|---|
| Services list empty | Is the collector running and the `metrics/apm` pipeline enabled? `apm_calls` in **Metrics**. Spans need `service.name`. |
| Services visible, trace search fails with "Tempo is not configured" | Set `telemetry.tempo_url`; check `/readyz` (`tempo` check). |
| Trace not found right after a request | Tempo makes traces searchable after a few seconds (`ingester.max_block_duration`). Trace-by-ID works immediately. |
| `401` from the ingest endpoint | Key revoked / expired, or the header is not `Authorization: Bearer opk_…`. |
| App → agent connection refused | Receiver bound to `127.0.0.1` while the app runs in a container; see Docker section. `journalctl -u observepilot-agent | grep OTLP`. |
| Service map has no edges | Needs both the client span (caller) and the server span (callee) with W3C trace context propagation. |
| No logs on a trace | Logs must carry `trace_id` (OpenTelemetry log bridge / appenders), or contain the trace ID in the line. |
| Exceptions empty | Instrumentation must record exceptions (`span.recordException(err)` / `span.RecordError(err)`). |
