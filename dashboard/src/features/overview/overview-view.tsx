"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo } from "react";
import {
  Activity,
  AlertOctagon,
  ArrowRight,
  Bell,
  Boxes,
  Container,
  Cpu,
  HardDrive,
  LayoutDashboard,
  MemoryStick,
  Network,
  Server,
  ShieldCheck,
  TriangleAlert,
} from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { DashboardRow, PageHeader } from "@/components/layouts/app-shell";
import { MetricPanel, MetricStat, Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Donut, Gauge, Meter, thresholdColor } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { StatusBadge } from "@/components/infrastructure/status";
import { OsIcon } from "@/components/infrastructure/os-icon";
import { Badge, EmptyState, Skeleton, StatusDot } from "@/components/ui";
import { fleetQueries, lastByLabel, lastValue } from "@/lib/metrics";
import { useTimeRange } from "@/lib/ui-state";
import { cn, formatBytes, formatPercent, labelsToString, timeAgo, titleCase } from "@/lib/utils";
import type { Alert, Overview, Page, Server as ServerT } from "@/types/api";

const CPU_T = { warn: 0.75, crit: 0.9 };
const DISK_T = { warn: 0.8, crit: 0.9 };

export function OverviewView() {
  const { rateWindow, refreshMs } = useTimeRange();
  const fq = useMemo(() => fleetQueries(rateWindow), [rateWindow]);
  const refetch = refreshMs || false;
  const ov = useApi<Overview>("/overview", {}, { refetchInterval: refetch });
  const servers = useApi<Page<ServerT>>("/servers", { limit: 500 }, { refetchInterval: refetch });
  const alerts = useApi<Alert[]>("/alerts", {}, { refetchInterval: refetch, retry: false });
  const o = ov.data;
  const list = servers.data?.items ?? [];
  const firing = (alerts.data ?? []).filter((a) => a.state === "firing" && !a.silenced);
  const critical = firing.filter((a) => a.severity === "critical").length;

  return (
    <div>
      <PageHeader
        icon={LayoutDashboard}
        title="Overview"
        description="Fleet health at a glance — capacity, saturation, throughput, inventory and incidents across every monitored server."
        meta={
          o && (
            <>
              <Badge tone={o.offline_servers ? "danger" : "success"}>
                <StatusDot tone={o.offline_servers ? "danger" : "success"} className="h-1.5 w-1.5 shadow-none" />
                {o.offline_servers ? `${o.offline_servers} server${o.offline_servers > 1 ? "s" : ""} offline` : "All servers reporting"}
              </Badge>
              <Badge tone={firing.length ? "danger" : "neutral"}>
                {firing.length} firing alert{firing.length === 1 ? "" : "s"}
              </Badge>
            </>
          )
        }
      />

      {/* ── Key indicators ───────────────────────────────────────────── */}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel
          title="Servers online"
          icon={Server}
          loading={!o}
          display={o ? `${o.online_servers}/${o.total_servers}` : undefined}
          value={o ? (o.total_servers ? o.online_servers / o.total_servers : 1) : undefined}
          thresholds={{ warn: 0.999, crit: 0.9 }}
          invert
          sub={o ? `${o.total_servers ? formatPercent(o.online_servers / o.total_servers, 0) : "—"} availability` : undefined}
        />
        <StatPanel
          title="Firing alerts"
          icon={Bell}
          loading={alerts.isLoading}
          value={firing.length}
          unit="count"
          color={firing.length ? (critical ? SEMANTIC.crit : SEMANTIC.warn) : SEMANTIC.ok}
          sub={firing.length ? `${critical} critical · ${firing.length - critical} warning/info` : "No active alerts"}
        />
        <StatPanel
          title="Containers"
          icon={Container}
          loading={!o}
          display={o ? `${o.running_containers}/${o.container_count}` : undefined}
          color={SEMANTIC.info}
          sub={o ? `${o.container_count - o.running_containers} not running` : undefined}
        />
        <MetricStat title="Fleet CPU" icon={Cpu} query={fq.fleetCpu} unit="percent" thresholds={CPU_T} sparkMax={1} sub="average busy" />
        <MetricStat title="Fleet memory" icon={MemoryStick} query={fq.fleetMem} unit="percent" thresholds={CPU_T} sparkMax={1} sub="average used" />
        <MetricStat title="Fullest disk" icon={HardDrive} query={fq.fleetDisk} unit="percent" thresholds={DISK_T} sparkMax={1} sub="max filesystem" />
      </div>

      {/* ── Health ────────────────────────────────────────────────────── */}
      <div className="mt-3 grid gap-3 xl:grid-cols-12">
        <FleetGauges fq={fq} className="xl:col-span-5" />
        <StatusMap servers={list} cpuQuery={fq.cpuByHost} memQuery={fq.memByHost} className="xl:col-span-7" loading={servers.isLoading} />
      </div>

      <DashboardRow title="Utilization" icon={Activity}>
        <div className="grid gap-3 lg:grid-cols-2">
          <MetricPanel
            title="CPU busy by server"
            description="Share of time each server's CPUs were not idle (avg of all cores)."
            queries={[{ query: fq.cpuByHost, name: (l) => l.host_name ?? l.host_id }]}
            unit="percent"
            min={0}
            thresholds={[
              { value: 0.75, color: SEMANTIC.warn },
              { value: 0.9, color: SEMANTIC.crit },
            ]}
            legend="table"
            group="overview"
            height={230}
          />
          <MetricPanel
            title="Memory used by server"
            description="(total − available) / total for every server."
            queries={[{ query: fq.memByHost, name: (l) => l.host_name ?? l.host_id }]}
            unit="percent"
            min={0}
            max={1}
            thresholds={[
              { value: 0.75, color: SEMANTIC.warn },
              { value: 0.9, color: SEMANTIC.crit },
            ]}
            legend="table"
            group="overview"
            height={230}
          />
        </div>
      </DashboardRow>

      <DashboardRow title="Throughput & connections" icon={Network}>
        <div className="grid gap-3 lg:grid-cols-3">
          <MetricPanel
            title="Network throughput"
            description="Fleet-wide receive / transmit on all non-loopback interfaces."
            queries={[
              { query: fq.fleetNetRx, name: "receive" },
              { query: fq.fleetNetTx, name: "transmit" },
            ]}
            unit="bits"
            colors={{ receive: "#73BF69", transmit: "#5794F2" }}
            group="overview"
          />
          <MetricPanel
            title="Disk I/O"
            description="Fleet-wide bytes read / written by block devices."
            queries={[
              { query: fq.fleetDiskRead, name: "read" },
              { query: fq.fleetDiskWrite, name: "write" },
            ]}
            unit="bytesRate"
            colors={{ read: "#5AC8C8", write: "#FF9830" }}
            group="overview"
          />
          <MetricPanel
            title="TCP connections by state"
            description="Sum of TCP sockets per state across the fleet."
            queries={[{ query: fq.fleetTcp, name: (l) => l.state ?? "unknown" }]}
            unit="count"
            stacked
            group="overview"
          />
        </div>
      </DashboardRow>

      <DashboardRow title="Top consumers" icon={TriangleAlert}>
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
          <TopPanel title="Hottest servers (CPU)" query={fq.cpuByHost} label="host_name" idLabel="host_id" servers={list} unit="percent" thresholds={CPU_T} max={1} />
          <TopPanel title="Memory pressure" query={fq.memByHost} label="host_name" idLabel="host_id" servers={list} unit="percent" thresholds={CPU_T} max={1} />
          <TopPanel title="Top containers (CPU)" query={fq.containerCpuTop} label="container_name" sub="host_name" unit="percent" />
          <TopPanel title="Top containers (memory)" query={fq.containerMemTop} label="container_name" sub="host_name" unit="bytes" />
        </div>
      </DashboardRow>

      <DashboardRow title="Inventory & incidents" icon={Boxes}>
        <div className="grid gap-3 xl:grid-cols-3">
          <Panel title="Discovered resources" description="Every resource in the unified inventory, by type.">
            {!o ? (
              <Skeleton className="h-48" />
            ) : (
              <Donut
                data={Object.entries(o.resource_counts ?? {})
                  .filter(([, v]) => v > 0)
                  .map(([k, v]) => ({ name: titleCase(k.replace(/^k8s_/, "k8s ")), value: v }))}
                unit="count"
                height={180}
                centerLabel="resources"
              />
            )}
          </Panel>
          <Panel
            title="Firing alerts"
            icon={AlertOctagon}
            actions={
              <Link href="/alerts" className="flex items-center gap-1 text-xs text-primary hover:underline">
                All alerts <ArrowRight className="h-3 w-3" />
              </Link>
            }
          >
            {firing.length === 0 ? (
              <div className="flex h-44 flex-col items-center justify-center gap-2 text-sm text-muted-foreground">
                <ShieldCheck className="h-8 w-8 text-success" />
                Everything is quiet
              </div>
            ) : (
              <div className="max-h-56 space-y-2 overflow-y-auto">
                {firing.slice(0, 12).map((a) => (
                  <div key={a.id} className="flex items-start gap-2.5 rounded-lg border border-border/60 bg-panel-2 px-3 py-2">
                    <StatusDot tone={a.severity === "critical" ? "danger" : "warning"} pulse className="mt-1.5" />
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-sm font-medium">{a.rule_name}</div>
                      <div className="truncate text-xs text-muted-foreground">{labelsToString(a.labels, ["alertname"])}</div>
                    </div>
                    <div className="shrink-0 text-right text-xs">
                      <StatusBadge status={a.severity} />
                      <div className="mt-1 text-muted-foreground">{timeAgo(a.starts_at)}</div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </Panel>
          <Panel title="Recent incidents" description="Latest alert state transitions.">
            {!o?.recent_incidents?.length ? (
              <div className="flex h-44 items-center justify-center text-sm text-muted-foreground">No incidents recorded</div>
            ) : (
              <ol className="relative max-h-56 space-y-3 overflow-y-auto border-l border-border pl-4">
                {o.recent_incidents.slice(0, 12).map((e) => (
                  <li key={e.id} className="relative">
                    <span
                      className={cn("absolute -left-[21px] top-1.5 h-2.5 w-2.5 rounded-full border-2 border-panel", e.state === "firing" ? "bg-danger" : "bg-success")}
                    />
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-sm font-medium">{e.rule_name}</span>
                      <span className="shrink-0 text-xs text-muted-foreground">{timeAgo(e.created_at)}</span>
                    </div>
                    <div className="mt-0.5 flex items-center gap-2 text-xs text-muted-foreground">
                      <StatusBadge status={e.state} />
                      <span className="truncate">{labelsToString(e.labels, ["alertname"])}</span>
                    </div>
                  </li>
                ))}
              </ol>
            )}
          </Panel>
        </div>
      </DashboardRow>
    </div>
  );
}

function FleetGauges({ fq, className }: { fq: ReturnType<typeof fleetQueries>; className?: string }) {
  const cpu = useMetricQuery(fq.fleetCpu);
  const mem = useMetricQuery(fq.fleetMem);
  const disk = useMetricQuery(fq.fleetDisk);
  const cores = useMetricQuery(fq.fleetCores);
  const memTotal = useMetricQuery(fq.fleetMemTotal);
  const memUsed = useMetricQuery(fq.fleetMemUsed);
  return (
    <Panel title="Fleet saturation" description="Average CPU and memory across servers; fullest filesystem anywhere." className={className} error={cpu.error}>
      <div className="grid grid-cols-3 gap-1">
        {[
          ["CPU", cpu, CPU_T],
          ["Memory", mem, CPU_T],
          ["Disk (max)", disk, DISK_T],
        ].map(([label, q, t]) => (
          <div key={label as string}>
            <Gauge value={lastValue((q as typeof cpu).data?.series)} thresholds={t as typeof CPU_T} height={130} />
            <div className="-mt-3 text-center text-xs font-medium text-muted-foreground">{label as string}</div>
          </div>
        ))}
      </div>
      <div className="mt-3 grid grid-cols-3 gap-2 border-t pt-3 text-center">
        <Capacity label="CPU cores" value={lastValue(cores.data?.series)?.toFixed(0)} />
        <Capacity label="Memory" value={formatBytes(lastValue(memTotal.data?.series))} />
        <Capacity label="Memory used" value={formatBytes(lastValue(memUsed.data?.series))} />
      </div>
    </Panel>
  );
}

function Capacity({ label, value }: { label: string; value?: string }) {
  return (
    <div>
      <div className="text-lg font-semibold tabular-nums">{value ?? "—"}</div>
      <div className="text-[11px] uppercase tracking-wider text-muted-foreground">{label}</div>
    </div>
  );
}

/** Grafana "status map": one tile per server coloured by CPU, click for details. */
function StatusMap({ servers, cpuQuery, memQuery, className, loading }: { servers: ServerT[]; cpuQuery: string; memQuery: string; className?: string; loading?: boolean }) {
  const router = useRouter();
  const cpu = useMetricQuery(cpuQuery);
  const mem = useMetricQuery(memQuery);
  const cpuBy = lastByLabel(cpu.data?.series, "host_id");
  const memBy = lastByLabel(mem.data?.series, "host_id");
  return (
    <Panel
      title="Server status map"
      description="Each tile is a server; colour shows CPU saturation (grey = offline)."
      className={className}
      actions={
        <div className="flex items-center gap-3 text-[11px] text-muted-foreground">
          {[
            ["OK", SEMANTIC.ok],
            [">75%", SEMANTIC.warn],
            [">90%", SEMANTIC.crit],
            ["offline", SEMANTIC.muted],
          ].map(([l, c]) => (
            <span key={l} className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-sm" style={{ background: c }} />
              {l}
            </span>
          ))}
        </div>
      }
    >
      {loading ? (
        <Skeleton className="h-40" />
      ) : servers.length === 0 ? (
        <EmptyState title="No servers yet" icon={Server}>
          Install an agent from the <Link href="/agents" className="text-primary">Agents</Link> page — servers appear here within seconds.
        </EmptyState>
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(210px,1fr))] gap-2.5">
          {servers.map((s) => {
            const c = cpuBy[s.host_id];
            const m = memBy[s.host_id];
            const color = s.status !== "online" ? SEMANTIC.muted : thresholdColor(c, CPU_T);
            const online = s.status === "online";
            return (
              <button
                key={s.id}
                onClick={() => router.push(`/infrastructure/${s.id}`)}
                className="group relative overflow-hidden rounded-lg border border-border/70 bg-panel-2 p-3 text-left transition-all hover:-translate-y-0.5 hover:border-border-strong hover:shadow-lg"
              >
                <span className="absolute inset-x-0 top-0 h-0.5" style={{ background: color }} />
                <div className="flex items-center gap-2">
                  <OsIcon os={s.os} platform={s.platform} className="h-4 w-4 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate text-[13px] font-medium group-hover:text-primary">{s.name}</span>
                  <StatusDot tone={online ? "success" : "danger"} className="h-1.5 w-1.5" />
                </div>
                <div className="mt-0.5 truncate pl-6 text-[11px] text-muted-foreground">
                  {s.platform || s.os} · {s.arch}
                </div>
                <div className="mt-3 space-y-1.5">
                  {[
                    ["CPU", c],
                    ["MEM", m],
                  ].map(([l, v]) => (
                    <div key={l as string} className="flex items-center gap-2 text-[10px]">
                      <span className="w-7 text-muted-foreground">{l as string}</span>
                      {online ? <Meter value={v as number | undefined} className="flex-1" /> : <span className="text-muted-foreground">offline · {timeAgo(s.last_heartbeat)}</span>}
                    </div>
                  ))}
                </div>
              </button>
            );
          })}
        </div>
      )}
    </Panel>
  );
}

function TopPanel({
  title,
  query,
  label,
  sub,
  idLabel,
  servers,
  unit,
  thresholds,
  max,
}: {
  title: string;
  query: string;
  label: string;
  sub?: string;
  idLabel?: string;
  servers?: ServerT[];
  unit: "percent" | "bytes";
  thresholds?: { warn: number; crit: number };
  max?: number;
}) {
  const router = useRouter();
  const q = useMetricQuery(query);
  const items = (q.data?.series ?? [])
    .map((s) => ({ name: s.labels[label] ?? "?", sub: sub ? s.labels[sub] : undefined, value: s.points.at(-1)?.[1] ?? 0, id: idLabel ? s.labels[idLabel] : undefined }))
    .sort((a, b) => b.value - a.value)
    .slice(0, 6);
  const byHost = new Map((servers ?? []).map((s) => [s.host_id, s.id]));
  return (
    <Panel title={title} error={q.error} loading={q.isFetching}>
      {q.isLoading ? (
        <Skeleton className="h-40" />
      ) : (
        <BarGauge
          items={items.map((i) => ({ name: i.name, sub: i.sub, value: i.value, href: i.id }))}
          unit={unit}
          thresholds={thresholds}
          max={max}
          onSelect={idLabel ? (it) => it.href && byHost.get(it.href) && router.push(`/infrastructure/${byHost.get(it.href)}`) : undefined}
        />
      )}
    </Panel>
  );
}
