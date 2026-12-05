"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { ArrowDownToLine, ArrowUpFromLine, Box, Clock, Cpu, LayoutGrid, List, MemoryStick, Network, Plug, Search, Server, Settings2, ShipWheel } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge } from "@/components/infrastructure/status";
import { OsIcon, osFamily } from "@/components/infrastructure/os-icon";
import { MetricPanel, StatPanel } from "@/components/panels/panel";
import { Meter, Sparkline, thresholdColor } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Button, EmptyState, ErrorBox, Segmented, Skeleton } from "@/components/ui";
import { fleetQueries, lastByLabel, pointsByLabel } from "@/lib/metrics";
import { useTimeRange } from "@/lib/ui-state";
import { cn, formatBits, formatBytes, formatDuration, formatPercent, timeAgo } from "@/lib/utils";
import type { Page, Server as ServerT } from "@/types/api";

const T = { warn: 0.75, crit: 0.9 };
const DISK_T = { warn: 0.8, crit: 0.9 };

interface Live {
  cpu?: number;
  mem?: number;
  disk?: number;
  load?: number;
  cores?: number;
  memTotal?: number;
  uptime?: number;
  rx?: number;
  tx?: number;
  cpuPoints?: [number, number][];
}

function useFleetLive(): { live: Record<string, Live>; loading: boolean; error: unknown } {
  const { rateWindow } = useTimeRange();
  const fq = useMemo(() => fleetQueries(rateWindow), [rateWindow]);
  const cpu = useMetricQuery(fq.cpuByHost);
  const mem = useMetricQuery(fq.memByHost);
  const disk = useMetricQuery(fq.diskByHost);
  const load = useMetricQuery(fq.loadByHost);
  const cores = useMetricQuery(fq.cpuCountByHost);
  const memTotal = useMetricQuery(fq.memLimitByHost);
  const uptime = useMetricQuery(fq.uptimeByHost);
  const rx = useMetricQuery(fq.netRxByHost);
  const tx = useMetricQuery(fq.netTxByHost);
  const live = useMemo(() => {
    const out: Record<string, Live> = {};
    const put = (k: keyof Live, m: Record<string, number>) => Object.entries(m).forEach(([h, v]) => ((out[h] ??= {}) as Record<string, unknown>)[k] = v);
    put("cpu", lastByLabel(cpu.data?.series, "host_id"));
    put("mem", lastByLabel(mem.data?.series, "host_id"));
    put("disk", lastByLabel(disk.data?.series, "host_id"));
    put("load", lastByLabel(load.data?.series, "host_id"));
    put("cores", lastByLabel(cores.data?.series, "host_id"));
    put("memTotal", lastByLabel(memTotal.data?.series, "host_id"));
    put("uptime", lastByLabel(uptime.data?.series, "host_id"));
    put("rx", lastByLabel(rx.data?.series, "host_id"));
    put("tx", lastByLabel(tx.data?.series, "host_id"));
    Object.entries(pointsByLabel(cpu.data?.series, "host_id")).forEach(([h, p]) => ((out[h] ??= {}).cpuPoints = p));
    return out;
  }, [cpu.data, mem.data, disk.data, load.data, cores.data, memTotal.data, uptime.data, rx.data, tx.data]);
  return { live, loading: cpu.isLoading, error: cpu.error };
}

type StatusFilter = "all" | "online" | "offline";

export function ServerList() {
  const router = useRouter();
  const { refreshMs, rateWindow } = useTimeRange();
  const fq = useMemo(() => fleetQueries(rateWindow), [rateWindow]);
  const q = useApi<Page<ServerT>>("/servers", { limit: 500 }, { refetchInterval: refreshMs || false });
  const { live, error: liveError } = useFleetLive();
  const [view, setView] = useState<"cards" | "table">("cards");
  const [status, setStatus] = useState<StatusFilter>("all");
  const [os, setOs] = useState("all");
  const [search, setSearch] = useState("");

  const all = q.data?.items ?? [];
  const servers = all.filter(
    (s) =>
      (status === "all" || (status === "online" ? s.status === "online" : s.status !== "online")) &&
      (os === "all" || osFamily(s.os, s.platform) === os) &&
      (!search || `${s.name} ${s.hostname} ${s.platform} ${s.os} ${Object.values(s.labels ?? {}).join(" ")}`.toLowerCase().includes(search.toLowerCase())),
  );
  const online = all.filter((s) => s.status === "online").length;
  const liveVals = Object.values(live);
  const avg = (k: "cpu" | "mem") => {
    const v = liveVals.map((l) => l[k]).filter((x): x is number => x !== undefined);
    return v.length ? v.reduce((a, b) => a + b, 0) / v.length : undefined;
  };
  const cores = liveVals.reduce((n, l) => n + (l.cores ?? 0), 0);
  const memTotal = liveVals.reduce((n, l) => n + (l.memTotal ?? 0), 0);
  const families = Array.from(new Set(all.map((s) => osFamily(s.os, s.platform))));

  return (
    <div>
      <PageHeader
        icon={Server}
        title="Infrastructure"
        description="Every server running an ObservePilot agent — live saturation, capacity and discovered resources."
        actions={
          <Button variant="outline" size="sm" onClick={() => router.push("/agents")}>
            <Plug className="h-3.5 w-3.5" /> Add server
          </Button>
        }
      />

      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel title="Servers" icon={Server} loading={q.isLoading} value={all.length} unit="count" color={SEMANTIC.info} sub={`${families.length} OS famil${families.length === 1 ? "y" : "ies"}`} />
        <StatPanel title="Online" loading={q.isLoading} value={online} unit="count" color={SEMANTIC.ok} sub={all.length ? `${formatPercent(online / all.length, 0)} of fleet` : undefined} />
        <StatPanel title="Offline" loading={q.isLoading} value={all.length - online} unit="count" color={all.length - online ? SEMANTIC.crit : SEMANTIC.muted} sub="no heartbeat" />
        <StatPanel title="Avg CPU" icon={Cpu} value={avg("cpu")} unit="percent" thresholds={T} sub="busy, all servers" />
        <StatPanel title="Avg memory" icon={MemoryStick} value={avg("mem")} unit="percent" thresholds={T} sub="used, all servers" />
        <StatPanel title="Capacity" display={cores ? `${cores} cores` : "—"} color={SEMANTIC.info} sub={memTotal ? `${formatBytes(memTotal)} memory` : undefined} />
      </div>

      <div className="mt-3 grid gap-3 lg:grid-cols-2">
        <MetricPanel title="CPU busy by server" queries={[{ query: fq.cpuByHost, name: (l) => l.host_name ?? l.host_id }]} unit="percent" min={0} height={150} group="infra" />
        <MetricPanel title="Network throughput by server (rx + tx)" queries={[{ query: `${fq.netRxByHost} + on (host_id, host_name) ${fq.netTxByHost}`, name: (l) => l.host_name ?? l.host_id }]} unit="bits" height={150} group="infra" />
      </div>

      <div className="mb-3 mt-6 flex flex-wrap items-center gap-2">
        <div className="relative w-full max-w-xs">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search name, OS, label…"
            className="h-8 w-full rounded-md border border-border bg-panel-2 pl-8 pr-3 text-xs outline-none placeholder:text-muted-foreground hover:border-border-strong focus:border-primary/60 focus:ring-2 focus:ring-primary/20"
          />
        </div>
        <Segmented
          value={status}
          onChange={setStatus}
          options={[
            { id: "all", label: `All ${all.length}` },
            { id: "online", label: `Online ${online}` },
            { id: "offline", label: `Offline ${all.length - online}` },
          ]}
        />
        {families.length > 1 && (
          <Segmented
            value={os}
            onChange={setOs}
            options={[{ id: "all", label: "Any OS" }, ...families.map((f) => ({ id: f, label: f === "darwin" ? "macOS" : f[0].toUpperCase() + f.slice(1) }))]}
          />
        )}
        <div className="ml-auto">
          <Segmented
            value={view}
            onChange={setView}
            options={[
              { id: "cards", label: <LayoutGrid className="h-3.5 w-3.5" /> },
              { id: "table", label: <List className="h-3.5 w-3.5" /> },
            ]}
          />
        </div>
      </div>

      {q.error && <ErrorBox error={q.error} />}
      {liveError ? <ErrorBox error={liveError} className="mb-3" /> : null}
      {q.isLoading ? (
        <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-64" />
          ))}
        </div>
      ) : all.length === 0 ? (
        <EmptyState
          title="No servers yet"
          icon={Server}
          action={
            <Button onClick={() => router.push("/agents")}>
              <Plug className="h-4 w-4" /> Install an agent
            </Button>
          }
        >
          Generate an enrollment token on the Agents page and run the one-line installer on a server. It appears here within seconds.
        </EmptyState>
      ) : view === "cards" ? (
        <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
          {servers.map((s) => (
            <ServerCard key={s.id} server={s} live={live[s.host_id]} />
          ))}
          {servers.length === 0 && <div className="col-span-full py-12 text-center text-sm text-muted-foreground">No server matches the filters.</div>}
        </div>
      ) : (
        <ServerTable servers={servers} live={live} onOpen={(s) => router.push(`/infrastructure/${s.id}`)} />
      )}
    </div>
  );
}

function ServerCard({ server: s, live }: { server: ServerT; live?: Live }) {
  const online = s.status === "online";
  const rc = s.resource_counts ?? {};
  const accent = !online ? SEMANTIC.muted : thresholdColor(Math.max(live?.cpu ?? 0, live?.mem ?? 0, live?.disk ?? 0), T);
  return (
    <Link href={`/infrastructure/${s.id}`} className="panel group relative block overflow-hidden p-4 transition-all hover:-translate-y-0.5 hover:border-border-strong hover:shadow-xl">
      <span className="absolute inset-x-0 top-0 h-[3px]" style={{ background: `linear-gradient(90deg, ${accent}, transparent)` }} />
      <div className="flex items-start gap-3">
        <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-border bg-panel-2">
          <OsIcon os={s.os} platform={s.platform} className="h-5 w-5 text-foreground/80" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-[15px] font-semibold group-hover:text-primary">{s.name}</span>
            <StatusBadge status={s.status} />
          </div>
          <div className="mt-0.5 truncate text-xs text-muted-foreground">
            {s.platform || s.os} · {s.arch}
            {live?.cores ? ` · ${live.cores} vCPU` : ""}
            {live?.memTotal ? ` · ${formatBytes(live.memTotal)}` : ""}
          </div>
        </div>
      </div>

      <div className="mt-4 grid grid-cols-[1fr_auto] items-end gap-3">
        <div className="space-y-2">
          {[
            ["CPU", live?.cpu, T],
            ["Memory", live?.mem, T],
            ["Disk", live?.disk, DISK_T],
          ].map(([label, v, t]) => (
            <div key={label as string} className="flex items-center gap-2 text-xs">
              <span className="w-12 shrink-0 text-muted-foreground">{label as string}</span>
              {online ? <Meter value={v as number | undefined} thresholds={t as typeof T} className="flex-1" /> : <span className="text-muted-foreground">—</span>}
            </div>
          ))}
        </div>
        <div className="w-28">
          <div className="mb-1 text-right text-[10px] uppercase tracking-wider text-muted-foreground">CPU trend</div>
          <Sparkline points={online ? live?.cpuPoints : undefined} color={accent} height={44} width="100%" max={1} />
        </div>
      </div>

      <div className="mt-4 grid grid-cols-4 gap-2 border-t pt-3 text-xs">
        <Mini icon={ArrowDownToLine} label="RX" value={online ? formatBits(live?.rx) : "—"} />
        <Mini icon={ArrowUpFromLine} label="TX" value={online ? formatBits(live?.tx) : "—"} />
        <Mini icon={Cpu} label="Load" value={live?.load !== undefined ? live.load.toFixed(2) : "—"} warn={live?.load !== undefined && !!live.cores && live.load > live.cores} />
        <Mini icon={Clock} label="Uptime" value={formatDuration(live?.uptime)} />
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-1.5">
        <Chip icon={Box} n={rc.container} label="containers" />
        <Chip icon={Settings2} n={rc.system_service} label="services" />
        <Chip icon={Network} n={rc.listening_port} label="ports" />
        <Chip icon={ShipWheel} n={rc.k8s_pod} label="pods" />
        <span className="ml-auto text-[11px] text-muted-foreground">
          agent {s.agent_version ?? "—"} · {timeAgo(s.last_heartbeat)}
        </span>
      </div>
    </Link>
  );
}

function Mini({ icon: Icon, label, value, warn }: { icon: React.ComponentType<{ className?: string }>; label: string; value: string; warn?: boolean }) {
  return (
    <div className="min-w-0">
      <div className="flex items-center gap-1 text-[10px] uppercase tracking-wider text-muted-foreground">
        <Icon className="h-3 w-3" />
        {label}
      </div>
      <div className={cn("truncate font-medium tabular-nums", warn && "text-warning")}>{value}</div>
    </div>
  );
}

function Chip({ icon: Icon, n, label }: { icon: React.ComponentType<{ className?: string }>; n?: number; label: string }) {
  if (!n) return null;
  return (
    <span className="inline-flex items-center gap-1 rounded-md border border-border bg-panel-2 px-1.5 py-0.5 text-[11px] text-muted-foreground">
      <Icon className="h-3 w-3" />
      <span className="font-medium text-foreground tabular-nums">{n}</span> {label}
    </span>
  );
}

function ServerTable({ servers, live, onOpen }: { servers: ServerT[]; live: Record<string, Live>; onOpen: (s: ServerT) => void }) {
  const columns: ColumnDef<ServerT, unknown>[] = [
    {
      header: "Server",
      accessorKey: "name",
      cell: (c) => {
        const s = c.row.original;
        return (
          <div className="flex items-center gap-2.5">
            <OsIcon os={s.os} platform={s.platform} className="h-4 w-4 shrink-0 text-muted-foreground" />
            <div className="min-w-0">
              <div className="truncate font-medium">{s.name}</div>
              <div className="truncate text-[11px] text-muted-foreground">
                {s.platform || s.os} · {s.arch}
              </div>
            </div>
          </div>
        );
      },
    },
    { header: "Status", accessorKey: "status", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "CPU", accessorFn: (s) => live[s.host_id]?.cpu ?? -1, cell: (c) => <Meter value={live[c.row.original.host_id]?.cpu} className="w-32" /> },
    { header: "Memory", accessorFn: (s) => live[s.host_id]?.mem ?? -1, cell: (c) => <Meter value={live[c.row.original.host_id]?.mem} className="w-32" /> },
    { header: "Disk", accessorFn: (s) => live[s.host_id]?.disk ?? -1, cell: (c) => <Meter value={live[c.row.original.host_id]?.disk} thresholds={DISK_T} className="w-32" /> },
    {
      header: "Trend",
      id: "trend",
      enableSorting: false,
      cell: (c) => <Sparkline points={live[c.row.original.host_id]?.cpuPoints} width={100} height={24} max={1} color={SEMANTIC.info} />,
    },
    { header: "Load 1m", accessorFn: (s) => live[s.host_id]?.load ?? -1, cell: (c) => <span className="tabular-nums">{live[c.row.original.host_id]?.load?.toFixed(2) ?? "—"}</span> },
    { header: "Network", accessorFn: (s) => (live[s.host_id]?.rx ?? 0) + (live[s.host_id]?.tx ?? 0), cell: (c) => <span className="tabular-nums text-xs">{formatBits(Number(c.getValue()))}</span> },
    { header: "Containers", accessorFn: (s) => s.resource_counts?.container ?? 0 },
    { header: "Agent", accessorKey: "agent_version", cell: (c) => <span className="font-mono text-xs">{String(c.getValue() ?? "—")}</span> },
    { header: "Heartbeat", accessorKey: "last_heartbeat", cell: (c) => <span className="text-xs text-muted-foreground">{timeAgo(c.getValue() as string)}</span> },
  ];
  return <DataTable data={servers} columns={columns} hideSearch onRowClick={onOpen} pageSize={50} />;
}
