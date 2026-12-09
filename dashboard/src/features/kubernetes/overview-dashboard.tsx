"use client";

// Grafana-style Kubernetes dashboard (in the spirit of the kubernetes-mixin
// "Compute Resources" dashboards). Every query follows the template
// variables; state metrics are de-duplicated with max by (…) so two agents
// reporting the same cluster never double-count.

import { useMemo } from "react";
import { Activity, AlertTriangle, Boxes, Cpu, Gauge as GaugeIcon, Layers, MemoryStick, Server, ShipWheel, SquareStack, Zap } from "lucide-react";
import { DashboardRow } from "@/components/layouts/app-shell";
import { MetricPanel, Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Gauge, Meter, SeriesHeatmap, type Thresholds } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Badge, Skeleton } from "@/components/ui";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { lastByLabel, lastValue } from "@/lib/metrics";
import { formatterFor, type Unit } from "@/lib/units";
import { useTimeRange } from "@/lib/ui-state";
import { cn, formatBytes, formatNumber } from "@/lib/utils";
import type { MetricSeries } from "@/types/api";
import { sel, useK8s, type K8sVars } from "./context";

const POD = "k8s_namespace_name, k8s_pod_name";
const CTR = "k8s_namespace_name, k8s_pod_name, k8s_container_name";
const NODE = "k8s_node_name";
const NS = "k8s_namespace_name";
const G = "k8s";

/** All MetricsQL expressions of the dashboard for the given variables. */
function buildQueries(v: K8sVars, rangeS: number) {
  const all = sel(v, ["cluster", "node", "namespace"]); // pod / container metrics
  const cn = sel(v, ["cluster", "node"]); // node metrics
  const cns = sel(v, ["cluster", "namespace"]); // workload metrics
  const win = `${Math.max(300, Math.round(rangeS))}s`;
  const running = `(max by (${POD}) (k8s_pod_phase${all}) == 2)`;
  const ctrRunning = (m: string) => `(max by (${CTR}) (${m}${all}) and on (${POD}) ${running})`;
  const nsFiltered = v.namespaces.length > 0;
  const cpuUsed = nsFiltered ? `sum(max by (${POD}) (k8s_pod_cpu_usage${all}))` : `sum(max by (${NODE}) (k8s_node_cpu_usage${cn}))`;
  const memUsed = nsFiltered ? `sum(max by (${POD}) (k8s_pod_memory_working_set${all}))` : `sum(max by (${NODE}) (k8s_node_memory_working_set${cn}))`;
  const cpuAlloc = `sum(max by (${NODE}) (k8s_node_cpu_allocatable${cn}))`;
  const memAlloc = `sum(max by (${NODE}) (k8s_node_memory_allocatable${cn}))`;
  const phase = (n: number) => `count(max by (${POD}) (k8s_pod_phase${all}) == ${n}) or vector(0)`;
  return {
    all,
    cn,
    cns,
    win,
    running,
    // summary
    nodesReady: `sum(max by (${NODE}) (k8s_node_ready${cn}))`,
    nodesTotal: `count(max by (${NODE}) (k8s_node_ready${cn}))`,
    podsRunning: phase(2),
    podsPending: phase(1),
    podsFailed: phase(4),
    podsSucceeded: phase(3),
    podsTotal: `count(max by (${POD}) (k8s_pod_phase${all}))`,
    podsNotReady: `count(max by (${POD}) (k8s_pod_ready${all}) == 0 and on (${POD}) ${running}) or vector(0)`,
    deploysOk: `count(max by (k8s_namespace_name, k8s_deployment_name) (k8s_deployment_rollout_complete${cns}) == 1) or vector(0)`,
    deploysTotal: `count(max by (k8s_namespace_name, k8s_deployment_name) (k8s_deployment_rollout_complete${cns}))`,
    restarts: `sum(max by (${CTR}) (increase(k8s_container_restarts${all}[${win}]))) or vector(0)`,
    jobsFailed: `count(max by (k8s_namespace_name, k8s_job_name) (k8s_job_failed${cns}) > 0) or vector(0)`,
    containers: `count(max by (${CTR}) (k8s_container_state${sel(v, ["cluster", "node", "namespace"], ['state="running"'])}))`,
    waiting: `count(max by (${CTR}) (k8s_container_state${sel(v, ["cluster", "node", "namespace"], ['state="waiting"'])})) or vector(0)`,
    // capacity
    cpuUsed,
    memUsed,
    cpuAlloc,
    memAlloc,
    cpuCap: `sum(max by (${NODE}) (k8s_node_cpu_capacity${cn}))`,
    memCap: `sum(max by (${NODE}) (k8s_node_memory_capacity${cn}))`,
    cpuReq: `sum(${ctrRunning("k8s_container_cpu_request")})`,
    cpuLim: `sum(${ctrRunning("k8s_container_cpu_limit")})`,
    memReq: `sum(${ctrRunning("k8s_container_memory_request")})`,
    memLim: `sum(${ctrRunning("k8s_container_memory_limit")})`,
  };
}

type Q = ReturnType<typeof buildQueries>;

export function OverviewDashboard() {
  const { vars } = useK8s();
  const { rangeSeconds } = useTimeRange();
  const q = useMemo(() => buildQueries(vars, rangeSeconds), [vars, rangeSeconds]);
  return (
    <div>
      <SummaryRow q={q} />
      <CapacityRow q={q} />
      <NodesRow q={q} />
      <NamespacesRow q={q} />
      <PodsRow q={q} />
      <WorkloadsRow q={q} />
    </div>
  );
}

// ── Building blocks ─────────────────────────────────────────────────────

function useLast(query: string) {
  const r = useMetricQuery(query);
  return { value: lastValue(r.data?.series), loading: r.isLoading, error: r.error, series: r.data?.series };
}

function QueryStat({
  title,
  query,
  den,
  unit = "count",
  icon,
  color,
  thresholds,
  invert,
  sub,
  description,
}: {
  title: string;
  query: string;
  den?: string;
  unit?: Unit;
  icon?: React.ComponentType<{ className?: string }>;
  color?: (v?: number, d?: number) => string | undefined;
  thresholds?: Thresholds;
  invert?: boolean;
  sub?: React.ReactNode;
  description?: string;
}) {
  const n = useMetricQuery(query);
  const d = useMetricQuery(den ?? "", undefined, { enabled: !!den });
  const v = lastValue(n.data?.series);
  const dv = lastValue(d.data?.series);
  const fmt = formatterFor(unit);
  const spark = n.data?.series?.[0]?.points;
  return (
    <StatPanel
      title={title}
      icon={icon}
      loading={n.isLoading}
      value={den ? (dv ? (v ?? 0) / dv : undefined) : v}
      display={den ? (v === undefined && dv === undefined ? undefined : `${fmt(v ?? 0)} / ${fmt(dv ?? 0)}`) : undefined}
      unit={unit}
      thresholds={thresholds}
      invert={invert}
      color={color?.(v, dv)}
      spark={spark}
      sub={sub}
      description={description}
    />
  );
}

/** Gauge of num / den (fraction), with a dynamic max for over-commitment. */
function RatioGauge({ title, num, den, unit, description, thresholds }: { title: string; num: string; den: string; unit: Unit; description?: string; thresholds?: Thresholds }) {
  const a = useLast(num);
  const b = useLast(den);
  const ratio = a.value !== undefined && b.value ? a.value / b.value : undefined;
  const fmt = formatterFor(unit);
  // Thresholds are absolute ratios (1 = 100%); the gauge expects fractions of its scale.
  const abs = thresholds ?? { warn: 0.75, crit: 0.9 };
  const max = Math.max(1, Math.ceil((ratio ?? 0) * 4) / 4);
  return (
    <Panel title={title} description={description} error={a.error || b.error}>
      {a.loading || b.loading ? (
        <Skeleton className="h-[140px]" />
      ) : ratio === undefined ? (
        <NoData height={140} />
      ) : (
        <>
          <Gauge value={ratio} max={max} unit="percent" thresholds={{ warn: abs.warn / max, crit: abs.crit / max }} height={140} />
          <div className="-mt-3 text-center text-xs text-muted-foreground">
            {fmt(a.value ?? 0)} of {fmt(b.value ?? 0)}
          </div>
        </>
      )}
    </Panel>
  );
}

function NoData({ height = 120, text = "No data" }: { height?: number; text?: string }) {
  return (
    <div style={{ height }} className="flex items-center justify-center text-xs text-muted-foreground">
      {text}
    </div>
  );
}

const cores: Unit = "cores";

// ── Rows ────────────────────────────────────────────────────────────────

function SummaryRow({ q }: { q: Q }) {
  return (
    <DashboardRow title="Cluster summary" icon={ShipWheel}>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-8">
        <QueryStat title="Nodes ready" icon={Server} query={q.nodesReady} den={q.nodesTotal} thresholds={{ warn: 0.999, crit: 0.8 }} invert />
        <QueryStat title="Pods running" icon={Boxes} query={q.podsRunning} den={q.podsTotal} color={() => SEMANTIC.ok} />
        <QueryStat title="Pending" query={q.podsPending} color={(v) => (v ? SEMANTIC.warn : SEMANTIC.ok)} sub="pods waiting to run" />
        <QueryStat title="Failed" query={q.podsFailed} color={(v) => (v ? SEMANTIC.crit : SEMANTIC.ok)} sub="pods in Failed phase" />
        <QueryStat title="Not ready" query={q.podsNotReady} color={(v) => (v ? SEMANTIC.warn : SEMANTIC.ok)} sub="running but not Ready" />
        <QueryStat title="Deployments" icon={Layers} query={q.deploysOk} den={q.deploysTotal} thresholds={{ warn: 0.999, crit: 0.8 }} invert sub="rolled out & available" />
        <QueryStat title="Restarts" icon={Zap} query={q.restarts} color={(v) => (v ? SEMANTIC.warn : SEMANTIC.ok)} sub="containers, selected range" />
        <QueryStat title="Waiting containers" icon={AlertTriangle} query={q.waiting} color={(v) => (v ? SEMANTIC.crit : SEMANTIC.ok)} sub={<span>CrashLoop / ImagePull / …</span>} />
      </div>
      <div className="mt-3 grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-6">
        <QueryStat title="Running containers" query={q.containers} color={() => SEMANTIC.info} />
        <QueryStat title="Succeeded pods" query={q.podsSucceeded} color={() => SEMANTIC.info} sub="completed jobs" />
        <QueryStat title="Failed jobs" query={q.jobsFailed} color={(v) => (v ? SEMANTIC.crit : SEMANTIC.ok)} />
        <QueryStat title="CPU allocatable" icon={Cpu} query={q.cpuAlloc} unit={cores} color={() => SEMANTIC.info} />
        <QueryStat title="Memory allocatable" icon={MemoryStick} query={q.memAlloc} unit="bytes" color={() => SEMANTIC.info} />
        <PhaseDonutStat q={q} />
      </div>
    </DashboardRow>
  );
}

function PhaseDonutStat({ q }: { q: Q }) {
  const r = useLast(q.podsRunning).value ?? 0;
  const p = useLast(q.podsPending).value ?? 0;
  const f = useLast(q.podsFailed).value ?? 0;
  const s = useLast(q.podsSucceeded).value ?? 0;
  const total = r + p + f + s;
  const seg = [
    { n: "Running", v: r, c: SEMANTIC.ok },
    { n: "Pending", v: p, c: SEMANTIC.warn },
    { n: "Failed", v: f, c: SEMANTIC.crit },
    { n: "Succeeded", v: s, c: SEMANTIC.info },
  ];
  return (
    <section className="panel p-3.5">
      <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Pod phases</div>
      <div className="mt-2.5 flex h-2.5 overflow-hidden rounded-full bg-muted">
        {total > 0 && seg.map((x) => x.v > 0 && <div key={x.n} title={`${x.n}: ${x.v}`} style={{ width: `${(x.v / total) * 100}%`, background: x.c }} />)}
      </div>
      <div className="mt-2 grid grid-cols-2 gap-x-2 gap-y-0.5 text-[11px]">
        {seg.map((x) => (
          <span key={x.n} className="flex items-center gap-1.5 text-muted-foreground">
            <span className="h-2 w-2 rounded-sm" style={{ background: x.c }} />
            {x.n} <span className="ml-auto font-medium tabular-nums text-foreground">{x.v}</span>
          </span>
        ))}
      </div>
    </section>
  );
}

function CapacityRow({ q }: { q: Q }) {
  return (
    <DashboardRow title="CPU & memory capacity" icon={GaugeIcon}>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-6">
        <RatioGauge title="CPU utilisation" num={q.cpuUsed} den={q.cpuAlloc} unit={cores} description="Current CPU usage of the selection divided by allocatable node CPU." />
        <RatioGauge title="CPU requests commitment" num={q.cpuReq} den={q.cpuAlloc} unit={cores} description="Sum of CPU requests of running containers ÷ allocatable. Above 100% new pods cannot be scheduled." />
        <RatioGauge title="CPU limits commitment" num={q.cpuLim} den={q.cpuAlloc} unit={cores} thresholds={{ warn: 1, crit: 1.5 }} description="Sum of CPU limits ÷ allocatable (over-commitment is normal up to a point)." />
        <RatioGauge title="Memory utilisation" num={q.memUsed} den={q.memAlloc} unit="bytes" description="Working set ÷ allocatable node memory." />
        <RatioGauge title="Memory requests commitment" num={q.memReq} den={q.memAlloc} unit="bytes" description="Sum of memory requests of running containers ÷ allocatable." />
        <RatioGauge title="Memory limits commitment" num={q.memLim} den={q.memAlloc} unit="bytes" thresholds={{ warn: 1, crit: 1.5 }} description="Sum of memory limits ÷ allocatable. Over 100% means OOM kills are possible under load." />
      </div>
      <div className="mt-3 grid gap-3 xl:grid-cols-2">
        <MetricPanel
          title="CPU: usage vs requests vs limits vs allocatable"
          queries={[
            { query: q.cpuUsed, name: "usage" },
            { query: q.cpuReq, name: "requests" },
            { query: q.cpuLim, name: "limits" },
            { query: q.cpuAlloc, name: "allocatable" },
          ]}
          unit={cores}
          min={0}
          area={false}
          legend="table"
          group={G}
        />
        <MetricPanel
          title="Memory: usage vs requests vs limits vs allocatable"
          queries={[
            { query: q.memUsed, name: "working set" },
            { query: q.memReq, name: "requests" },
            { query: q.memLim, name: "limits" },
            { query: q.memAlloc, name: "allocatable" },
          ]}
          unit="bytes"
          min={0}
          area={false}
          legend="table"
          group={G}
        />
      </div>
    </DashboardRow>
  );
}

function NodesRow({ q }: { q: Q }) {
  const node = (l: Record<string, string>) => l.k8s_node_name ?? "node";
  return (
    <DashboardRow title="Nodes" icon={Server}>
      <div className="grid gap-3 xl:grid-cols-3">
        <MetricPanel
          title="Node CPU usage (cores)"
          queries={[
            { query: `max by (${NODE}) (k8s_node_cpu_usage${q.cn})`, name: (l) => `${node(l)} used` },
            { query: `max by (${NODE}) (k8s_node_cpu_allocatable${q.cn})`, name: (l) => `${node(l)} allocatable` },
          ]}
          unit={cores}
          min={0}
          area={false}
          group={G}
        />
        <MetricPanel
          title="Node memory (working set)"
          queries={[
            { query: `max by (${NODE}) (k8s_node_memory_working_set${q.cn})`, name: (l) => `${node(l)} working set` },
            { query: `max by (${NODE}) (k8s_node_memory_usage${q.cn})`, name: (l) => `${node(l)} usage (incl. cache)` },
            { query: `max by (${NODE}) (k8s_node_memory_allocatable${q.cn})`, name: (l) => `${node(l)} allocatable` },
          ]}
          unit="bytes"
          min={0}
          area={false}
          group={G}
        />
        <MetricPanel
          title="Node filesystem usage"
          queries={[{ query: `max by (${NODE}) (k8s_node_filesystem_usage${q.cn}) / max by (${NODE}) (k8s_node_filesystem_capacity${q.cn})`, name: node }]}
          unit="percent"
          min={0}
          max={1}
          thresholds={[
            { value: 0.85, color: SEMANTIC.warn, label: "85%" },
            { value: 0.95, color: SEMANTIC.crit, label: "95%" },
          ]}
          group={G}
        />
        <MetricPanel
          title="Node network traffic"
          description="Receive (positive) and transmit rate per node from the kubelet."
          queries={[
            { query: `sum by (${NODE}) (rate(k8s_node_network_io${mergeSel(q.cn, 'direction="receive"')}[2m]))`, name: (l) => `${node(l)} rx` },
            { query: `sum by (${NODE}) (rate(k8s_node_network_io${mergeSel(q.cn, 'direction="transmit"')}[2m]))`, name: (l) => `${node(l)} tx` },
          ]}
          unit="bytesRate"
          min={0}
          group={G}
        />
        <HeatmapPanel title="Node CPU utilisation heatmap" query={`max by (${NODE}) (k8s_node_cpu_usage${q.cn}) / on (${NODE}) max by (${NODE}) (k8s_node_cpu_allocatable${q.cn})`} label={NODE} />
        <PodsPerNode q={q} />
      </div>
      <div className="mt-3">
        <NodeConditions q={q} />
      </div>
    </DashboardRow>
  );
}

/** Adds a matcher to an existing `{…}` selector (or creates one). */
function mergeSel(selector: string, m: string): string {
  if (!selector) return `{${m}}`;
  return `${selector.slice(0, -1)},${m}}`;
}

function HeatmapPanel({ title, query, label, unit = "percent", max = 1 }: { title: string; query: string; label: string; unit?: Unit; max?: number }) {
  const r = useMetricQuery(query);
  return (
    <Panel title={title} error={r.error} loading={r.isFetching}>
      {r.isLoading ? <Skeleton className="h-[220px]" /> : <SeriesHeatmap series={r.data?.series ?? []} label={label} unit={unit} max={max} height={220} />}
    </Panel>
  );
}

function PodsPerNode({ q }: { q: Q }) {
  const pods = useMetricQuery(`count by (${NODE}) (max by (${NODE}, ${POD}) (k8s_pod_phase${q.all}) == 2)`);
  const cap = useMetricQuery(`max by (${NODE}) (k8s_node_pods_capacity${q.cn})`);
  const p = lastByLabel(pods.data?.series, NODE);
  const c = lastByLabel(cap.data?.series, NODE);
  const items = Object.keys({ ...c, ...p })
    .sort()
    .map((n) => ({ name: n, value: c[n] ? (p[n] ?? 0) / c[n] : 0, sub: `${p[n] ?? 0} / ${c[n] ?? "?"} pods` }));
  return (
    <Panel title="Running pods vs node pod capacity" error={pods.error || cap.error}>
      {pods.isLoading ? <Skeleton className="h-40" /> : <BarGauge items={items} unit="percent" max={1} thresholds={{ warn: 0.8, crit: 0.95 }} />}
    </Panel>
  );
}

const CONDITION_GOOD: Record<string, number> = { Ready: 1 };

function NodeConditions({ q }: { q: Q }) {
  const r = useMetricQuery(`max by (${NODE}, condition) (k8s_node_condition${q.cn})`);
  const rows = useMemo(() => {
    const m = new Map<string, Record<string, number>>();
    for (const s of r.data?.series ?? []) {
      const n = s.labels.k8s_node_name;
      const c = s.labels.condition;
      const v = s.points.at(-1)?.[1];
      if (!n || !c || v === undefined) continue;
      m.set(n, { ...(m.get(n) ?? {}), [c]: v });
    }
    return Array.from(m.entries()).sort(([a], [b]) => a.localeCompare(b));
  }, [r.data]);
  const conds = Array.from(new Set(rows.flatMap(([, c]) => Object.keys(c)))).sort((a, b) => (a === "Ready" ? -1 : b === "Ready" ? 1 : a.localeCompare(b)));
  return (
    <Panel title="Node conditions" icon={Activity} error={r.error} description="Green = healthy. Pressure conditions (memory / disk / PID) turn red when true.">
      {r.isLoading ? (
        <Skeleton className="h-24" />
      ) : !rows.length ? (
        <NoData height={80} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-xs">
            <thead>
              <tr className="text-left text-muted-foreground">
                <th className="py-1.5 pr-3 font-medium">Node</th>
                {conds.map((c) => (
                  <th key={c} className="px-2 py-1.5 font-medium">
                    {c}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map(([n, c]) => (
                <tr key={n} className="border-t border-border">
                  <td className="py-1.5 pr-3 font-medium">{n}</td>
                  {conds.map((k) => {
                    const v = c[k];
                    const good = v === undefined ? undefined : (CONDITION_GOOD[k] ?? 0) === v;
                    return (
                      <td key={k} className="px-2 py-1.5">
                        {v === undefined ? <span className="text-muted-foreground">—</span> : <Badge tone={good ? "success" : "danger"}>{v === 1 ? "True" : "False"}</Badge>}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

function NamespacesRow({ q }: { q: Q }) {
  const ns = (l: Record<string, string>) => l.k8s_namespace_name ?? "—";
  return (
    <DashboardRow title="Namespaces" icon={SquareStack}>
      <div className="grid gap-3 xl:grid-cols-3">
        <MetricPanel title="CPU usage by namespace" queries={[{ query: `sum by (${NS}) (max by (${POD}) (k8s_pod_cpu_usage${q.all}))`, name: ns }]} unit={cores} stacked min={0} group={G} />
        <MetricPanel title="Memory usage by namespace" queries={[{ query: `sum by (${NS}) (max by (${POD}) (k8s_pod_memory_working_set${q.all}))`, name: ns }]} unit="bytes" stacked min={0} group={G} />
        <MetricPanel title="Running pods by namespace" queries={[{ query: `count by (${NS}) (max by (${POD}) (k8s_pod_phase${q.all}) == 2)`, name: ns }]} unit="count" stacked min={0} type="bar" group={G} />
      </div>
      <div className="mt-3">
        <NamespaceQuota q={q} />
      </div>
    </DashboardRow>
  );
}

/** Kubernetes-mixin style "CPU / memory quota" table per namespace. */
function NamespaceQuota({ q }: { q: Q }) {
  const by = (m: string, run = true) => `sum by (${NS}) (${run ? `max by (${CTR}) (${m}${q.all}) and on (${POD}) ${q.running}` : `max by (${POD}) (${m}${q.all})`})`;
  const cpuU = useMetricQuery(by("k8s_pod_cpu_usage", false));
  const cpuR = useMetricQuery(by("k8s_container_cpu_request"));
  const cpuL = useMetricQuery(by("k8s_container_cpu_limit"));
  const memU = useMetricQuery(by("k8s_pod_memory_working_set", false));
  const memR = useMetricQuery(by("k8s_container_memory_request"));
  const memL = useMetricQuery(by("k8s_container_memory_limit"));
  const pods = useMetricQuery(`count by (${NS}) (max by (${POD}) (k8s_pod_phase${q.all}) == 2)`);
  const all = [cpuU, cpuR, cpuL, memU, memR, memL, pods];
  const L = (r: typeof cpuU) => lastByLabel(r.data?.series, NS);
  const [a, b, c, d, e, f, g] = all.map(L);
  const names = Array.from(new Set(all.flatMap((r) => Object.keys(L(r))))).sort();
  const cores = formatterFor("cores");
  const pct = (x?: number, y?: number) => (x !== undefined && y ? x / y : undefined);
  return (
    <Panel title="Quota by namespace (usage vs requests / limits)" icon={GaugeIcon} loading={all.some((r) => r.isFetching)} error={all.find((r) => r.error)?.error}>
      {all.some((r) => r.isLoading) ? (
        <Skeleton className="h-32" />
      ) : !names.length ? (
        <NoData height={80} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-xs">
            <thead>
              <tr className="text-left text-muted-foreground">
                {["Namespace", "Pods", "CPU usage", "CPU requests", "% of req.", "CPU limits", "% of lim.", "Mem usage", "Mem requests", "% of req.", "Mem limits", "% of lim."].map((h, i) => (
                  <th key={i} className="px-2 py-1.5 font-medium">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {names.map((n) => (
                <tr key={n} className="border-t border-border tabular-nums">
                  <td className="px-2 py-1.5 font-medium">{n}</td>
                  <td className="px-2 py-1.5">{g[n] ?? 0}</td>
                  <td className="px-2 py-1.5">{a[n] !== undefined ? cores(a[n]) : "—"}</td>
                  <td className="px-2 py-1.5">{b[n] !== undefined ? cores(b[n]) : "—"}</td>
                  <td className="w-28 px-2 py-1.5">
                    <Meter value={pct(a[n], b[n])} thresholds={{ warn: 0.8, crit: 1 }} />
                  </td>
                  <td className="px-2 py-1.5">{c[n] !== undefined ? cores(c[n]) : "—"}</td>
                  <td className="w-28 px-2 py-1.5">
                    <Meter value={pct(a[n], c[n])} thresholds={{ warn: 0.8, crit: 0.95 }} />
                  </td>
                  <td className="px-2 py-1.5">{formatBytes(d[n])}</td>
                  <td className="px-2 py-1.5">{formatBytes(e[n])}</td>
                  <td className="w-28 px-2 py-1.5">
                    <Meter value={pct(d[n], e[n])} thresholds={{ warn: 0.8, crit: 1 }} />
                  </td>
                  <td className="px-2 py-1.5">{formatBytes(f[n])}</td>
                  <td className="w-28 px-2 py-1.5">
                    <Meter value={pct(d[n], f[n])} thresholds={{ warn: 0.8, crit: 0.95 }} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

function PodsRow({ q }: { q: Q }) {
  const pod = (l: Record<string, string>) => `${l.k8s_namespace_name}/${l.k8s_pod_name}`;
  const ctr = (l: Record<string, string>) => `${l.k8s_namespace_name}/${l.k8s_pod_name}/${l.k8s_container_name}`;
  const ctrMax = (m: string) => `max by (${CTR}) (${m}${q.all})`;
  return (
    <DashboardRow title="Pods & containers" icon={Boxes}>
      <div className="grid gap-3 xl:grid-cols-2">
        <MetricPanel title="Top 10 pods by CPU" queries={[{ query: `topk(10, max by (${POD}) (k8s_pod_cpu_usage${q.all}))`, name: pod }]} unit={cores} min={0} legend="table" group={G} />
        <MetricPanel title="Top 10 pods by memory (working set)" queries={[{ query: `topk(10, max by (${POD}) (k8s_pod_memory_working_set${q.all}))`, name: pod }]} unit="bytes" min={0} legend="table" group={G} />
        <MetricPanel
          title="Top 10 pods by network receive"
          queries={[{ query: `topk(10, sum by (${POD}) (rate(k8s_pod_network_io${mergeSel(q.all, 'direction="receive"')}[2m])))`, name: pod }]}
          unit="bytesRate"
          min={0}
          legend="table"
          group={G}
        />
        <MetricPanel
          title="Top 10 pods by network transmit"
          queries={[{ query: `topk(10, sum by (${POD}) (rate(k8s_pod_network_io${mergeSel(q.all, 'direction="transmit"')}[2m])))`, name: pod }]}
          unit="bytesRate"
          min={0}
          legend="table"
          group={G}
        />
        <MetricPanel
          title="Container CPU usage vs request"
          description="Usage ÷ CPU request of the 10 busiest containers. Above 100% the container uses more than it reserved."
          queries={[{ query: `topk(10, ${ctrMax("k8s_container_cpu_usage")} / on (${CTR}) ${ctrMax("k8s_container_cpu_request")})`, name: ctr }]}
          unit="percent"
          min={0}
          legend="table"
          thresholds={[{ value: 1, color: SEMANTIC.warn, label: "request" }]}
          group={G}
        />
        <MetricPanel
          title="Container memory vs limit (OOM risk)"
          description="Working set ÷ memory limit. Containers close to 100% are OOM-killed under pressure."
          queries={[{ query: `topk(10, ${ctrMax("k8s_container_memory_working_set")} / on (${CTR}) ${ctrMax("k8s_container_memory_limit")})`, name: ctr }]}
          unit="percent"
          min={0}
          legend="table"
          thresholds={[
            { value: 0.9, color: SEMANTIC.warn, label: "90%" },
            { value: 1, color: SEMANTIC.crit, label: "limit" },
          ]}
          group={G}
        />
        <MetricPanel
          title="Container restarts"
          description="Restarts per container in 15-minute windows — crash loops stand out immediately."
          queries={[{ query: `topk(10, max by (${CTR}) (increase(k8s_container_restarts${q.all}[15m]))) > 0`, name: ctr }]}
          unit="count"
          min={0}
          type="bar"
          group={G}
        />
        <HeatmapPanel title="Namespace CPU share heatmap" query={`sum by (${NS}) (max by (${POD}) (k8s_pod_cpu_usage${q.all})) / scalar(${q.cpuAlloc})`} label={NS} />
      </div>
      <div className="mt-3">
        <WaitingContainers q={q} />
      </div>
    </DashboardRow>
  );
}

function WaitingContainers({ q }: { q: Q }) {
  const r = useMetricQuery(`max by (${CTR}, reason) (k8s_container_state${mergeSel(q.all, 'state="waiting"')})`);
  const rows = (r.data?.series ?? []).filter((s) => (s.points.at(-1)?.[1] ?? 0) > 0 && (s.points.at(-1)?.[0] ?? 0) >= (latest(r.data?.series) ?? 0) - 120);
  return (
    <Panel title="Containers not running (waiting)" icon={AlertTriangle} error={r.error}>
      {r.isLoading ? (
        <Skeleton className="h-16" />
      ) : !rows.length ? (
        <NoData height={60} text="All containers are running" />
      ) : (
        <div className="space-y-1">
          {rows.map((s, i) => (
            <div key={i} className="flex flex-wrap items-center gap-2 text-xs">
              <Badge tone={/CrashLoop|Err|BackOff|OOM/i.test(s.labels.reason ?? "") ? "danger" : "warning"}>{s.labels.reason || "Waiting"}</Badge>
              <span className="font-mono">
                {s.labels.k8s_namespace_name}/{s.labels.k8s_pod_name}
              </span>
              <span className="text-muted-foreground">container {s.labels.k8s_container_name}</span>
            </div>
          ))}
        </div>
      )}
    </Panel>
  );
}

function latest(series?: MetricSeries[]): number | undefined {
  let t: number | undefined;
  for (const s of series ?? []) {
    const p = s.points.at(-1);
    if (p && (t === undefined || p[0] > t)) t = p[0];
  }
  return t;
}

function WorkloadsRow({ q }: { q: Q }) {
  const dep = (l: Record<string, string>) => `${l.k8s_namespace_name}/${l.k8s_deployment_name}`;
  return (
    <DashboardRow title="Workloads" icon={Layers}>
      <div className="grid gap-3 xl:grid-cols-2">
        <MetricPanel
          title="Unavailable deployment replicas"
          description="Desired − available replicas per deployment (only deployments missing replicas are shown)."
          queries={[
            {
              query: `(max by (k8s_namespace_name, k8s_deployment_name) (k8s_deployment_desired${q.cns}) - max by (k8s_namespace_name, k8s_deployment_name) (k8s_deployment_available${q.cns})) > 0`,
              name: dep,
            },
          ]}
          unit="count"
          min={0}
          type="bar"
          group={G}
          emptyText="All deployments have their desired replicas"
        />
        <MetricPanel
          title="Job pods"
          queries={[
            { query: `sum(max by (k8s_namespace_name, k8s_job_name) (k8s_job_active${q.cns}))`, name: "active" },
            { query: `sum(max by (k8s_namespace_name, k8s_job_name) (k8s_job_succeeded${q.cns}))`, name: "succeeded" },
            { query: `sum(max by (k8s_namespace_name, k8s_job_name) (k8s_job_failed${q.cns}))`, name: "failed" },
          ]}
          colors={{ active: SEMANTIC.info, succeeded: SEMANTIC.ok, failed: SEMANTIC.crit }}
          unit="count"
          min={0}
          group={G}
        />
      </div>
      <div className="mt-3 grid gap-3 xl:grid-cols-2">
        <WorkloadTable title="Deployments" kind="deployment" fields={["desired", "available", "ready", "updated", "rollout_complete"]} q={q} />
        <WorkloadTable title="StatefulSets" kind="statefulset" fields={["desired", "ready", "updated"]} q={q} />
        <WorkloadTable title="DaemonSets" kind="daemonset" fields={["desired", "ready", "available"]} q={q} />
        <WorkloadTable title="Jobs" kind="job" fields={["active", "succeeded", "failed"]} q={q} />
      </div>
    </DashboardRow>
  );
}

/** Table of workload state metrics (k8s_<kind>_<field>) keyed by namespace/name. */
function WorkloadTable({ title, kind, fields, q }: { title: string; kind: string; fields: string[]; q: Q }) {
  const key = `k8s_${kind}_name`;
  const f0 = useMetricQuery(`max by (k8s_namespace_name, ${key}) (k8s_${kind}_${fields[0]}${q.cns})`);
  const f1 = useMetricQuery(`max by (k8s_namespace_name, ${key}) (k8s_${kind}_${fields[1]}${q.cns})`, undefined, { enabled: !!fields[1] });
  const f2 = useMetricQuery(`max by (k8s_namespace_name, ${key}) (k8s_${kind}_${fields[2]}${q.cns})`, undefined, { enabled: !!fields[2] });
  const f3 = useMetricQuery(`max by (k8s_namespace_name, ${key}) (k8s_${kind}_${fields[3] ?? fields[0]}${q.cns})`, undefined, { enabled: !!fields[3] });
  const f4 = useMetricQuery(`max by (k8s_namespace_name, ${key}) (k8s_${kind}_${fields[4] ?? fields[0]}${q.cns})`, undefined, { enabled: !!fields[4] });
  const res = [f0, f1, f2, f3, f4].slice(0, fields.length);
  const rows = useMemo(() => {
    const t = latest(res[0].data?.series) ?? 0;
    const m = new Map<string, Record<string, number>>();
    res.forEach((r, i) => {
      for (const s of r.data?.series ?? []) {
        const p = s.points.at(-1);
        if (!p || p[0] < t - 180) continue; // drop deleted objects
        const k = `${s.labels.k8s_namespace_name}/${s.labels[key]}`;
        m.set(k, { ...(m.get(k) ?? {}), [fields[i]]: p[1] });
      }
    });
    return Array.from(m.entries()).sort(([a], [b]) => a.localeCompare(b));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [f0.data, f1.data, f2.data, f3.data, f4.data]);
  const unhealthy = (r: Record<string, number>) =>
    kind === "job" ? (r.failed ?? 0) > 0 : kind === "deployment" ? r.rollout_complete === 0 || (r.available ?? 0) < (r.desired ?? 0) : (r.ready ?? 0) < (r.desired ?? 0);
  const bad = rows.filter(([, r]) => unhealthy(r)).length;
  return (
    <Panel
      title={title}
      loading={res.some((r) => r.isFetching)}
      error={res.find((r) => r.error)?.error}
      actions={rows.length ? <Badge tone={bad ? "danger" : "success"}>{bad ? `${bad} unhealthy` : `${rows.length} healthy`}</Badge> : undefined}
    >
      {res[0].isLoading ? (
        <Skeleton className="h-24" />
      ) : !rows.length ? (
        <NoData height={60} text={`No ${title.toLowerCase()}`} />
      ) : (
        <div className="max-h-72 overflow-auto">
          <table className="w-full text-xs">
            <thead className="sticky top-0 bg-panel">
              <tr className="text-left text-muted-foreground">
                <th className="py-1.5 pr-2 font-medium">Name</th>
                {fields.map((f) => (
                  <th key={f} className="px-2 py-1.5 font-medium capitalize">
                    {f.replace("_", " ")}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map(([k, r]) => (
                <tr key={k} className={cn("border-t border-border tabular-nums", unhealthy(r) && "bg-danger/5")}>
                  <td className="max-w-[260px] truncate py-1.5 pr-2 font-mono" title={k}>
                    {unhealthy(r) && <AlertTriangle className="mr-1 inline h-3 w-3 text-danger" />}
                    {k}
                  </td>
                  {fields.map((f) => (
                    <td key={f} className="px-2 py-1.5">
                      {f === "rollout_complete" ? <Badge tone={r[f] === 1 ? "success" : "warning"}>{r[f] === 1 ? "complete" : "progressing"}</Badge> : formatNumber(r[f] ?? 0, 0)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}
