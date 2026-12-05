"use client";

// Full host dashboard for one server (Grafana "Node Exporter Full" style):
// CPU, memory, storage, network, processes / services and containers.

import { useMemo } from "react";
import { Box, Cpu, Gauge as GaugeIcon, HardDrive, ListTree, MemoryStick, Network } from "lucide-react";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { DashboardRow } from "@/components/layouts/app-shell";
import { MetricPanel, Panel } from "@/components/panels/panel";
import { BarGauge, Gauge, SeriesHeatmap } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Skeleton } from "@/components/ui";
import { hostQueries, lastByLabel, lastValue } from "@/lib/metrics";
import { useTimeRange } from "@/lib/ui-state";
import { formatBytes } from "@/lib/utils";

const T = { warn: 0.75, crit: 0.9 };
const DISK_T = { warn: 0.8, crit: 0.9 };
const CPU_STATE_COLORS: Record<string, string> = {
  user: "#5794F2",
  system: "#F2495C",
  iowait: "#FF9830",
  steal: "#B877D9",
  nice: "#73BF69",
  irq: "#F2CC0C",
  softirq: "#FADE2A",
  guest: "#5AC8C8",
};
const MEM_COLORS: Record<string, string> = { used: "#F2495C", cached: "#5794F2", buffered: "#B877D9", free: "#73BF69" };
const LOAD_COLORS: Record<string, string> = { "1m": "#5794F2", "5m": "#FF9830", "15m": "#B877D9", cores: "#73BF69" };

export function HostDashboard({ hostId, hasContainers, hasServices }: { hostId: string; hasContainers: boolean; hasServices: boolean }) {
  const { rateWindow } = useTimeRange();
  const q = useMemo(() => hostQueries(hostId, rateWindow), [hostId, rateWindow]);
  const g = `host-${hostId}`;

  return (
    <div>
      <SaturationRow q={q} />

      <DashboardRow title="CPU" icon={Cpu}>
        <div className="grid gap-3 xl:grid-cols-3">
          <MetricPanel
            title="CPU busy"
            description="Share of time the CPUs were not idle, averaged over all cores."
            queries={[{ query: q.cpuBusy, name: "busy" }]}
            unit="percent"
            min={0}
            max={1}
            thresholds={[
              { value: 0.75, color: SEMANTIC.warn },
              { value: 0.9, color: SEMANTIC.crit },
            ]}
            colors={{ busy: "#5794F2" }}
            group={g}
          />
          <MetricPanel
            title="CPU time by mode"
            description="Where CPU time goes: user code, kernel (system), waiting on I/O (iowait), stolen by the hypervisor (steal)…"
            queries={[{ query: q.cpuByState, name: (l) => l.state ?? "?" }]}
            unit="percent"
            stacked
            min={0}
            colors={CPU_STATE_COLORS}
            group={g}
          />
          <MetricPanel
            title="Load average"
            description="Runnable + uninterruptible tasks. Sustained load above the number of cores means CPU saturation."
            queries={[
              { query: q.load, name: (l) => (l.__name__ ?? "").replace("system_cpu_load_average_", "") || "load" },
              { query: q.cpuCount, name: "cores" },
            ]}
            unit="number"
            min={0}
            colors={LOAD_COLORS}
            area={false}
            group={g}
          />
        </div>
        <div className="mt-3">
          <CoreHeatmap query={q.cpuCores} />
        </div>
      </DashboardRow>

      <DashboardRow title="Memory" icon={MemoryStick}>
        <div className="grid gap-3 xl:grid-cols-3">
          <MetricPanel
            title="Memory composition"
            description="Used by applications, page cache and buffers (reclaimable) and free memory."
            queries={[{ query: q.memByState, name: (l) => l.state ?? "?" }]}
            unit="bytes"
            stacked
            min={0}
            colors={MEM_COLORS}
            group={g}
            className="xl:col-span-2"
          />
          <MetricPanel
            title="Memory & swap utilization"
            queries={[
              { query: q.memUtil, name: "memory" },
              { query: q.swapUtil, name: "swap" },
            ]}
            unit="percent"
            min={0}
            max={1}
            colors={{ memory: "#5794F2", swap: "#FF9830" }}
            thresholds={[{ value: 0.9, color: SEMANTIC.crit }]}
            group={g}
          />
        </div>
      </DashboardRow>

      <DashboardRow title="Storage" icon={HardDrive}>
        <div className="grid gap-3 xl:grid-cols-3">
          <FilesystemPanel q={q} />
          <MetricPanel
            title="Disk throughput"
            description="Bytes read and written per block device."
            queries={[
              { query: q.diskRead, name: (l) => `${l.device} read` },
              { query: q.diskWrite, name: (l) => `${l.device} write` },
            ]}
            unit="bytesRate"
            min={0}
            group={g}
          />
          <MetricPanel
            title="Disk IOPS"
            queries={[{ query: q.diskIops, name: (l) => l.direction ?? "ops" }]}
            unit="ops"
            min={0}
            colors={{ read: "#5AC8C8", write: "#FF9830" }}
            group={g}
          />
          <MetricPanel
            title="Average I/O latency"
            description="Time per completed operation (operation time ÷ operations)."
            queries={[{ query: q.diskLatency, name: (l) => l.direction ?? "latency" }]}
            unit="latency"
            min={0}
            colors={{ read: "#5AC8C8", write: "#FF9830" }}
            group={g}
          />
          <MetricPanel
            title="Disk busy time"
            description="Share of time each device was servicing I/O (≈ %util in iostat)."
            queries={[{ query: q.diskBusy, name: (l) => l.device ?? "?" }]}
            unit="percent"
            min={0}
            thresholds={[{ value: 0.8, color: SEMANTIC.warn }]}
            group={g}
          />
          <MetricPanel
            title="Inode usage"
            description="Running out of inodes blocks file creation even with free space."
            queries={[{ query: q.inodes, name: (l) => l.mountpoint ?? "?" }]}
            unit="percent"
            min={0}
            group={g}
          />
        </div>
      </DashboardRow>

      <DashboardRow title="Network" icon={Network}>
        <div className="grid gap-3 xl:grid-cols-3">
          <MetricPanel
            title="Throughput by interface"
            description="Receive and transmit per interface (loopback excluded)."
            queries={[
              { query: q.netRx, name: (l) => `${l.device} rx` },
              { query: q.netTx, name: (l) => `${l.device} tx` },
            ]}
            unit="bits"
            min={0}
            legend="table"
            group={g}
          />
          <MetricPanel
            title="Packets"
            queries={[{ query: q.netPackets, name: (l) => l.direction ?? "?" }]}
            unit="ops"
            min={0}
            colors={{ receive: "#73BF69", transmit: "#5794F2" }}
            group={g}
          />
          <MetricPanel
            title="Errors & drops"
            description="Interface errors plus dropped packets. Anything above zero deserves a look."
            queries={[{ query: q.netErrors, name: (l) => l.direction ?? "?" }]}
            unit="ops"
            min={0}
            colors={{ receive: "#F2495C", transmit: "#FF9830" }}
            group={g}
          />
          <MetricPanel
            title="TCP connections by state"
            description="Many TIME_WAIT / CLOSE_WAIT sockets point to connection churn or leaks."
            queries={[{ query: q.tcpStates, name: (l) => l.state ?? "?" }]}
            unit="count"
            stacked
            min={0}
            group={g}
            className="xl:col-span-2"
          />
          <MetricPanel title="Processes" queries={[{ query: q.processes, name: "processes" }]} unit="count" group={g} />
        </div>
      </DashboardRow>

      <DashboardRow title="Processes & services" icon={ListTree}>
        <div className="grid gap-3 lg:grid-cols-2 xl:grid-cols-4">
          <TopList title="Top processes by CPU" query={q.topProcCpu} label="process_executable_name" unit="percent" />
          <TopList title="Top processes by memory" query={q.topProcMem} label="process_executable_name" unit="bytes" />
          <MetricPanel title="Process CPU over time" queries={[{ query: q.topProcCpu, name: (l) => l.process_executable_name ?? "?" }]} unit="percent" min={0} height={180} group={g} />
          {hasServices ? (
            <ServicesPanel q={q} />
          ) : (
            <MetricPanel title="Process memory over time" queries={[{ query: q.topProcMem, name: (l) => l.process_executable_name ?? "?" }]} unit="bytes" min={0} height={180} group={g} />
          )}
        </div>
      </DashboardRow>

      {hasContainers && (
        <DashboardRow title="Containers on this host" icon={Box}>
          <div className="grid gap-3 lg:grid-cols-2">
            <MetricPanel title="Container CPU" queries={[{ query: q.containerCpu, name: (l) => l.container_name ?? "?" }]} unit="percent" min={0} legend="table" group={g} />
            <MetricPanel title="Container memory" queries={[{ query: q.containerMem, name: (l) => l.container_name ?? "?" }]} unit="bytes" min={0} legend="table" group={g} />
          </div>
        </DashboardRow>
      )}
    </div>
  );
}

function SaturationRow({ q }: { q: ReturnType<typeof hostQueries> }) {
  const cpu = useMetricQuery(q.cpuBusy);
  const mem = useMetricQuery(q.memUtil);
  const swap = useMetricQuery(q.swapUtil);
  const fs = useMetricQuery(q.fsUtil);
  const load = useMetricQuery(q.load);
  const cores = useMetricQuery(q.cpuCount);
  const loadBy = lastByLabel(load.data?.series, "__name__");
  const load1 = loadBy.system_cpu_load_average_1m;
  const nCores = lastValue(cores.data?.series);
  const fsMax = Math.max(...Object.values(lastByLabel(fs.data?.series, "mountpoint")), -1);
  const gauges: { label: string; value?: number; sub?: string; t: typeof T; max?: number; unit?: "percent" | "number" }[] = [
    { label: "CPU busy", value: lastValue(cpu.data?.series), t: T },
    { label: "Memory", value: lastValue(mem.data?.series), t: T },
    { label: "Swap", value: lastValue(swap.data?.series), t: { warn: 0.5, crit: 0.8 } },
    { label: "Fullest disk", value: fsMax >= 0 ? fsMax : undefined, t: DISK_T },
    {
      label: "Load / cores",
      value: load1 !== undefined && nCores ? load1 / nCores : undefined,
      sub: load1 !== undefined ? `${load1.toFixed(2)} on ${nCores ?? "?"} cores` : undefined,
      t: { warn: 0.8, crit: 1.2 },
      max: 1.5,
    },
  ];
  return (
    <Panel title="Saturation" icon={GaugeIcon} description="Current utilisation. Thresholds: amber ≥ 75–80%, red ≥ 90% (load: per-core ratio).">
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5">
        {gauges.map((x) => (
          <div key={x.label} className="rounded-lg bg-panel-2/60 pb-2">
            <Gauge value={x.value} thresholds={{ warn: x.t.warn / (x.max ?? 1), crit: x.t.crit / (x.max ?? 1) }} max={x.max ?? 1} height={130} />
            <div className="-mt-4 text-center text-xs font-medium">{x.label}</div>
            {x.sub && <div className="text-center text-[11px] text-muted-foreground">{x.sub}</div>}
          </div>
        ))}
      </div>
    </Panel>
  );
}

function CoreHeatmap({ query }: { query: string }) {
  const r = useMetricQuery(query);
  const n = r.data?.series.length ?? 0;
  return (
    <Panel title={`Per-core utilization${n ? ` (${n} cores)` : ""}`} description="Each row is a logical CPU. Hot rows reveal single-threaded bottlenecks or unbalanced IRQs." error={r.error}>
      {r.isLoading ? <Skeleton className="h-40" /> : <SeriesHeatmap series={r.data?.series ?? []} label="cpu" height={Math.min(320, Math.max(120, n * 18 + 40))} />}
    </Panel>
  );
}

export function FilesystemPanel({ q }: { q: ReturnType<typeof hostQueries> }) {
  const util = useMetricQuery(q.fsUtil);
  const used = useMetricQuery(q.fsUsage);
  const limit = useMetricQuery(q.fsLimit);
  const u = lastByLabel(util.data?.series, "mountpoint");
  const bytesUsed = lastByLabel(used.data?.series, "mountpoint");
  const bytesTotal = lastByLabel(limit.data?.series, "mountpoint");
  const items = Object.entries(u)
    .map(([m, v]) => ({ name: m, value: v, sub: bytesTotal[m] ? `${formatBytes(bytesUsed[m])} / ${formatBytes(bytesTotal[m])}` : undefined }))
    .sort((a, b) => b.value - a.value);
  return (
    <Panel title="Filesystems" description="Used space per mount point." error={util.error} loading={util.isFetching}>
      {util.isLoading ? <Skeleton className="h-40" /> : <BarGauge items={items} unit="percent" max={1} thresholds={DISK_T} empty="No filesystems reported" />}
    </Panel>
  );
}

export function TopList({ title, query, label, unit }: { title: string; query: string; label: string; unit: "percent" | "bytes" }) {
  const r = useMetricQuery(query);
  const items = (r.data?.series ?? [])
    .map((s) => ({ name: s.labels[label] ?? "?", value: s.points.at(-1)?.[1] ?? 0 }))
    .sort((a, b) => b.value - a.value)
    .slice(0, 8);
  return (
    <Panel title={title} error={r.error} loading={r.isFetching}>
      {r.isLoading ? <Skeleton className="h-48" /> : <BarGauge items={items} unit={unit} empty="No process metrics (enable the process collector)" />}
    </Panel>
  );
}

function ServicesPanel({ q }: { q: ReturnType<typeof hostQueries> }) {
  const failed = useMetricQuery(q.failedServices);
  const active = useMetricQuery(q.servicesActive);
  const mem = useMetricQuery(q.serviceMem);
  const failedNames = (failed.data?.series ?? []).map((s) => s.labels.service_name).filter(Boolean);
  return (
    <Panel title="System services" description="systemd / launchd / Windows services discovered on the host." error={failed.error}>
      <div className="mb-3 grid grid-cols-2 gap-2 text-center">
        <div className="rounded-lg bg-panel-2 p-2">
          <div className="text-xl font-semibold tabular-nums text-success">{lastValue(active.data?.series)?.toFixed(0) ?? "—"}</div>
          <div className="text-[11px] uppercase tracking-wider text-muted-foreground">active</div>
        </div>
        <div className="rounded-lg bg-panel-2 p-2">
          <div className={failedNames.length ? "text-xl font-semibold tabular-nums text-danger" : "text-xl font-semibold tabular-nums"}>{failedNames.length}</div>
          <div className="text-[11px] uppercase tracking-wider text-muted-foreground">failed</div>
        </div>
      </div>
      {failedNames.length > 0 ? (
        <div className="space-y-1">
          {failedNames.slice(0, 6).map((n) => (
            <div key={n} className="flex items-center gap-2 rounded-md bg-danger/10 px-2 py-1 text-xs text-danger">
              <span className="h-1.5 w-1.5 rounded-full bg-danger" />
              <span className="truncate font-mono">{n}</span>
            </div>
          ))}
        </div>
      ) : (
        <BarGauge
          items={(mem.data?.series ?? []).map((s) => ({ name: s.labels.service_name ?? "?", value: s.points.at(-1)?.[1] ?? 0 })).sort((a, b) => b.value - a.value).slice(0, 4)}
          unit="bytes"
          empty="All services healthy"
        />
      )}
      <div className="mt-2 text-[11px] text-muted-foreground">{failedNames.length ? "Investigate failed units in the Services tab." : "Top memory consumers shown."}</div>
    </Panel>
  );
}
