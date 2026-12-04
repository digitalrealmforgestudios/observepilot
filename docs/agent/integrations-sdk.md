# Integrations and the custom integration SDK

ObservePilot does not reimplement database or broker protocols when reliable
exporters exist (AGENTS.md §7). Integrations live in
`internal/agent/infrastructure/collector/integration`.

## Built-in integrations

| Technology | How | Auto-detected |
|---|---|---|
| Any Prometheus endpoint / exporter | `integrations.prometheus[]` (generic scraper: counters, gauges, summaries, histograms) | — |
| PostgreSQL | `postgres_exporter` via `integrations.postgres[]` | reported as `requires_integration` (credentials needed) |
| MySQL | `mysqld_exporter` via `integrations.mysql[]` | `requires_integration` |
| RabbitMQ | native `rabbitmq_prometheus` plugin (`:15692/metrics`) | yes (host deployments) |
| MinIO | native `/minio/v2/metrics/cluster` (`OBSERVEPILOT_MINIO_TOKEN` if not public) | yes |
| Nginx | `stub_status` (`integrations.nginx[]`) | yes (`http://127.0.0.1/nginx_status`) |
| Redis | native `INFO` (`integrations.redis[]`, password from env) | yes (`127.0.0.1:6379`, `OBSERVEPILOT_REDIS_PASSWORD`) |
| Prometheus | self-metrics subset | yes |
| HTTP / TCP / TLS / DNS | active probes (`integrations.probes`) | — |

An open port is never treated as healthy: probes report success, latency,
status code and certificate expiry explicitly.

## Writing a new integration

1. Implement `collector.MetricCollector` (`Name() string`, `Collect(ctx) error`)
   and emit metrics through the `telemetry.Sink` you receive.
2. Record health with `Status.Record(kind, name, err)` so coverage is reported.
3. Register a factory for auto-detection:

```go
package memcached

import (
    "fmt"

    "github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
    "github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
    "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/integration"
)

func init() {
    integration.Register("memcached", integration.FactoryFunc(
        func(d integration.Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
            if app.Deployment != "host" || len(app.Ports) == 0 {
                return nil, false // cannot configure automatically → requires_integration
            }
            return New(d.Sink, d.Status, app.Name, fmt.Sprintf("127.0.0.1:%d", app.Ports[0])), true
        }))
}
```

4. If the technology is not yet detected, add a `service.Signature` (process
   names, image names, ports) in `internal/agent/infrastructure/discovery/service/appservice.go`.
5. Import the package from `internal/agent/bootstrap` (or a custom agent build).

The core agent, discovery manager and scheduler do not change: auto-detected
integrations are registered at runtime, run with independent lifecycles and
are surfaced as capabilities.
