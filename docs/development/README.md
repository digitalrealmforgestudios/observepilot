# Development guide

## Prerequisites

* Go (version in `go.mod`), Node.js 22+, Docker (optional, for the full stack)
* Optional: `protoc` + `protoc-gen-go` + `protoc-gen-go-grpc` (`make proto`), `golangci-lint`, `cosign`

## Common tasks

| Task | Command |
|---|---|
| Build the three binaries | `make build` |
| Unit tests | `make test` (`make race` with the race detector) |
| PostgreSQL repository tests | `OBSERVEPILOT_TEST_POSTGRES_DSN=postgres://… go test -tags integration ./internal/platform/infrastructure/persistence/postgres/...` |
| Cross-compile agent + CLI | `make cross` |
| API in dev mode (in-memory, dev token) | `make dev-api` |
| Agent against the dev API | `make dev-agent TOKEN=ope_…` |
| One-shot discovery dump | `go run ./cmd/agent discover --config "" --type container` |
| Dashboard dev server | `make dashboard-dev` |
| Full stack | `make compose-up` |

## Local end-to-end loop

1. `make dev-api` — listens on 127.0.0.1:8080 (REST), :4319 (OTLP ingest), :9090 (gRPC).
   Storage is in memory; a static token `dev-token-change-me-please` authenticates you as owner of the `default` organization.
2. `export OBSERVEPILOT_TOKEN=dev-token-change-me-please OBSERVE_API_URL=http://127.0.0.1:8080`
3. `TOKEN=$(go run ./cmd/observe agent register -o plain | cut -f2)`
4. `make dev-agent TOKEN=$TOKEN` — enrolls this machine, publishes inventory, heartbeats and opens the control stream.
   Point `OBSERVEPILOT_COLLECTORS_DOCKER_ENDPOINT` at a Docker socket (e.g. Colima: `unix://$HOME/.colima/default/docker.sock`) to exercise Docker discovery.
5. `go run ./cmd/observe server list`, `… agent config --project default --set collectors.process.enabled=false` (applied live via the control stream).

Without VictoriaMetrics / Loki the inventory, agent management and alert
management work; metric and log queries return HTTP 503 with a clear message.
Set `ingest.collector_url` (or run the compose stack) to persist telemetry.

## Configuration

* Agent: `configs/agent/agent.yaml`, env prefix `OBSERVEPILOT_` (e.g. `OBSERVEPILOT_PLATFORM_URL`).
* Platform: `configs/platform/platform.yaml`, env prefix `OBSERVEPILOT_API_`.
* CLI: `~/.config/observepilot/config.yaml` (`observe context set --api-url … --org … --project …`), env prefix `OBSERVE_`, token override `OBSERVEPILOT_TOKEN`.

## Code layout rules

* Domain packages must not import SDKs; application packages must not import infrastructure (architecture tests fail otherwise).
* New collectors implement `collector.MetricCollector`, `collector.Collector` (long-running) or `collector.Discovery` / `WatchableDiscovery` and are wired in `internal/agent/bootstrap`.
* New integrations: see [docs/agent/integrations-sdk.md](../agent/integrations-sdk.md).
