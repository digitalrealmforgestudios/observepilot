"use client";

// Renders one dashboard panel: runs its queries (MetricsQL, LogQL metric,
// LogQL logs, TraceQL) through the Platform API and draws the visualisation.

import { useMemo } from "react";
import Link from "next/link";
import { useQueries } from "@tanstack/react-query";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { BarGauge, Donut, Gauge } from "@/components/charts/viz";
import { PALETTE } from "@/components/charts/echarts";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { PanelError } from "@/components/panels/panel";
import { Skeleton } from "@/components/ui";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { formatterFor } from "@/lib/units";
import { labelsToString } from "@/lib/utils";
import { useTraceSearch } from "@/lib/api/apm";
import { formatNs, serviceColor, shortId } from "@/features/apm/utils";
import type { MetricQueryResult, MetricSeries } from "@/types/api";
import type { Panel, Target } from "@/types/dashboards";
import { panelFormatter } from "./units";
import { formatLegend } from "./variables";

export const ROW_PX = 30;

interface Props {
  panel: Panel;
  /** Interpolates dashboard variables into a query. */
  resolve: (q: string) => string;
  height: number;
}

function seriesName(t: Target, labels: Record<string, string>, idx: number, multi: boolean): string {
  const base = formatLegend(t.legend, labels) || labelsToString(labels, ["__name__"]) || t.query.slice(0, 40);
  return multi ? `${String.fromCharCode(65 + idx)}: ${base}` : base;
}

/** Runs metric-like targets (metrics, logs_metric) and returns named series. */
function useSeries(panel: Panel, resolve: Props["resolve"]) {
  const { params } = useScope();
  const time = useTimeRange();
  const targets = (panel.targets ?? []).filter((t) => !t.hidden && (t.kind === "metrics" || t.kind === "logs_metric") && t.query.trim());
  const results = useQueries({
    queries: targets.map((t) => {
      const q = resolve(t.query);
      return {
        queryKey: ["dash-panel", params, t.kind, q, time.rangeSeconds],
        queryFn: () => {
          const end = new Date();
          const start = new Date(end.getTime() - time.rangeSeconds * 1000);
          return api<MetricQueryResult>(t.kind === "metrics" ? "/metrics/query" : "/logs/metrics", {
            method: "POST",
            query: params,
            body: { query: q, start: start.toISOString(), end: end.toISOString() },
          });
        },
        enabled: !!params.org,
        refetchInterval: time.refreshMs || (false as const),
        placeholderData: (p: MetricQueryResult | undefined) => p,
        retry: false,
      };
    }),
  });
  const multi = targets.length > 1;
  const series = useMemo<MetricSeries[]>(
    () =>
      results.flatMap((r, i) =>
        (r.data?.series ?? []).map((s, j) => ({ ...s, labels: { __series: seriesName(targets[i], s.labels, i, multi), __idx: String(j) } })),
      ),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [results.map((r) => r.dataUpdatedAt).join(","), multi],
  );
  return {
    series,
    loading: results.some((r) => r.isLoading),
    error: results.find((r) => r.error)?.error,
    empty: targets.length === 0,
  };
}

const lastOf = (s: MetricSeries) => (s.points.length ? s.points[s.points.length - 1][1] : undefined);

function thresholdsFor(panel: Panel) {
  const t = [...(panel.thresholds ?? [])].sort((a, b) => a.value - b.value);
  if (t.length >= 2) return { warn: t[t.length - 2].value, crit: t[t.length - 1].value };
  if (t.length === 1) return { warn: t[0].value, crit: t[0].value };
  return undefined;
}

function colorFor(panel: Panel, v: number | undefined): string | undefined {
  if (v === undefined || !panel.thresholds?.length) return undefined;
  let c: string | undefined;
  for (const t of [...panel.thresholds].sort((a, b) => a.value - b.value)) if (v >= t.value) c = t.color;
  const named: Record<string, string> = { green: "#73BF69", red: "#F2495C", orange: "#FF9830", yellow: "#F2CC0C", blue: "#5794F2", purple: "#B877D9" };
  return c ? named[c] ?? c : undefined;
}

export function PanelBody({ panel, resolve, height }: Props) {
  if (panel.type === "text") {
    return <TextPanel content={panel.content ?? ""} />;
  }
  if (panel.type === "logs") {
    const t = (panel.targets ?? []).find((x) => x.kind === "logs" && x.query.trim());
    if (!t) return <Empty text="Add a LogQL log query (e.g. {service_name=&quot;api&quot;})" />;
    return <LogViewer filter={{ query: resolve(t.query) }} height={Math.max(160, height - 90)} showHistogram={height > 300} />;
  }
  if (panel.type === "traces") {
    const t = (panel.targets ?? []).find((x) => x.kind === "traces");
    return <TracesPanel query={resolve(t?.query || "{ }")} height={height} />;
  }
  return <MetricPanelBody panel={panel} resolve={resolve} height={height} />;
}

function MetricPanelBody({ panel, resolve, height }: Props) {
  const { series, loading, error, empty } = useSeries(panel, resolve);
  const unit = panelFormatter(panel.unit, panel.decimals);
  if (empty) return <Empty text="Add a query in the panel editor" />;
  if (error) return <PanelError error={error} />;
  if (loading && series.length === 0) return <Skeleton className="h-full w-full" />;
  const fmt = formatterFor(unit);
  switch (panel.type) {
    case "stat": {
      const v = series[0] ? lastOf(series[0]) : undefined;
      const others = series.slice(1, 4);
      return (
        <div className="flex h-full flex-col items-center justify-center">
          <div className="font-semibold tabular-nums" style={{ fontSize: Math.min(48, Math.max(20, height / 4)), color: colorFor(panel, v) }}>
            {v === undefined ? "—" : fmt(v)}
          </div>
          {series[0] && <div className="max-w-full truncate text-xs text-muted-foreground">{series[0].labels.__series}</div>}
          {others.map((s) => (
            <div key={s.labels.__series} className="text-xs tabular-nums text-muted-foreground">
              {s.labels.__series}: {fmt(lastOf(s) ?? NaN)}
            </div>
          ))}
        </div>
      );
    }
    case "gauge": {
      const v = series[0] ? lastOf(series[0]) : undefined;
      return <Gauge value={v} max={panel.max ?? (panel.unit === "percent" ? 1 : panel.unit === "percent100" ? 100 : Math.max(1, (v ?? 0) * 1.5))} unit={unit} thresholds={thresholdsFor(panel)} height={Math.max(100, height - 50)} label={series[0]?.labels.__series} />;
    }
    case "bar":
      return (
        <div className="h-full overflow-y-auto">
          <BarGauge items={series.map((s) => ({ name: s.labels.__series, value: lastOf(s) ?? 0 })).sort((a, b) => b.value - a.value)} unit={unit} max={panel.max} thresholds={thresholdsFor(panel)} />
        </div>
      );
    case "pie":
      return <Donut data={series.map((s, i) => ({ name: s.labels.__series, value: Math.max(0, lastOf(s) ?? 0), color: PALETTE[i % PALETTE.length] }))} height={Math.max(120, height - 50)} unit={unit} />;
    case "table":
      return (
        <div className="h-full overflow-auto">
          <table className="w-full text-xs">
            <thead className="sticky top-0 bg-panel text-left text-[11px] uppercase tracking-wider text-muted-foreground">
              <tr>
                <th className="py-1 pr-2 font-medium">Series</th>
                <th className="py-1 text-right font-medium">Value</th>
              </tr>
            </thead>
            <tbody>
              {series
                .map((s) => ({ name: s.labels.__series, v: lastOf(s) }))
                .sort((a, b) => (b.v ?? 0) - (a.v ?? 0))
                .map((r) => (
                  <tr key={r.name} className="border-t border-border/50">
                    <td className="max-w-0 truncate py-1 pr-2 font-mono text-[11px]" title={r.name}>
                      {r.name}
                    </td>
                    <td className="py-1 text-right tabular-nums" style={{ color: colorFor(panel, r.v) }}>
                      {r.v === undefined ? "—" : fmt(r.v)}
                    </td>
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      );
    default:
      return (
        <TimeSeriesChart
          series={series}
          height={Math.max(100, height - (series.length > 1 ? 70 : 40))}
          unit={unit}
          stacked={panel.stacked}
          min={panel.min}
          max={panel.max}
          name={(l) => l.__series}
          thresholds={(panel.thresholds ?? []).map((t) => ({ value: t.value, color: colorFor(panel, t.value) ?? t.color }))}
          group="dashboard"
        />
      );
  }
}

function TracesPanel({ query, height }: { query: string; height: number }) {
  const res = useTraceSearch({ query, limit: 50, spans_per_trace: 1 });
  if (res.error) return <PanelError error={res.error} />;
  if (res.isLoading) return <Skeleton className="h-full w-full" />;
  const traces = res.data?.traces ?? [];
  if (!traces.length) return <Empty text="No traces" />;
  return (
    <div className="overflow-y-auto" style={{ maxHeight: height - 40 }}>
      <table className="w-full text-xs">
        <tbody>
          {traces.map((t) => (
            <tr key={t.trace_id} className="border-t border-border/50 hover:bg-muted/50">
              <td className="py-1 pr-2 text-muted-foreground tabular-nums">{new Date(t.start).toLocaleTimeString()}</td>
              <td className="py-1 pr-2">
                <Link href={`/apm/traces/${t.trace_id}`} className="flex items-center gap-1.5 hover:underline">
                  <span className="h-2 w-2 rounded-sm" style={{ background: serviceColor(t.root_service) }} />
                  {t.root_service} <span className="font-mono text-muted-foreground">{t.root_name}</span>
                </Link>
              </td>
              <td className="py-1 pr-2 text-right tabular-nums">{formatNs(t.duration_ms * 1e6)}</td>
              <td className="py-1 text-right font-mono text-[10px] text-muted-foreground">{t.error_count > 0 ? <span className="text-danger">error</span> : shortId(t.trace_id)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function TextPanel({ content }: { content: string }) {
  // Minimal markdown: headings, bold, links, lists; everything else as text.
  const lines = content.split("\n");
  return (
    <div className="h-full overflow-auto text-sm leading-relaxed">
      {lines.map((l, i) => {
        const h = l.match(/^(#{1,3})\s+(.*)$/);
        if (h) return <div key={i} className={h[1].length === 1 ? "text-lg font-semibold" : "font-semibold"}>{inline(h[2])}</div>;
        if (/^\s*[-*]\s+/.test(l)) return <div key={i} className="pl-4">• {inline(l.replace(/^\s*[-*]\s+/, ""))}</div>;
        return <div key={i} className="min-h-[1em] whitespace-pre-wrap">{inline(l)}</div>;
      })}
    </div>
  );
}

function inline(s: string): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  const re = /\*\*(.+?)\*\*|\[(.+?)\]\((https?:\/\/[^\s)]+|\/[^\s)]*)\)/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(s))) {
    out.push(s.slice(last, m.index));
    if (m[1]) out.push(<b key={m.index}>{m[1]}</b>);
    else
      out.push(
        <a key={m.index} href={m[3]} className="text-primary hover:underline" target={m[3].startsWith("http") ? "_blank" : undefined} rel="noreferrer">
          {m[2]}
        </a>,
      );
    last = m.index + m[0].length;
  }
  out.push(s.slice(last));
  return out;
}

function Empty({ text }: { text: string }) {
  return <div className="flex h-full items-center justify-center text-center text-xs text-muted-foreground">{text}</div>;
}
