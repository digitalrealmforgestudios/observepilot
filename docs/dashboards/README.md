# Custom dashboards

**Explore → Dashboards** lets every team build its own views over metrics,
logs and traces.

- Panels: **time series**, **stat**, **gauge**, **bar gauge**, **table**,
  **pie**, **logs**, **traces** and **text** (markdown-like).
- Queries per panel (up to 10): MetricsQL (`metrics`), LogQL metric queries
  (`logs_metric` — metrics derived from logs), LogQL log queries (`logs`) and
  TraceQL (`traces`). Every query is scoped to the caller's organization /
  project by the Platform API.
- Template **variables**: `query` (`label_values(metric{…}, label)` or
  `label_values(label)`, chained variables supported), `custom`, `interval`,
  `textbox`, `constant`; single / multi value and *All*.
- Built-in variables: `$__rate_interval`, `$__interval`, `$__range`,
  `$__range_s`.
- Legends: `{{label}}` templates.
- Units, decimals, min / max, thresholds (colours), stacking.
- Edit mode: add / duplicate / remove panels, drag a panel header to reorder,
  drag the bottom-right corner to resize, raw JSON editor, settings.
- Optimistic concurrency: saving fails with *409* if someone else saved in
  between (reload, then re-apply your change).
- **Saved queries**: save MetricsQL from **Metrics** (Save button) and reuse
  them in any panel editor (*Insert saved query*).
- Starter templates: Host overview, APM service overview, Docker containers,
  Logs overview.
- Permissions: viewing needs `read`; creating / editing needs the *member*
  role (`dashboards:manage`).

## Dashboard document

```yaml
apiVersion: observepilot.io/v1
kind: Dashboard
uid: api-overview            # stable identifier (a-z 0-9 - _)
title: API overview
description: Golden signals of the public API
tags: [apm, team-payments]
definition:
  refresh: 30s
  variables:
    - name: service
      type: query
      query: label_values(apm_calls, service_name)
    - name: host
      type: query
      query: label_values(system_cpu_busy, host_name)
      multi: true
      include_all: true
  panels:
    - id: rps
      title: Throughput
      type: stat
      unit: ops
      grid: { w: 6, h: 4 }   # 24-column grid, rows of 30 px
      targets:
        - kind: metrics
          query: sum(rate(apm_calls{service_name="$service",span_kind="SPAN_KIND_SERVER"}[$__rate_interval]))
    - id: errors
      title: Error log lines
      type: timeseries
      grid: { w: 18, h: 8 }
      targets:
        - kind: logs_metric
          query: sum by (service_name) (count_over_time({service_name="$service"} | detected_level="error" [$__rate_interval]))
          legend: "{{service_name}}"
    - id: slow
      title: Slow traces
      type: traces
      grid: { w: 24, h: 8 }
      targets:
        - kind: traces
          query: '{ resource.service.name = "$service" && duration > 1s }'
```

Units: `number`, `percent` (0–1), `percent100`, `bytes`, `bytesRate`, `bits`,
`ops`, `seconds`, `latency` (s), `ms`, `cores`, `count`.

## Dashboards as code

```bash
observe dashboards list
observe dashboards export api-overview -f dashboards/api-overview.yaml
observe dashboards apply -f dashboards/            # create or update by uid
observe dashboards apply -f dashboards/ --dry-run  # validate files locally
observe dashboards import-grafana -f node-exporter-full.json --overwrite
observe dashboards delete api-overview
```

Keep the YAML files in git and run `observe dashboards apply` from CI. The
`--project` / `--org` flags (or the CLI context) choose the scope.

API: `GET/POST /api/v1/dashboards`, `GET/PUT/DELETE /api/v1/dashboards/{id|uid}`,
`GET /api/v1/dashboards/{id}/export`, `POST /api/v1/dashboards/apply`,
`POST /api/v1/dashboards/import/grafana`, `GET/POST/PUT/DELETE /api/v1/saved-queries`,
`GET /api/v1/metrics/labels/{label}/values?match=…`.

## Importing Grafana dashboards

Paste the JSON model (Dashboard settings → JSON Model, or a grafana.com
download) in **Dashboards → Import**, or use the CLI. Converted:

- panels `timeseries` / `graph`, `stat` / `singlestat`, `gauge`, `bargauge`,
  `table`, `piechart`, `logs`, `traces`, `text`; rows (also collapsed rows);
  legacy `rows` schema;
- Prometheus / VictoriaMetrics targets → `metrics`; Loki targets → `logs` or
  `logs_metric`; Tempo targets → `traces`; `legendFormat`;
- variables `query`, `custom`, `interval`, `constant`, `textbox`;
- units, decimals, min / max, thresholds, stacking, grid positions.

Data source variables and unsupported panel types are reported as warnings.
Metric names must exist in ObservePilot (e.g. Node Exporter dashboards need
node-exporter metrics scraped by the agent's Prometheus integration).
