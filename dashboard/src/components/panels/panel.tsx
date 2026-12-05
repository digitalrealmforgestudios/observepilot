"use client";

// Grafana-like dashboard panels: a titled surface with loading / error /
// empty states, single-stat panels with sparklines and thresholds, and
// metric panels that run their own MetricsQL queries.

import { useMemo } from "react";
import { Info, Maximize2 } from "lucide-react";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { lastValue } from "@/lib/metrics";
import { formatterFor, type Formatter, type Unit } from "@/lib/units";
import { cn } from "@/lib/utils";
import { TimeSeriesChart, type TimeSeriesChartProps } from "@/components/charts/time-series-chart";
import { Gauge, Sparkline, thresholdColor, type Thresholds } from "@/components/charts/viz";
import { Skeleton } from "@/components/ui";
import { SEMANTIC } from "@/components/charts/echarts";
import type { MetricSeries } from "@/types/api";

export function Panel({
  title,
  description,
  icon: Icon,
  actions,
  children,
  className,
  bodyClassName,
  error,
  loading,
  onExpand,
}: {
  title?: React.ReactNode;
  description?: string;
  icon?: React.ComponentType<{ className?: string }>;
  actions?: React.ReactNode;
  children?: React.ReactNode;
  className?: string;
  bodyClassName?: string;
  error?: unknown;
  loading?: boolean;
  onExpand?: () => void;
}) {
  return (
    <section className={cn("panel group/panel flex min-w-0 flex-col", className)}>
      {(title || actions) && (
        <header className="flex min-h-10 items-center gap-2 px-3.5 pt-2.5">
          {Icon && <Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
          <h3 className="min-w-0 truncate text-[13px] font-medium">{title}</h3>
          {description && (
            <span title={description} className="cursor-help text-muted-foreground/70 hover:text-foreground">
              <Info className="h-3.5 w-3.5" />
            </span>
          )}
          {loading && <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-primary" aria-label="Loading" />}
          <div className="ml-auto flex items-center gap-1">
            {actions}
            {onExpand && (
              <button onClick={onExpand} className="rounded p-1 text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover/panel:opacity-100" aria-label="Expand">
                <Maximize2 className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
        </header>
      )}
      <div className={cn("min-w-0 flex-1 px-3.5 pb-3 pt-1.5", bodyClassName)}>
        {error ? <PanelError error={error} /> : children}
      </div>
    </section>
  );
}

export function PanelError({ error }: { error: unknown }) {
  const msg = error instanceof Error ? error.message : String(error);
  const unavailable = /unavailable|503|storage/i.test(msg);
  return (
    <div className="flex h-full min-h-24 flex-col items-center justify-center gap-1 rounded-md border border-dashed border-danger/30 bg-danger/5 p-3 text-center text-xs text-danger">
      <span className="font-medium">{unavailable ? "Metrics storage unavailable" : "Query failed"}</span>
      <span className="line-clamp-2 max-w-md text-danger/80">{msg}</span>
    </div>
  );
}

// ── Stat panel ───────────────────────────────────────────────────────────

export interface StatProps {
  title: string;
  value?: number;
  /** Rendered instead of the formatted value (e.g. "3 / 5"). */
  display?: React.ReactNode;
  unit?: Unit | Formatter;
  sub?: React.ReactNode;
  icon?: React.ComponentType<{ className?: string }>;
  thresholds?: Thresholds;
  /** Lower is worse (e.g. availability). */
  invert?: boolean;
  /** Fixed accent colour (otherwise thresholds or blue). */
  color?: string;
  spark?: [number, number][];
  sparkMax?: number;
  loading?: boolean;
  className?: string;
  description?: string;
  onClick?: () => void;
}

export function StatPanel({ title, value, display, unit, sub, icon: Icon, thresholds, invert, color, spark, sparkMax, loading, className, description, onClick }: StatProps) {
  const fmt = formatterFor(unit);
  const c = color ?? (thresholds ? thresholdColor(value, thresholds, invert) : SEMANTIC.info);
  const Comp = onClick ? "button" : "section";
  return (
    <Comp
      onClick={onClick}
      className={cn("panel relative flex min-w-0 flex-col overflow-hidden p-3.5 text-left", spark && spark.length > 1 && "pb-9", onClick && "transition-colors hover:border-border-strong", className)}
      title={description}
    >
      <div className="flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
        {Icon && <Icon className="h-3.5 w-3.5" />}
        <span className="truncate">{title}</span>
      </div>
      {loading && value === undefined && display === undefined ? (
        <Skeleton className="mt-2 h-8 w-24" />
      ) : (
        <div
          className={cn(
            "relative z-10 mt-1.5 truncate font-semibold leading-tight tabular-nums",
            // Long values (e.g. "4.98 Kb/s") shrink instead of being truncated.
            (typeof display === "string" ? display : display === undefined && value !== undefined ? fmt(value) : "").length > 8 ? "text-xl" : "text-[26px]",
          )}
          style={{ color: thresholds || color ? c : undefined }}
          title={typeof display === "string" ? display : value !== undefined ? fmt(value) : undefined}
        >
          {display ?? (value === undefined ? "—" : fmt(value))}
        </div>
      )}
      {sub && <div className="relative z-10 mt-0.5 truncate text-xs text-muted-foreground">{sub}</div>}
      {spark && spark.length > 1 && (
        <div className="pointer-events-none absolute inset-x-0 bottom-0 h-8 opacity-90">
          <Sparkline points={spark} color={c} height={32} width="100%" max={sparkMax} />
        </div>
      )}
    </Comp>
  );
}

/** Stat panel backed by a MetricsQL query (value = last point, sparkline = range). */
export function MetricStat({ query, title, unit, thresholds, sub, icon, invert, color, sparkMax, description, transform }: Omit<StatProps, "value" | "spark" | "loading"> & { query: string; transform?: (v: number) => number }) {
  const q = useMetricQuery(query);
  const series = q.data?.series;
  const raw = lastValue(series);
  const value = raw === undefined ? undefined : transform ? transform(raw) : raw;
  const spark = useMemo(() => (series?.[0]?.points ?? []).map(([t, v]) => [t, transform ? transform(v) : v] as [number, number]), [series, transform]);
  return (
    <StatPanel
      title={title}
      value={value}
      unit={unit}
      thresholds={thresholds}
      invert={invert}
      sub={sub}
      icon={icon}
      color={color}
      spark={spark}
      sparkMax={sparkMax}
      loading={q.isLoading}
      description={description}
    />
  );
}

// ── Metric (time-series) panel ───────────────────────────────────────────

export interface QuerySpec {
  query: string;
  /** Fixed series name or a function of the labels. */
  name?: string | ((labels: Record<string, string>) => string);
}

/** Runs up to four queries and merges them into one chart. */
export function MetricPanel({
  title,
  description,
  icon,
  queries,
  height = 220,
  className,
  actions,
  ...chart
}: {
  title: string;
  description?: string;
  icon?: React.ComponentType<{ className?: string }>;
  queries: QuerySpec[];
  height?: number;
  className?: string;
  actions?: React.ReactNode;
} & Omit<TimeSeriesChartProps, "series" | "height" | "name">) {
  const q0 = useMetricQuery(queries[0]?.query ?? "");
  const q1 = useMetricQuery(queries[1]?.query ?? "", undefined, { enabled: !!queries[1] });
  const q2 = useMetricQuery(queries[2]?.query ?? "", undefined, { enabled: !!queries[2] });
  const q3 = useMetricQuery(queries[3]?.query ?? "", undefined, { enabled: !!queries[3] });
  const results = [q0, q1, q2, q3].slice(0, queries.length);
  const series = useMemo(() => {
    const out: MetricSeries[] = [];
    results.forEach((r, i) => {
      const spec = queries[i];
      for (const s of r.data?.series ?? []) {
        const n = typeof spec.name === "function" ? spec.name(s.labels) : spec.name;
        out.push(n ? { labels: { __name: n }, points: s.points } : s);
      }
    });
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q0.data, q1.data, q2.data, q3.data, queries.length]);
  const error = results.find((r) => r.error)?.error;
  const loading = results.some((r) => r.isLoading);
  return (
    <Panel title={title} description={description} icon={icon} className={className} error={error} loading={results.some((r) => r.isFetching)} actions={actions}>
      {loading && !series.length ? (
        <div style={{ height }}>
          <Skeleton className="h-full w-full" />
        </div>
      ) : (
        <TimeSeriesChart series={series} height={height} name={(l) => l.__name ?? defaultName(l)} {...chart} />
      )}
    </Panel>
  );
}

const NOISE = new Set(["observepilot_organization_id", "observepilot_project_id", "observepilot_agent_id", "observepilot_server_id", "host_id", "deployment_environment", "observepilot_agent_mode", "observepilot_agent_version", "host_arch", "os_type", "os_version", "observepilot_resource_type", "observepilot_resource_id"]);

/** Readable series name: drop tenant / host bookkeeping labels. */
export function defaultName(labels: Record<string, string>): string {
  const keys = Object.keys(labels).filter((k) => !NOISE.has(k) && k !== "__name__");
  if (!keys.length) return labels.__name__ ?? "value";
  if (keys.length === 1) return labels[keys[0]];
  return keys
    .sort()
    .map((k) => labels[k])
    .join(" · ");
}

/** Gauge inside a panel, backed by a query. */
export function MetricGauge({ title, query, unit = "percent", thresholds, description, sub, max }: { title: string; query: string; unit?: Unit | Formatter; thresholds?: Thresholds; description?: string; sub?: React.ReactNode; max?: number }) {
  const q = useMetricQuery(query);
  return (
    <Panel title={title} description={description} error={q.error}>
      <Gauge value={lastValue(q.data?.series)} unit={unit} thresholds={thresholds} max={max} height={140} />
      {sub && <div className="-mt-3 text-center text-xs text-muted-foreground">{sub}</div>}
    </Panel>
  );
}
