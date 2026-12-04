# Platform API

* REST contract: [`api/openapi/observepilot.yaml`](../../api/openapi/observepilot.yaml) (OpenAPI 3.1).
* Agent control stream: [`api/proto/observepilot/agent/v1/control.proto`](../../api/proto/observepilot/agent/v1/control.proto).

## Authentication

| Caller | Mechanism |
|---|---|
| Users (CLI, dashboard) | Keycloak OIDC access token (`Authorization: Bearer …`). CLI: Authorization Code + PKCE with a loopback redirect and OS keyring storage. Dashboard: oidc-client-ts (PKCE). |
| Agents | Dedicated credential (`opa_…`) + `X-ObservePilot-Agent-ID`, obtained once with an enrollment token (`ope_…`). |
| Development | `auth.mode: dev` accepts a single static token (never use in production). |

## Scoping

List and query endpoints accept `org` (ID or slug) and `project` (ID or slug).
When the caller belongs to exactly one organization, `org` may be omitted.
Roles: `viewer` (read), `member` (+ alerts), `admin` (+ agents, projects, audit),
`owner` (+ members, quotas).

## Examples

```bash
API=https://observe.example.com; H="Authorization: Bearer $TOKEN"

curl -H "$H" "$API/api/v1/servers?org=default"
curl -H "$H" "$API/api/v1/servers/web-01/resources?type=container&attr.container.state=running"
curl -H "$H" -X POST "$API/api/v1/metrics/query?org=default" \
     -d '{"query":"avg by (host_name) (system_cpu_busy)"}'
curl -H "$H" "$API/api/v1/logs?org=default&container=nginx&severity=error&since=30m"
curl -N -H "$H" "$API/api/v1/logs/stream?org=default&container=nginx"     # SSE live tail
curl -H "$H" -X PUT "$API/api/v1/projects/default/agent-config" \
     -d '{"collectors":{"process":{"enabled":false}}}'
```

## OTLP ingestion (data plane)

`POST /v1/metrics`, `/v1/logs`, `/v1/traces` (also under `/otlp/v1/…`) on the
ingest listener, `Content-Type: application/x-protobuf`, optional
`Content-Encoding: gzip`, agent credential required. The gateway overwrites
tenant resource attributes, enforces `ingest_rps`, and returns `503` when the
collector is unavailable so agents keep the batch in their persistent queue.

## Errors

`{"error": "<code>", "message": "…", "request_id": "…"}` with codes
`invalid_request` (400), `unauthorized` (401), `forbidden` (403),
`not_found` (404), `conflict` (409), `quota_exceeded` (429),
`unavailable` (503 — metrics / log storage unreachable), `internal_error` (500).
