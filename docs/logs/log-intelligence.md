# Log intelligence

## Pattern analysis

**Logs → Patterns** clusters the most recent log lines (up to 5,000 per
query, same filters as the log list) into patterns:

```
ERROR connection to <IP> refused after <NUM>     12,481  (61%)
INFO GET /api/orders/<NUM> <NUM> <NUM>            7,902  (38%)
```

Variable parts are masked before clustering (timestamps, UUIDs, e-mails, IP
addresses, long hex IDs, numbers with units), then lines with the same shape
are merged (a compact variant of the Drain algorithm). Each pattern shows its
count, share, levels, services, last occurrence and a sparkline over the time
range; click a pattern to search its lines.

API: `GET /api/v1/logs/patterns?server=&source=&container=&service=&severity=&since=1h`.

## Metrics from logs

**Logs → Log metrics** evaluates LogQL metric queries (Loki) as time series:

```logql
sum by (service_name) (count_over_time({log_source="docker"} |~ "(?i)error|exception" [5m]))
sum by (log_source) (rate({observepilot_organization_id=~".+"} [5m]))
topk(10, sum by (container_name) (bytes_over_time({log_source="docker"} [1h])))
```

The platform adds the project matcher to every stream selector; the
organization is the Loki tenant. The same queries are available in custom
dashboard panels (`logs_metric`).

API: `POST /api/v1/logs/metrics {"query": "…", "start": "…", "end": "…", "step": "60s"}`.

## Log-based alerts

Alert rules have a **source**: `metrics` (MetricsQL, default) or `logs`
(LogQL metric query evaluated with Loki instant queries). Each returned
series becomes an alert instance, exactly like metric rules, with the same
silences, routing and incident history.

```json
{
  "project_id": "default",
  "name": "ErrorLogsSpike",
  "source": "logs",
  "expr": "sum by (service_name) (count_over_time({observepilot_organization_id=~\".+\"} | detected_level=~\"(?i)error|fatal\" [5m]))",
  "operator": ">",
  "threshold": 50,
  "for": "5m",
  "severity": "warning",
  "enabled": true
}
```

In the dashboard: **Alerts → Rules → Source: Logs**, or **Logs → Log
metrics → Create alert**.

## PII redaction (agent)

The agent masks secrets in log bodies and attributes before they leave the
server (passwords, tokens, API keys, AWS keys, connection-string passwords —
always on). Built-in PII rules are opt-in:

```yaml
pipeline:
  redact_pii: [email, credit_card, jwt]   # also: ipv4, phone, iban, all
  redact_patterns: ['(?i)ssn=\d{3}-\d{2}-\d{4}']   # extra regexes, replaced by ***REDACTED***
```

| Rule | Replacement | Notes |
|---|---|---|
| `email` | `[EMAIL]` | |
| `credit_card` | `[CARD]` | 13–19 digits with optional spaces / dashes, Luhn-validated (order numbers are kept) |
| `jwt` | `[JWT]` | `eyJ…` three-part tokens |
| `ipv4` | `[IP]` | off by default: IPs are often useful for troubleshooting |
| `phone` | `[PHONE]` | international format (`+62 812…`, `0044…`) |
| `iban` | `[IBAN]` | |

The rules apply to the agent's own log collectors and to application logs,
traces (span / event attributes) received by the agent's OTLP receiver. They
can also be pushed remotely (project agent config: `redact_pii`).
